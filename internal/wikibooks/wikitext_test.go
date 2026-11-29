package wikibooks

import (
	"testing"

	"github.com/ddombrow/malachi-recipes/internal/recipe"
)

func TestCleanInline(t *testing.T) {
	ps := &pageState{}
	for _, tc := range []struct{ in, want string }{
		{"[[Cookbook:Onion|onions]], [[Cookbook:Garlic]]", "onions, Garlic"},
		{"'''Bold''' and ''italic''", "Bold and italic"},
		{"[[w:Massachusetts|Massachusetts]] origin", "Massachusetts origin"},
		{"[[File:Pie.jpg|thumb|A [[Cookbook:Pie|pie]]]]Text", "Text"},
		{"salt [[Category:Recipes using salt]]", "salt"},
		{"see [https://example.com this site]", "see this site"},
		{"{{convert|8|oz|g|abbr=on}} noodles", "8 oz noodles"},
		{"{{convert|2|-|3|lb|kg}} beef", "2–3 lb beef"},
		{"bake at {{#invoke:temperature|f|375}}", "bake at 375°F"},
		{"{{frac|1|1|2}} cups", "1 1/2 cups"},
		{"2.5&nbsp;g<ref>note</ref>", "2.5 g"},
		{"sugar ( )", "sugar"},
		{"[[it:Libro di cucina/Ricette/Apple pie]]", ""},
		{"[[:Category:Desserts|desserts]]", "desserts"},
	} {
		got := cleanInline(expandTemplates(preclean(tc.in), ps.expand))
		if got != tc.want {
			t.Errorf("clean(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestParseTimes(t *testing.T) {
	for _, tc := range []struct {
		in                string
		prep, cook, total int
	}{
		{"20 minutes", 0, 0, 20},
		{"1 hour 30 minutes", 0, 0, 90},
		{"2½ hours", 0, 0, 150},
		{"10–12 minutes", 0, 0, 12},
		{"Prep: 20 minutes Cooking: 12 minutes Total: 32 minutes", 20, 12, 32},
		{"Prep: 20 minutes Baking: 60 minutes", 20, 60, 80},
		{"Preparation time: 15 min, chilling 2 hours", 15, 0, 135},
		{"half an hour", 0, 0, 30},
		{"Overnight", 0, 0, 0},
		{"2 days", 0, 0, 2880},
		{"1+ hours", 0, 0, 60},
		{"3 and half hours", 0, 0, 210},
		{"About 3 weeks", 0, 0, 30240},
	} {
		p, c, tot := parseTimeText(tc.in)
		if p != tc.prep || c != tc.cook || tot != tc.total {
			t.Errorf("parseTimeText(%q) = %d/%d/%d, want %d/%d/%d", tc.in, p, c, tot, tc.prep, tc.cook, tc.total)
		}
	}
}

func TestTagFromCategory(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want recipe.Tag
		ok   bool
	}{
		{"Recipes using garlic", recipe.Tag{Kind: recipe.TagIngredient, Name: "garlic"}, true},
		{"Recipes for dessert", recipe.Tag{Kind: recipe.TagCategory, Name: "dessert"}, true},
		{"Main course recipes", recipe.Tag{Kind: recipe.TagCategory, Name: "main course"}, true},
		{"Vegan recipes", recipe.Tag{Kind: recipe.TagDiet, Name: "vegan"}, true},
		{"Incomplete recipes", recipe.Tag{}, false},
		{"Recipes with images", recipe.Tag{}, false},
	} {
		got, ok := tagFromCategory(tc.in)
		if ok != tc.ok || got != tc.want {
			t.Errorf("tagFromCategory(%q) = %v,%v want %v,%v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestTaxonomy(t *testing.T) {
	tax := testTaxonomy
	if got := tax.CategoryCuisines("Category:Nigerian recipes"); len(got) != 3 || got[0] != "nigerian" ||
		got[1] != "west african" || got[2] != "african" {
		t.Errorf("Nigerian recipes -> %v", got)
	}
	if got := tax.CategoryCuisines("Smith family recipes"); got != nil {
		t.Errorf("family heritage should not be a cuisine: %v", got)
	}
	if got := tax.CategoryCuisines("Recipes for dessert"); got != nil {
		t.Errorf("dessert -> %v", got)
	}
	for in, want := range map[string]string{
		"Nigerian cuisine":     "nigerian",
		"Southeastern Nigeria": "nigerian",
		"Germany":              "german",
		"West African":         "west african",
		"Abacha":               "",
		"Igbo":                 "",
	} {
		got := tax.MatchCuisine(in)
		if (want == "" && got != nil) || (want != "" && (len(got) == 0 || got[0] != want)) {
			t.Errorf("MatchCuisine(%q) = %v, want %q first", in, got, want)
		}
	}
}
