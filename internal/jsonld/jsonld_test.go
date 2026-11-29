package jsonld

import (
	"testing"

	"github.com/ddombrow/malachi-recipes/internal/recipe"
)

func TestDuration(t *testing.T) {
	for m, want := range map[int]string{0: "", 45: "PT45M", 60: "PT1H", 75: "PT1H15M", 1500: "PT25H"} {
		if got := Duration(m); got != want {
			t.Errorf("Duration(%d) = %q, want %q", m, got, want)
		}
	}
	for s, want := range map[string]int{
		"PT1H30M": 90, "PT90M": 90, "P0DT1H": 60, "PT0.5H": 30, "P1D": 1440, "PT30S": 1,
		"pt20m": 20, "": 0, "PT": 0, "1 hour": 0, "P1DT2H": 1560,
	} {
		if got := ParseDuration(s); got != want {
			t.Errorf("ParseDuration(%q) = %d, want %d", s, got, want)
		}
	}
}

// A page the way recipe sites publish it: an @graph, HTML in text, entities, a yield given
// twice, a string category list, sections, a tip, an ImageObject list, and a Person author.
const sitePage = `{
  "@context": "https://schema.org",
  "@graph": [
    {"@type": "WebSite", "name": "Example Kitchen"},
    {"@type": ["Recipe", "NewsArticle"], "@id": "https://example.com/pie#recipe",
     "name": "Mom&#39;s Apple Pie",
     "description": "<p>A <b>classic</b> pie.</p>",
     "image": [{"@type": "ImageObject", "url": "https://example.com/pie.jpg"}],
     "author": [{"@type": "Person", "name": "Jane Cook"}],
     "url": "https://example.com/pie",
     "recipeYield": ["8", "8 servings"],
     "prepTime": "PT30M", "cookTime": "PT1H",
     "recipeCategory": "Dessert, Pie or Tart",
     "recipeCuisine": ["American"],
     "suitableForDiet": "https://schema.org/VegetarianDiet",
     "keywords": "apple, fall baking, dessert",
     "recipeIngredient": ["2 &frac12; cups flour", " 6 apples, sliced ", ""],
     "recipeInstructions": [
       {"@type": "HowToSection", "name": "Crust", "itemListElement": [
         {"@type": "HowToStep", "text": "Mix the flour &amp; butter."},
         {"@type": "HowToStep", "name": "Roll", "text": "Roll it out."}]},
       {"@type": "HowToSection", "name": "Filling", "itemListElement": [
         {"@type": "HowToStep", "text": "<p>Toss the apples.</p><p>Fill the crust.</p>"}]},
       {"@type": "HowToTip", "text": "Use tart apples."}
     ]}
  ]
}`

func TestParseSitePage(t *testing.T) {
	rs, err := Parse([]byte(sitePage))
	if err != nil || len(rs) != 1 {
		t.Fatalf("Parse: %v, %d recipes", err, len(rs))
	}
	r := rs[0]
	check := func(name, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	check("title", r.Title, "Mom's Apple Pie")
	check("description", r.Description, "A classic pie.")
	check("image", r.ImageURL, "https://example.com/pie.jpg")
	check("author", r.Author, "Jane Cook")
	check("url", r.SourceURL, "https://example.com/pie")
	check("servings", r.ServingsText, "8")
	check("yield", r.Yield, "")
	check("notes", r.Notes, "Use tart apples.")
	if r.Servings != 8 || r.PrepMinutes != 30 || r.CookMinutes != 60 || r.TotalMinutes != 90 {
		t.Errorf("servings/times: %v %d %d %d", r.Servings, r.PrepMinutes, r.CookMinutes, r.TotalMinutes)
	}
	if len(r.Ingredients) != 2 || r.Ingredients[0].Raw != "2 ½ cups flour" || r.Ingredients[0].Unit != "cup" ||
		r.Ingredients[1].Raw != "6 apples, sliced" {
		t.Errorf("ingredients: %+v", r.Ingredients)
	}
	wantSteps := []recipe.Step{{Section: "Crust", Text: "Mix the flour & butter."}, {Section: "Crust", Text: "Roll it out."},
		{Section: "Filling", Text: "Toss the apples."}, {Section: "Filling", Text: "Fill the crust."}}
	if len(r.Steps) != len(wantSteps) {
		t.Fatalf("steps: %+v", r.Steps)
	}
	for i, st := range wantSteps {
		if r.Steps[i] != st {
			t.Errorf("step %d = %+v, want %+v", i, r.Steps[i], st)
		}
	}
	want := map[recipe.Tag]bool{
		{Kind: recipe.TagCategory, Name: "dessert"}: true, {Kind: recipe.TagCategory, Name: "pie"}: true, {Kind: recipe.TagCategory, Name: "tart"}: true,
		{Kind: recipe.TagCuisine, Name: "american"}: true, {Kind: recipe.TagDiet, Name: "vegetarian"}: true,
		{Kind: TagKeyword, Name: "apple"}: true, {Kind: TagKeyword, Name: "fall baking"}: true,
	}
	if len(r.Tags) != len(want) {
		t.Errorf("tags: %+v", r.Tags)
	}
	for _, tg := range r.Tags {
		if !want[tg] {
			t.Errorf("unexpected tag %+v", tg)
		}
	}
}

func TestParseVariants(t *testing.T) {
	for name, doc := range map[string]string{
		"bare object":    `{"@type": "Recipe", "name": "A", "recipeInstructions": "Step one.\nStep two."}`,
		"array":          `[{"@type": "Thing"}, {"@type": "Recipe", "name": "A", "recipeInstructions": ["Step one.", "Step two."]}]`,
		"main entity":    `{"@type": "WebPage", "mainEntity": {"@type": "schema:Recipe", "name": "A", "recipeInstructions": "<ol><li>Step one.</li><li>Step two.</li></ol>"}}`,
		"item list":      `{"@type": "Recipe", "name": "A", "recipeInstructions": {"@type": "ItemList", "itemListElement": [{"@type": "HowToStep", "text": "Step one."}, {"@type": "HowToStep", "text": "Step two."}]}}`,
		"name-only step": `{"@type": "Recipe", "name": "A", "recipeInstructions": [{"@type": "HowToStep", "name": "Step one."}, {"@type": "HowToStep", "name": "Step two."}]}`,
	} {
		rs, err := Parse([]byte(doc))
		if err != nil || len(rs) != 1 {
			t.Errorf("%s: %v, %d recipes", name, err, len(rs))
			continue
		}
		if r := rs[0]; r.Title != "A" || len(r.Steps) != 2 || r.Steps[0].Text != "Step one." || r.Steps[1].Text != "Step two." {
			t.Errorf("%s: %+v", name, r)
		}
	}
	if rs, _ := Parse([]byte(`{"@type": "Article", "name": "not a recipe"}`)); len(rs) != 0 {
		t.Errorf("non-recipe parsed: %+v", rs)
	}
	for y, want := range map[string][2]string{
		`"4"`: {"4", ""}, `4`: {"4", ""}, `"Serves 4-6"`: {"Serves 4-6", ""}, `"24 cookies"`: {"", "24 cookies"},
		`["4 servings", "1 loaf"]`: {"4 servings", "1 loaf"},
	} {
		rs, _ := Parse([]byte(`{"@type": "Recipe", "name": "A", "recipeYield": ` + y + `}`))
		if r := rs[0]; r.ServingsText != want[0] || r.Yield != want[1] {
			t.Errorf("yield %s: servings %q yield %q, want %q", y, r.ServingsText, r.Yield, want)
		}
	}
}

func TestTidyIngredient(t *testing.T) {
	for in, want := range map[string]string{
		"180g (6oz ) chicken breast (, thinly sliced)":              "180g (6oz) chicken breast, thinly sliced",
		"1/2 tsp baking soda / bi-carb ((optional, Note 1))":        "1/2 tsp baking soda / bi-carb (optional, Note 1)",
		"1 1/2 tbsp light soy sauce (, or all purpose soy(Note 3))": "1 1/2 tbsp light soy sauce, or all purpose soy(Note 3)",
		"2 cups (250 g) flour":                                      "2 cups (250 g) flour",
	} {
		if got := tidyIngredient(in); got != want {
			t.Errorf("tidyIngredient(%q) = %q, want %q", in, got, want)
		}
	}
}
