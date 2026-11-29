package store

import (
	"context"
	"testing"

	"github.com/ddombrow/malachi-recipes/internal/recipe"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func sample(sourceID, title string, minutes int, ingredients ...string) *recipe.Recipe {
	r := &recipe.Recipe{Title: title, Source: "test", SourceID: sourceID, TotalMinutes: minutes,
		Steps: []recipe.Step{{Text: "Cook it."}}, Tags: []recipe.Tag{{Kind: recipe.TagCategory, Name: "Dinner"}}}
	for _, in := range ingredients {
		r.Ingredients = append(r.Ingredients, recipe.Ingredient{Raw: in})
	}
	return r
}

func TestUpsertGetAndReplace(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)

	id, err := s.Upsert(ctx, sample("1", "Lemon Chicken", 40, "2 chicken breasts", "1 lemon"))
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.Get(ctx, "lemon-chicken")
	if err != nil || r.ID != id || len(r.Ingredients) != 2 || r.Tags[0].Name != "dinner" {
		t.Fatalf("get = %+v, %v", r, err)
	}

	// Same source id: replaced in place, children rewritten, id and slug kept.
	again := sample("1", "Lemon Chicken", 35, "2 chicken thighs")
	if id2, err := s.Upsert(ctx, again); err != nil || id2 != id {
		t.Fatalf("re-upsert id = %d (want %d), %v", id2, id, err)
	}
	r, _ = s.Get(ctx, "1")
	if r.TotalMinutes != 35 || len(r.Ingredients) != 1 || r.Ingredients[0].Raw != "2 chicken thighs" {
		t.Errorf("after replace: %+v", r)
	}
	if n, _ := s.Count(ctx, ""); n != 1 {
		t.Errorf("count = %d", n)
	}
	// The FTS row was replaced too, not duplicated.
	if items, _, _ := s.Search(ctx, SearchParams{Ingredients: []string{"breasts"}}); len(items) != 0 {
		t.Errorf("stale FTS row still matches: %v", items)
	}

	// Different source id, same title: gets a distinct slug.
	if _, err := s.Upsert(ctx, sample("2", "Lemon Chicken", 0, "chicken")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, "lemon-chicken-2"); err != nil {
		t.Errorf("second slug: %v", err)
	}
}

func TestSearch(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	for _, r := range []*recipe.Recipe{
		sample("1", "Lemon Chicken", 40, "2 chicken breasts", "1 lemon"),
		sample("2", "Peanut Noodles", 20, "noodles", "peanut butter", "green onion"),
		sample("3", "Chicken Satay", 90, "chicken", "peanut sauce"),
	} {
		if _, err := s.Upsert(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	titles := func(p SearchParams) []string {
		t.Helper()
		items, _, err := s.Search(ctx, p)
		if err != nil {
			t.Fatalf("search %+v: %v", p, err)
		}
		var out []string
		for _, it := range items {
			out = append(out, it.Title)
		}
		return out
	}
	eq := func(got []string, want ...string) bool {
		if len(got) != len(want) {
			return false
		}
		for i := range got {
			if got[i] != want[i] {
				return false
			}
		}
		return true
	}

	if got := titles(SearchParams{Query: "chicken"}); len(got) != 2 {
		t.Errorf("chicken: %v", got)
	}
	if got := titles(SearchParams{Query: "chick"}); len(got) != 2 {
		t.Errorf("prefix chick: %v", got)
	}
	if got := titles(SearchParams{Ingredients: []string{"chicken"}, Exclude: []string{"peanut"}}); !eq(got, "Lemon Chicken") {
		t.Errorf("chicken without peanut: %v", got)
	}
	if got := titles(SearchParams{Exclude: []string{"chicken"}}); !eq(got, "Peanut Noodles") {
		t.Errorf("exclude only: %v", got)
	}
	if got := titles(SearchParams{Ingredients: []string{"green onion"}}); !eq(got, "Peanut Noodles") {
		t.Errorf("phrase: %v", got)
	}
	if got := titles(SearchParams{MaxMinutes: 45}); !eq(got, "Lemon Chicken", "Peanut Noodles") {
		t.Errorf("max minutes: %v", got)
	}
	if got := titles(SearchParams{Tags: []string{"DINNER"}, Query: "satay"}); !eq(got, "Chicken Satay") {
		t.Errorf("tag + query: %v", got)
	}
	// FTS5 syntax in user input must not break the query.
	if got := titles(SearchParams{Query: `"chicken" (^* - :`}); len(got) == 0 {
		t.Errorf("hostile query found nothing")
	}
}

func TestSlugify(t *testing.T) {
	for in, want := range map[string]string{
		"20-Minute Beef Stroganoff":  "20-minute-beef-stroganoff",
		"Ginny's Toll House Cookies": "ginnys-toll-house-cookies",
		"Crème brûlée":               "creme-brulee",
		"Abacha (Nigerian Salad)":    "abacha-nigerian-salad",
		"'Out of Salad Dressing'":    "out-of-salad-dressing",
	} {
		if got := Slugify(in); got != want {
			t.Errorf("Slugify(%q) = %q, want %q", in, got, want)
		}
	}
}
