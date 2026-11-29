// Package jsonld converts recipes to and from schema.org Recipe JSON-LD, the structured data
// recipe sites embed in their pages and that recipe apps (Mealie, Tandoor, Paprika, ...) import.
//
// schema.org has no place for ingredient group headings, notes, difficulty, or parsed
// quantities, so those don't survive a round trip; everything else does.
package jsonld

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/ddombrow/malachi-recipes/internal/recipe"
)

// Recipe is a schema.org Recipe, with fields in the order they are written.
type Recipe struct {
	Context            string        `json:"@context"`
	Type               string        `json:"@type"`
	Name               string        `json:"name"`
	Description        string        `json:"description,omitempty"`
	Image              string        `json:"image,omitempty"`
	Author             *Thing        `json:"author,omitempty"`
	URL                string        `json:"url,omitempty"`
	IsBasedOn          string        `json:"isBasedOn,omitempty"`
	License            string        `json:"license,omitempty"`
	CreditText         string        `json:"creditText,omitempty"`
	RecipeYield        []string      `json:"recipeYield,omitempty"`
	PrepTime           string        `json:"prepTime,omitempty"`
	CookTime           string        `json:"cookTime,omitempty"`
	TotalTime          string        `json:"totalTime,omitempty"`
	RecipeCategory     []string      `json:"recipeCategory,omitempty"`
	RecipeCuisine      []string      `json:"recipeCuisine,omitempty"`
	SuitableForDiet    []string      `json:"suitableForDiet,omitempty"`
	Keywords           string        `json:"keywords,omitempty"`
	RecipeIngredient   []string      `json:"recipeIngredient"`
	RecipeInstructions []Instruction `json:"recipeInstructions"`
}

// Thing is a named schema.org entity: a Person or Organization.
type Thing struct {
	Type string `json:"@type"`
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
}

// Instruction is a HowToStep, or a HowToSection of them.
type Instruction struct {
	Type  string        `json:"@type"`
	Name  string        `json:"name,omitempty"`
	Text  string        `json:"text,omitempty"`
	Items []Instruction `json:"itemListElement,omitempty"`
}

const schemaDiet = "https://schema.org/"

// diets maps diet tags to schema.org's RestrictedDiet values. Other diets (pescatarian, raw)
// have no value there and go in keywords.
var diets = map[string]string{
	"diabetic": "DiabeticDiet", "gluten-free": "GlutenFreeDiet", "halal": "HalalDiet", "hindu": "HinduDiet",
	"kosher": "KosherDiet", "low-calorie": "LowCalorieDiet", "low-fat": "LowFatDiet",
	"low-lactose": "LowLactoseDiet", "low-sodium": "LowSaltDiet", "vegan": "VeganDiet",
	"vegetarian": "VegetarianDiet",
}

// licenses maps license names to their canonical URLs.
var licenses = map[string]string{
	"CC BY-SA 4.0": "https://creativecommons.org/licenses/by-sa/4.0/",
	"CC BY-SA 3.0": "https://creativecommons.org/licenses/by-sa/3.0/",
	"CC BY 4.0":    "https://creativecommons.org/licenses/by/4.0/",
	"CC0 1.0":      "https://creativecommons.org/publicdomain/zero/1.0/",
}

// FromRecipe builds the JSON-LD for r.
func FromRecipe(r *recipe.Recipe) *Recipe {
	out := &Recipe{
		Context:            "https://schema.org",
		Type:               "Recipe",
		Name:               r.Title,
		Description:        r.Description,
		Image:              r.ImageURL,
		IsBasedOn:          r.SourceURL,
		CreditText:         r.Attribution,
		PrepTime:           Duration(r.PrepMinutes),
		CookTime:           Duration(r.CookMinutes),
		TotalTime:          Duration(r.TotalMinutes),
		RecipeIngredient:   []string{},
		RecipeInstructions: []Instruction{},
	}
	if r.Author != "" {
		kind := "Person"
		if strings.HasSuffix(r.Author, "contributors") {
			kind = "Organization"
		}
		out.Author = &Thing{Type: kind, Name: r.Author}
	}
	if u, ok := licenses[r.License]; ok {
		out.License = u
	} else {
		out.License = r.License
	}
	if r.ServingsText != "" {
		out.RecipeYield = append(out.RecipeYield, r.ServingsText)
	}
	if r.Yield != "" {
		out.RecipeYield = append(out.RecipeYield, r.Yield)
	}

	var keywords []string
	for _, t := range r.Tags {
		switch t.Kind {
		case recipe.TagCategory:
			out.RecipeCategory = append(out.RecipeCategory, t.Name)
		case recipe.TagCuisine:
			out.RecipeCuisine = append(out.RecipeCuisine, t.Name)
		case recipe.TagDiet:
			if d, ok := diets[t.Name]; ok {
				out.SuitableForDiet = append(out.SuitableForDiet, schemaDiet+d)
			} else {
				keywords = append(keywords, t.Name)
			}
		case recipe.TagIngredient:
			keywords = append(keywords, t.Name)
		}
	}
	out.Keywords = strings.Join(keywords, ", ")

	for _, in := range r.Ingredients {
		out.RecipeIngredient = append(out.RecipeIngredient, in.Raw)
	}

	// Steps become HowToSteps; runs of steps under a heading become a HowToSection.
	for _, st := range r.Steps {
		step := Instruction{Type: "HowToStep", Text: st.Text}
		if st.Section == "" {
			out.RecipeInstructions = append(out.RecipeInstructions, step)
			continue
		}
		n := len(out.RecipeInstructions)
		if n > 0 && out.RecipeInstructions[n-1].Type == "HowToSection" && out.RecipeInstructions[n-1].Name == st.Section {
			out.RecipeInstructions[n-1].Items = append(out.RecipeInstructions[n-1].Items, step)
			continue
		}
		out.RecipeInstructions = append(out.RecipeInstructions,
			Instruction{Type: "HowToSection", Name: st.Section, Items: []Instruction{step}})
	}
	return out
}

// Marshal returns r's JSON-LD, indented when indent is set.
func Marshal(r *recipe.Recipe, indent bool) ([]byte, error) {
	if indent {
		return json.MarshalIndent(FromRecipe(r), "", "  ")
	}
	return json.Marshal(FromRecipe(r))
}

// Duration formats minutes as an ISO 8601 duration ("PT1H15M"), or "" for 0. Days are left as
// hours, which every reader handles.
func Duration(minutes int) string {
	if minutes <= 0 {
		return ""
	}
	h, m := minutes/60, minutes%60
	switch {
	case h == 0:
		return fmt.Sprintf("PT%dM", m)
	case m == 0:
		return fmt.Sprintf("PT%dH", h)
	default:
		return fmt.Sprintf("PT%dH%dM", h, m)
	}
}
