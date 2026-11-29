package webimport

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ddombrow/malachi-recipes/internal/store"
)

// recipePage is a page as recipe sites serve it: JSON-LD wrapped in an HTML comment, a raw line
// break inside a string (invalid JSON, but common), a related recipe listed first, and the
// image only in og: metadata.
const recipePage = `<!doctype html>
<html><head>
<title>Best Lemon Bars | Example Kitchen</title>
<meta property="og:site_name" content="Example Kitchen">
<meta property="og:image" content="/img/lemon-bars.jpg">
<meta name="description" content="Tart, buttery lemon bars.">
<link rel="canonical" href="/recipes/lemon-bars/">
<script type="application/ld+json">{"@context":"https://schema.org","@type":"WebSite","name":"Example Kitchen"}</script>
<script type="application/ld+json"><!--
{"@context": "https://schema.org", "@graph": [
  {"@type": "Recipe", "name": "Related: Lime Bars"},
  {"@type": "Recipe", "name": "Lemon Bars",
   "author": {"@type": "Person", "name": "Sam Baker"},
   "recipeYield": "16 bars",
   "totalTime": "PT1H15M",
   "recipeIngredient": ["1 cup (225 g) butter", "2 cups flour", "4 eggs"],
   "recipeInstructions": [{"@type": "HowToStep", "text": "Bake the crust.
Let it cool."}, {"@type": "HowToStep", "text": "Add the filling &amp; bake."}]}
]}
--></script>
</head><body><h1>Lemon Bars</h1></body></html>`

func server(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/recipes/lemon-bars/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(recipePage))
	})
	mux.HandleFunc("/plain", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<html><head><title>Blog</title></head><body>No data here.</body></html>`))
	})
	mux.HandleFunc("/feed.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{}`))
	})
	mux.HandleFunc("/blocked", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no bots", http.StatusForbidden)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestImport(t *testing.T) {
	srv := server(t)
	ctx := context.Background()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	f := NewFetcher("", true)

	r, existed, err := Import(ctx, f, st, srv.URL+"/recipes/lemon-bars/?utm_source=newsletter")
	if err != nil {
		t.Fatal(err)
	}
	if existed || r.Title != "Lemon Bars" || r.Author != "Sam Baker" || r.Source != "url" ||
		r.Yield != "16 bars" || r.TotalMinutes != 75 || len(r.Ingredients) != 3 || r.Ingredients[0].Unit != "cup" {
		t.Errorf("imported: existed=%v %+v", existed, r)
	}
	if want := srv.URL + "/recipes/lemon-bars/"; r.SourceURL != want {
		t.Errorf("source url %q, want canonical %q", r.SourceURL, want)
	}
	if r.ImageURL != srv.URL+"/img/lemon-bars.jpg" || r.Description != "Tart, buttery lemon bars." {
		t.Errorf("metadata fallbacks: image %q description %q", r.ImageURL, r.Description)
	}
	if len(r.Steps) != 3 || r.Steps[0].Text != "Bake the crust." || r.Steps[2].Text != "Add the filling & bake." {
		t.Errorf("steps: %+v", r.Steps)
	}
	if !strings.Contains(r.Attribution, "“Lemon Bars” by Sam Baker, from Example Kitchen") || r.License != "" {
		t.Errorf("attribution %q license %q", r.Attribution, r.License)
	}

	// The same page under another address updates the one recipe.
	r2, existed, err := Import(ctx, f, st, srv.URL+"/recipes/lemon-bars/#comments")
	if err != nil || !existed || r2.ID != r.ID {
		t.Errorf("re-import: %v existed=%v id %d vs %d", err, existed, r2.ID, r.ID)
	}
	if n, _ := st.Count(ctx, "url"); n != 1 {
		t.Errorf("%d url recipes, want 1", n)
	}

	for path, want := range map[string]string{
		"/plain":     "no schema.org Recipe data",
		"/feed.json": "not a web page",
		"/blocked":   "refused the request (HTTP 403)",
		"/missing":   "HTTP 404",
	} {
		if _, _, err := Import(ctx, f, st, srv.URL+path); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: error %v, want %q", path, err, want)
		}
	}
	if _, _, err := Import(ctx, f, st, "file:///etc/passwd"); err == nil {
		t.Error("file URL accepted")
	}
}

func TestRefusesPrivateAddresses(t *testing.T) {
	srv := server(t) // listens on 127.0.0.1
	_, err := NewFetcher("", false).Fetch(context.Background(), srv.URL+"/recipes/lemon-bars/")
	if err == nil || !strings.Contains(err.Error(), "local or private address") {
		t.Errorf("fetch from loopback: %v", err)
	}
}

func TestKey(t *testing.T) {
	a := Key("https://www.Example.com/recipes/pie/?utm_source=x&fbclid=y")
	for _, u := range []string{"http://example.com/recipes/pie", "https://example.com/recipes/pie/#step-3"} {
		if Key(u) != a {
			t.Errorf("Key(%q) = %q, want %q", u, Key(u), a)
		}
	}
	if Key("https://example.com/recipe?id=1") == Key("https://example.com/recipe?id=2") {
		t.Error("query parameters that name the recipe must stay in the key")
	}
}

func TestSanitizeJSON(t *testing.T) {
	got := string(sanitizeJSON([]byte("<!-- {\"a\": \"line one\nline two\", \"b\": \"tab\there\"} -->")))
	if want := `{"a": "line one\nline two", "b": "tab\there"}`; got != want {
		t.Errorf("sanitizeJSON = %s, want %s", got, want)
	}
}

func TestReparse(t *testing.T) {
	srv := server(t)
	ctx := context.Background()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	r, _, err := Import(ctx, NewFetcher("", true), st, srv.URL+"/recipes/lemon-bars/")
	if err != nil {
		t.Fatal(err)
	}
	srv.Close() // reparsing must not need the site

	// Simulate a recipe stored by an older, worse reader.
	r.Title, r.Ingredients = "lemon bars (old parse)", r.Ingredients[:1]
	if _, err := st.Upsert(ctx, r); err != nil {
		t.Fatal(err)
	}
	res, err := Reparse(ctx, st)
	if err != nil || res.Updated != 1 || len(res.Failed) != 0 || res.Uncached != 0 {
		t.Fatalf("Reparse: %+v %v", res, err)
	}
	got, err := st.Get(ctx, fmt.Sprint(r.ID))
	if err != nil || got.Title != "Lemon Bars" || len(got.Ingredients) != 3 {
		t.Errorf("after reparse: %v %+v", err, got)
	}

	// Deleting the recipe drops its cached page.
	if err := st.Delete(ctx, r.ID); err != nil {
		t.Fatal(err)
	}
	n := 0
	st.EachWebPage(ctx, func(string, []byte) error { n++; return nil })
	if n != 0 {
		t.Errorf("%d cached pages left after delete", n)
	}
}
