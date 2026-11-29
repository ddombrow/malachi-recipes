package mcpserver

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ddombrow/malachi-recipes/internal/recipe"
	"github.com/ddombrow/malachi-recipes/internal/store"
	"github.com/ddombrow/malachi-recipes/internal/webimport"
)

func TestToolsEndToEnd(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.Upsert(ctx, &recipe.Recipe{
		Title: "Lemon Chicken", Source: "wikibooks", SourceID: "1", TotalMinutes: 40, Servings: 4, ServingsText: "4",
		Attribution: "“Lemon Chicken” from the Wikibooks Cookbook, CC BY-SA 4.0.",
		Ingredients: []recipe.Ingredient{{Raw: "2 chicken breasts"}, {Raw: "1 lemon"}},
		Steps:       []recipe.Step{{Text: "Roast."}},
		Tags:        []recipe.Tag{{Kind: recipe.TagCategory, Name: "main course"}},
	}); err != nil {
		t.Fatal(err)
	}

	serverT, clientT := mcp.NewInMemoryTransports()
	server := New(st, "test", nil)
	ss, err := server.Connect(ctx, serverT, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil)
	cs, err := client.Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()

	call := func(name string, args map[string]any) *mcp.CallToolResult {
		t.Helper()
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return res
	}
	textOf := func(res *mcp.CallToolResult) string {
		return res.Content[0].(*mcp.TextContent).Text
	}

	res := call("search_recipes", map[string]any{"ingredients": []string{"lemon"}})
	if res.IsError || !strings.Contains(textOf(res), "Lemon Chicken") || res.StructuredContent == nil {
		t.Errorf("search: %+v %q", res, textOf(res))
	}

	res = call("get_recipe", map[string]any{"id": "lemon-chicken"})
	md := textOf(res)
	for _, want := range []string{"# Lemon Chicken", "- 2 chicken breasts", "1. Roast.", "CC BY-SA 4.0", "**Total** 40 min"} {
		if !strings.Contains(md, want) {
			t.Errorf("get_recipe markdown missing %q:\n%s", want, md)
		}
	}

	res = call("get_recipe", map[string]any{"id": "lemon-chicken", "servings": 8})
	md = textOf(res)
	for _, want := range []string{"- 4 chicken breasts", "- 2 lemon", "**Serves** 8", "original serves 4"} {
		if !strings.Contains(md, want) {
			t.Errorf("scaled markdown missing %q:\n%s", want, md)
		}
	}

	res = call("get_recipe", map[string]any{"id": "lemon-chicken", "format": "jsonld", "scale": 2})
	for _, want := range []string{`"@type": "Recipe"`, `"name": "Lemon Chicken"`, `"4 chicken breasts"`, `"totalTime": "PT40M"`} {
		if !strings.Contains(textOf(res), want) {
			t.Errorf("jsonld missing %q:\n%s", want, textOf(res))
		}
	}
	if res = call("get_recipe", map[string]any{"id": "lemon-chicken", "format": "xml"}); !res.IsError {
		t.Error("unknown format should be a tool error")
	}

	res = call("get_recipe", map[string]any{"id": "nope"})
	if !res.IsError {
		t.Error("missing recipe should be a tool error")
	}

	res = call("list_tags", map[string]any{"kind": "category"})
	if !strings.Contains(textOf(res), "main course") {
		t.Errorf("list_tags: %q", textOf(res))
	}
}

func TestImportAndDelete(t *testing.T) {
	ctx := context.Background()
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<html><head><script type="application/ld+json">{"@context": "https://schema.org",
			"@type": "Recipe", "name": "Garlic Toast", "recipeYield": "2",
			"recipeIngredient": ["2 slices bread", "1 clove garlic"],
			"recipeInstructions": "Toast the bread.\nRub with garlic."}</script></head></html>`))
	}))
	defer page.Close()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.Upsert(ctx, &recipe.Recipe{Title: "Wiki Soup", Source: "wikibooks", SourceID: "9",
		Ingredients: []recipe.Ingredient{{Raw: "water"}}}); err != nil {
		t.Fatal(err)
	}
	serverT, clientT := mcp.NewInMemoryTransports()
	ss, err := New(st, "test", webimport.NewFetcher("", true)).Connect(ctx, serverT, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	call := func(name string, args map[string]any) (*mcp.CallToolResult, string) {
		t.Helper()
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return res, res.Content[0].(*mcp.TextContent).Text
	}

	res, md := call("import_recipe", map[string]any{"url": page.URL + "/garlic-toast"})
	for _, want := range []string{"Imported as `garlic-toast`", "# Garlic Toast", "- 2 slices bread", "2. Rub with garlic.", "Saved for personal use"} {
		if res.IsError || !strings.Contains(md, want) {
			t.Errorf("import missing %q:\n%s", want, md)
		}
	}
	if _, md = call("import_recipe", map[string]any{"url": page.URL + "/garlic-toast"}); !strings.Contains(md, "Updated as `garlic-toast`") {
		t.Errorf("re-import: %s", md)
	}
	if _, md = call("search_recipes", map[string]any{"source": "url"}); !strings.Contains(md, "Garlic Toast") {
		t.Errorf("search by source: %s", md)
	}
	if res, md = call("delete_recipe", map[string]any{"id": "wiki-soup"}); !res.IsError {
		t.Errorf("deleting a wikibooks recipe should fail: %s", md)
	}
	if res, md = call("delete_recipe", map[string]any{"id": "garlic-toast"}); res.IsError || !strings.Contains(md, "Deleted") {
		t.Errorf("delete: %s", md)
	}
	if res, _ = call("get_recipe", map[string]any{"id": "garlic-toast"}); !res.IsError {
		t.Error("deleted recipe still there")
	}
}
