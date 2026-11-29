package wikibooks

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/ddombrow/malachi-recipes/internal/recipe"
)

// testTaxonomy is a slice of the real "Recipes by origin" tree.
var testTaxonomy = NewTaxonomy([]CategoryEdge{
	{"African recipes", "Recipes by origin"},
	{"West African recipes", "African recipes"},
	{"Nigerian recipes", "West African recipes"},
	{"European recipes", "Recipes by origin"},
	{"German recipes", "European recipes"},
	{"Family heritage recipes", "Recipes by origin"},
	{"Smith family recipes", "Family heritage recipes"},
})

func loadFixture(t *testing.T, name, title string) Page {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name + ".wiki")
	if err != nil {
		t.Fatal(err)
	}
	return Page{ID: 1, Title: title, RevID: 2, Wikitext: string(b)}
}

func mustParse(t *testing.T, name, title string) *recipe.Recipe {
	t.Helper()
	r, err := Parse(loadFixture(t, name, title), testTaxonomy)
	if err != nil {
		t.Fatalf("Parse(%s): %v", name, err)
	}
	return r
}

func hasTag(r *recipe.Recipe, kind, name string) bool {
	for _, tg := range r.Tags {
		if tg.Kind == kind && tg.Name == name {
			return true
		}
	}
	return false
}

func TestParseStroganoff(t *testing.T) {
	r := mustParse(t, "20-minute-beef-stroganoff", "Cookbook:20-Minute Beef Stroganoff")

	if r.Title != "20-Minute Beef Stroganoff" {
		t.Errorf("title = %q", r.Title)
	}
	if r.Servings != 4 || r.TotalMinutes != 20 || r.Difficulty != 2 {
		t.Errorf("servings=%v total=%d difficulty=%d", r.Servings, r.TotalMinutes, r.Difficulty)
	}
	if len(r.Ingredients) != 13 {
		t.Fatalf("got %d ingredients, want 13", len(r.Ingredients))
	}
	// {{convert}} and links are flattened; nothing that looks like markup survives.
	if got, want := r.Ingredients[0].Raw, "8 oz wide egg noodles (figures are for yolk-free noodles)"; got != want {
		t.Errorf("ingredient[0] = %q, want %q", got, want)
	}
	if got, want := r.Ingredients[2].Raw, "1 package (8 oz) sliced mushrooms"; got != want {
		t.Errorf("ingredient[2] = %q, want %q", got, want)
	}
	if len(r.Steps) != 9 || !strings.HasPrefix(r.Steps[0].Text, "Prepare noodles") {
		t.Errorf("steps = %d, first = %q", len(r.Steps), r.Steps[0].Text)
	}
	if !strings.Contains(r.Notes, "refrigerated meat case") {
		t.Errorf("notes = %q", r.Notes)
	}
	if !hasTag(r, recipe.TagIngredient, "beef") || !hasTag(r, recipe.TagCategory, "main course") {
		t.Errorf("tags = %v", r.Tags)
	}
	if r.SourceURL != "https://en.wikibooks.org/wiki/Cookbook:20-Minute_Beef_Stroganoff" {
		t.Errorf("source url = %q", r.SourceURL)
	}
	if !strings.Contains(r.Attribution, "CC BY-SA 4.0") || !strings.Contains(r.Attribution, "oldid=2") {
		t.Errorf("attribution = %q", r.Attribution)
	}
	assertClean(t, r)
}

func TestParseTableWithSections(t *testing.T) {
	r := mustParse(t, "apple-crumb-cake", "Cookbook:Apple Crumb Cake")

	sections := map[string]int{}
	for _, in := range r.Ingredients {
		sections[in.Section]++
	}
	for _, s := range []string{"Streusel", "Filling", "Cake"} {
		if sections[s] == 0 {
			t.Errorf("no ingredients in section %q; sections = %v", s, sections)
		}
	}
	if sections[""] != 0 {
		t.Errorf("%d ingredients without a section (prose leaked in?)", sections[""])
	}
	if got, want := r.Ingredients[0].Raw, "¾ cup (175 g) Butter, cold"; got != want {
		t.Errorf("ingredient[0] = %q, want %q", got, want)
	}
	if strings.Contains(r.Description, "|") || strings.Contains(r.Description, "Germany") {
		t.Errorf("breadcrumb leaked into description: %q", r.Description)
	}
	assertClean(t, r)
}

func TestParseTableAbacha(t *testing.T) {
	r := mustParse(t, "abacha", "Cookbook:Abacha")
	if !r.Incomplete {
		t.Error("expected incomplete flag from {{Incomplete recipe}}")
	}
	want := map[string]bool{
		"4 cups (400 g) Abacha (dried shredded cassava)": true,
		"2 Garden eggs": true,
	}
	for _, in := range r.Ingredients {
		delete(want, in.Raw)
	}
	if len(want) > 0 {
		t.Errorf("missing ingredients %v; got %+v", want, r.Ingredients)
	}
	// "African recipes" category, plus "Origin = Southeastern Nigeria" matched to a known cuisine.
	// "Cuisine = Abacha" is the dish's own name and must not become a cuisine.
	for _, c := range []string{"african", "nigerian", "west african"} {
		if !hasTag(r, recipe.TagCuisine, c) {
			t.Errorf("missing cuisine %q; tags = %v", c, r.Tags)
		}
	}
	if hasTag(r, recipe.TagCuisine, "abacha") || hasTag(r, recipe.TagCategory, "african") {
		t.Errorf("bad tags: %v", r.Tags)
	}
	assertClean(t, r)
}

func TestParseLabeledTimesAndGalleryProcedure(t *testing.T) {
	r := mustParse(t, "1-2-3-4-cake", "Cookbook:1-2-3-4 Cake")
	if r.PrepMinutes != 20 || r.CookMinutes != 60 || r.TotalMinutes != 80 {
		t.Errorf("prep=%d cook=%d total=%d", r.PrepMinutes, r.CookMinutes, r.TotalMinutes)
	}
	// "Procedure (detailed)" is a photo gallery whose captions are the steps; the two
	// procedures stay labeled so they don't run together.
	if r.Steps[0].Section != "Procedure (brief)" || !strings.HasPrefix(r.Steps[0].Text, "Preheat oven") {
		t.Errorf("first step = %+v", r.Steps[0])
	}
	last := r.Steps[len(r.Steps)-1]
	if last.Section != "Procedure (detailed) – Method" || !strings.HasPrefix(last.Text, "Finally, it's done!") {
		t.Errorf("last step = %+v", last)
	}
	for _, st := range r.Steps {
		if strings.Contains(st.Text, ".JPG") || strings.Contains(st.Text, "File:") {
			t.Errorf("gallery junk in steps: %q", st.Text)
		}
	}
	if !strings.Contains(r.ImageURL, "Special:FilePath/1-2-3-4_cake_slice") {
		t.Errorf("image = %q", r.ImageURL)
	}
	assertClean(t, r)
}

func TestParseNonRecipes(t *testing.T) {
	for _, f := range []struct{ name, title string }{
		{"apple-pie", "Cookbook:Apple Pie"}, // index of variations
		{"almond", "Cookbook:Almond"},       // ingredient page
	} {
		if _, err := Parse(loadFixture(t, f.name, f.title), nil); !errors.Is(err, ErrNotRecipe) {
			t.Errorf("%s: err = %v, want ErrNotRecipe", f.name, err)
		}
	}
	if _, err := Parse(Page{Title: "Cookbook:X", Wikitext: "#REDIRECT [[Cookbook:Y]]"}, nil); !errors.Is(err, ErrNotRecipe) {
		t.Errorf("redirect: err = %v", err)
	}
}

// assertClean fails if wiki markup leaked into any displayed text.
func assertClean(t *testing.T, r *recipe.Recipe) {
	t.Helper()
	check := func(where, s string) {
		for _, bad := range []string{"[[", "]]", "{{", "}}", "'''", "<ref", "<br", "&nbsp;", "__"} {
			if strings.Contains(s, bad) {
				t.Errorf("%s contains %q: %q", where, bad, s)
			}
		}
	}
	check("title", r.Title)
	check("description", r.Description)
	check("notes", r.Notes)
	for _, in := range r.Ingredients {
		check("ingredient", in.Raw)
		check("section", in.Section)
	}
	for _, st := range r.Steps {
		check("step", st.Text)
	}
}
