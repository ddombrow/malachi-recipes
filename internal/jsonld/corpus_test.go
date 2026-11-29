package jsonld

import (
	"context"
	"fmt"
	"os"
	"slices"
	"testing"

	"github.com/ddombrow/malachi-recipes/internal/recipe"
	"github.com/ddombrow/malachi-recipes/internal/store"
)

// TestCorpusRoundTrip writes every recipe in a real database as JSON-LD and reads it back,
// checking that everything schema.org can carry survives. It migrates the database, so run it
// on a copy:
//
//	JSONLD_CORPUS=/tmp/copy.db go test ./internal/jsonld -run Corpus
func TestCorpusRoundTrip(t *testing.T) {
	path := os.Getenv("JSONLD_CORPUS")
	if path == "" {
		t.Skip("set JSONLD_CORPUS to a recipes database")
	}
	ctx := context.Background()
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ids, err := st.IDs(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	failures := map[string]int{}
	for _, id := range ids {
		orig, err := st.Get(ctx, fmt.Sprint(id))
		if err != nil {
			t.Fatal(err)
		}
		data, err := Marshal(orig, false)
		if err != nil {
			t.Fatal(err)
		}
		rs, err := Parse(data)
		if err != nil || len(rs) != 1 {
			t.Fatalf("%s: %v, %d recipes", orig.Slug, err, len(rs))
		}
		for field, diff := range compare(orig, rs[0]) {
			if failures[field] < 3 {
				t.Errorf("%s: %s: %s", orig.Slug, field, diff)
			}
			failures[field]++
		}
	}
	t.Logf("%d recipes; mismatches by field: %v", len(ids), failures)
}

// compare returns the fields that differ, with a description of each difference.
func compare(a, b *recipe.Recipe) map[string]string {
	d := map[string]string{}
	eq := func(field string, x, y any) {
		if fmt.Sprint(x) != fmt.Sprint(y) {
			d[field] = fmt.Sprintf("%q != %q", fmt.Sprint(x), fmt.Sprint(y))
		}
	}
	eq("title", a.Title, b.Title)
	eq("description", a.Description, b.Description)
	eq("image", a.ImageURL, b.ImageURL)
	eq("author", a.Author, b.Author)
	eq("source_url", a.SourceURL, b.SourceURL)
	eq("license", a.License, b.License)
	eq("attribution", a.Attribution, b.Attribution)
	// schema.org has one recipeYield for servings and yield, so the reader sorts them by
	// wording ("8 pieces" is a yield, a bare "6" servings; see TestParseVariants). Expect what
	// it makes of the values written.
	want := &recipe.Recipe{}
	readYield(want, FromRecipe(a).RecipeYield)
	eq("servings", want.Servings, b.Servings)
	eq("servings_text", want.ServingsText, b.ServingsText)
	eq("yield", want.Yield, b.Yield)
	eq("prep", a.PrepMinutes, b.PrepMinutes)
	eq("cook", a.CookMinutes, b.CookMinutes)
	// A reader fills in a missing total from prep + cook.
	if a.TotalMinutes != 0 || b.TotalMinutes != a.PrepMinutes+a.CookMinutes {
		eq("total", a.TotalMinutes, b.TotalMinutes)
	}
	var ai, bi []string
	for _, in := range a.Ingredients {
		ai = append(ai, in.Raw)
	}
	for _, in := range b.Ingredients {
		bi = append(bi, in.Raw)
	}
	eq("ingredients", ai, bi)
	eq("steps", a.Steps, b.Steps)

	// Ingredient tags travel as keywords and read back as keyword tags.
	tagSet := func(r *recipe.Recipe) []string {
		var s []string
		for _, t := range r.Tags {
			kind := t.Kind
			if kind == recipe.TagIngredient || kind == TagKeyword {
				kind = recipe.TagCategory
			}
			if k := kind + ":" + t.Name; !slices.Contains(s, k) {
				s = append(s, k)
			}
		}
		slices.Sort(s)
		return s
	}
	eq("tags", tagSet(a), tagSet(b))
	return d
}
