package wikibooks

import (
	"regexp"
	"strings"

	"github.com/ddombrow/malachi-recipes/internal/recipe"
)

// Maintenance categories say something about the page, not the food.
var skipCategory = []string{
	"incomplete", "featured", "with images", "with metric units", "needing", "stub", "pages ",
	"cleanup", "template", "wikibooks", "requested", "unsourced", "without",
}

var diets = map[string]bool{
	"vegan": true, "vegetarian": true, "gluten-free": true, "gluten free": true, "dairy-free": true,
	"lactose-free": true, "low-carb": true, "low-fat": true, "kosher": true, "halal": true, "paleo": true,
	"keto": true, "pescatarian": true, "egg-free": true, "nut-free": true, "sugar-free": true,
	"low-sodium": true, "raw": true,
}

// tagFromCategory turns a Wikibooks category into a typed tag.
//
//	"Recipes using garlic"  -> ingredient "garlic"
//	"Recipes for dessert"   -> category "dessert"
//	"Main course recipes"   -> category "main course"
//	"Vegan recipes"         -> diet "vegan"
func tagFromCategory(c string) (recipe.Tag, bool) {
	c = strings.TrimSpace(strings.ReplaceAll(c, "_", " "))
	lc := strings.ToLower(c)
	for _, s := range skipCategory {
		if strings.Contains(lc, s) {
			return recipe.Tag{}, false
		}
	}
	if lc == "recipes" {
		return recipe.Tag{}, false
	}
	switch {
	case strings.HasPrefix(lc, "recipes using "):
		return recipe.Tag{Kind: recipe.TagIngredient, Name: strings.TrimPrefix(lc, "recipes using ")}, true
	case strings.HasPrefix(lc, "recipes with "):
		return recipe.Tag{Kind: recipe.TagIngredient, Name: strings.TrimPrefix(lc, "recipes with ")}, true
	case strings.HasPrefix(lc, "recipes for "):
		lc = strings.TrimPrefix(lc, "recipes for ")
	case strings.HasPrefix(lc, "recipes from "):
		return recipe.Tag{}, false // "Recipes by source" (e.g. Foodista): provenance, not food
	case strings.HasSuffix(lc, " recipes"):
		lc = strings.TrimSuffix(lc, " recipes")
	}
	if diets[lc] {
		return recipe.Tag{Kind: recipe.TagDiet, Name: lc}, true
	}
	if lc == "" {
		return recipe.Tag{}, false
	}
	return recipe.Tag{Kind: recipe.TagCategory, Name: lc}, true
}

// buildTags derives tags from a page's categories and recipe summary. Cuisines come only from
// the origin taxonomy, so an unrecognized "cuisine = Abacha" doesn't become a cuisine.
func buildTags(categories []string, summary map[string]string, tax *Taxonomy) []recipe.Tag {
	seen := map[recipe.Tag]bool{}
	var out []recipe.Tag
	add := func(t recipe.Tag) {
		t.Name = strings.ToLower(strings.TrimSpace(t.Name))
		if t.Name == "" || seen[t] {
			return
		}
		seen[t] = true
		out = append(out, t)
	}
	addCategory := func(c string) {
		if cuisines := tax.CategoryCuisines(c); len(cuisines) > 0 {
			for _, name := range cuisines {
				add(recipe.Tag{Kind: recipe.TagCuisine, Name: name})
			}
			return
		}
		if t, ok := tagFromCategory(c); ok {
			add(t)
		}
	}
	for _, c := range categories {
		addCategory(c)
	}
	if summary != nil {
		for _, c := range listValues(cleanInline(summary["category"])) {
			addCategory(c)
		}
		for _, k := range []string{"cuisine", "origin"} {
			for _, name := range tax.MatchCuisine(cleanInline(summary[k])) {
				add(recipe.Tag{Kind: recipe.TagCuisine, Name: name})
			}
		}
		for _, v := range listValues(cleanInline(summary["course"])) {
			add(recipe.Tag{Kind: recipe.TagCategory, Name: v})
		}
	}
	return out
}

var reListSep = regexp.MustCompile(`\s*(?:,|;|/|\bor\b|\band\b)\s*`)

// listValues splits a free-text summary value ("breakfast, brunch, or main course") into its
// items. Items over three words are prose, not tags ("shahan ful served with bread"), and dropped.
func listValues(s string) []string {
	var out []string
	for _, p := range reListSep.Split(s, -1) {
		if p = strings.TrimSpace(p); p != "" && len(strings.Fields(p)) <= 3 {
			out = append(out, p)
		}
	}
	return out
}
