// Package mcpserver exposes the recipe store as MCP tools.
package mcpserver

import (
	"context"
	"errors"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ddombrow/malachi-recipes/internal/ingredient"
	"github.com/ddombrow/malachi-recipes/internal/jsonld"
	"github.com/ddombrow/malachi-recipes/internal/recipe"
	"github.com/ddombrow/malachi-recipes/internal/render"
	"github.com/ddombrow/malachi-recipes/internal/store"
	"github.com/ddombrow/malachi-recipes/internal/webimport"
)

const instructions = `A personal recipe collection. Use search_recipes to find recipes (by text, ingredients,
tags, or time) and get_recipe to show one. get_recipe returns ready-to-display markdown: show it to the
user as-is rather than summarizing, and keep the attribution line, which the source's license requires.
When the user shares a link to a recipe, import_recipe saves it into the collection.`

// New builds the MCP server. With a nil fetcher, import_recipe is left out.
func New(st *store.Store, version string, fetcher *webimport.Fetcher) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "recipes", Title: "Recipes", Version: version},
		&mcp.ServerOptions{Instructions: instructions})
	h := &handlers{st: st, fetcher: fetcher}

	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true}
	mcp.AddTool(s, &mcp.Tool{
		Name:  "search_recipes",
		Title: "Search recipes",
		Description: "Search the recipe collection. All filters are optional and combine with AND. " +
			"With no query, results are sorted by title. Returns summaries; use get_recipe for the full recipe.",
		Annotations: readOnly,
	}, h.search)
	mcp.AddTool(s, &mcp.Tool{
		Name:  "get_recipe",
		Title: "Get recipe",
		Description: "Get a full recipe (ingredients, steps, notes, source) by id or slug, as display-ready markdown. " +
			"Pass servings (when the recipe states its servings) or scale to resize the ingredient amounts, " +
			"and format jsonld for schema.org Recipe JSON-LD instead of markdown.",
		Annotations: readOnly,
	}, h.get)
	mcp.AddTool(s, &mcp.Tool{
		Name:  "list_tags",
		Title: "List tags",
		Description: "List tags with recipe counts, most common first. Kinds: category (course, dish type, " +
			"technique), ingredient, cuisine, diet. Use tag names as search_recipes filters.",
		Annotations: readOnly,
	}, h.tags)
	if fetcher != nil {
		mcp.AddTool(s, &mcp.Tool{
			Name:  "import_recipe",
			Title: "Import recipe from a URL",
			Description: "Fetch a recipe web page, extract its recipe (from the schema.org data recipe sites " +
				"publish), clean it up, and save it to the collection. Importing the same page again updates it. " +
				"Returns the saved recipe as display-ready markdown.",
			Annotations: &mcp.ToolAnnotations{IdempotentHint: true, OpenWorldHint: ptr(true), DestructiveHint: ptr(false)},
		}, h.importURL)
	}
	mcp.AddTool(s, &mcp.Tool{
		Name:        "delete_recipe",
		Title:       "Delete imported recipe",
		Description: "Delete a recipe that was imported from a URL. Recipes from the Wikibooks Cookbook can't be deleted.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: ptr(true), IdempotentHint: true},
	}, h.delete)
	return s
}

func ptr[T any](v T) *T { return &v }

type handlers struct {
	st      *store.Store
	fetcher *webimport.Fetcher
}

type ImportInput struct {
	URL string `json:"url" jsonschema:"the recipe page's address"`
}

func (h *handlers) importURL(ctx context.Context, _ *mcp.CallToolRequest, in ImportInput) (*mcp.CallToolResult, *recipe.Recipe, error) {
	r, existed, err := webimport.Import(ctx, h.fetcher, h.st, in.URL)
	if err != nil {
		return nil, nil, err
	}
	verb := "Imported"
	if existed {
		verb = "Updated"
	}
	r = render.ForOutput(r)
	head := fmt.Sprintf("%s as `%s` (%d ingredients, %d steps).\n\n", verb, r.Slug, len(r.Ingredients), len(r.Steps))
	if len(r.Ingredients) == 0 || len(r.Steps) == 0 {
		head += "> The page's recipe data has no " + map[bool]string{true: "ingredients", false: "steps"}[len(r.Ingredients) == 0] +
			"; the site may list them only in the page text.\n\n"
	}
	return text(head + render.Markdown(r)), r, nil
}

type DeleteInput struct {
	ID string `json:"id" jsonschema:"recipe id or slug"`
}

type DeleteOutput struct {
	Deleted string `json:"deleted"`
}

func (h *handlers) delete(ctx context.Context, _ *mcp.CallToolRequest, in DeleteInput) (*mcp.CallToolResult, DeleteOutput, error) {
	r, err := h.st.Get(ctx, in.ID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, DeleteOutput{}, fmt.Errorf("no recipe with id or slug %q", in.ID)
	}
	if err != nil {
		return nil, DeleteOutput{}, err
	}
	if r.Source != webimport.SourceName {
		return nil, DeleteOutput{}, fmt.Errorf("%q comes from %s, which the importer keeps in sync; only recipes "+
			"imported from a URL can be deleted", r.Title, r.Source)
	}
	if err := h.st.Delete(ctx, r.ID); err != nil {
		return nil, DeleteOutput{}, err
	}
	return text(fmt.Sprintf("Deleted “%s”.", r.Title)), DeleteOutput{Deleted: r.Slug}, nil
}

type SearchInput struct {
	Query       string   `json:"query,omitempty" jsonschema:"free-text search over titles, descriptions, ingredients, steps, and tags"`
	Ingredients []string `json:"ingredients,omitempty" jsonschema:"ingredients that must all appear, e.g. [\"chicken\", \"lemon\"]"`
	Exclude     []string `json:"exclude_ingredients,omitempty" jsonschema:"ingredients that must not appear, e.g. for allergies"`
	Tags        []string `json:"tags,omitempty" jsonschema:"exact tag names that must all apply, e.g. [\"dessert\", \"vegan\"]; see list_tags"`
	MaxMinutes  int      `json:"max_minutes,omitempty" jsonschema:"maximum total time in minutes; excludes recipes with unknown time"`
	Source      string   `json:"source,omitempty" jsonschema:"limit to one source: wikibooks or url"`
	Limit       int      `json:"limit,omitempty" jsonschema:"max results, default 10, at most 50"`
	Offset      int      `json:"offset,omitempty" jsonschema:"skip this many results, for paging"`
}

type SearchOutput struct {
	Total   int              `json:"total"`
	Results []recipe.Summary `json:"results"`
}

func (h *handlers) search(ctx context.Context, _ *mcp.CallToolRequest, in SearchInput) (*mcp.CallToolResult, SearchOutput, error) {
	limit := in.Limit
	if limit <= 0 {
		limit = 10
	}
	limit = min(limit, 50)
	items, total, err := h.st.Search(ctx, store.SearchParams{
		Query: in.Query, Ingredients: in.Ingredients, Exclude: in.Exclude, Tags: in.Tags,
		MaxMinutes: in.MaxMinutes, Source: in.Source, Limit: limit, Offset: max(in.Offset, 0),
	})
	if err != nil {
		return nil, SearchOutput{}, fmt.Errorf("search failed: %w", err)
	}
	if items == nil {
		items = []recipe.Summary{}
	}
	render.SummariesForOutput(items)
	return text(render.SummaryList(items, total, in.Offset)), SearchOutput{Total: total, Results: items}, nil
}

type GetInput struct {
	ID       string  `json:"id" jsonschema:"recipe id or slug, as returned by search_recipes"`
	Servings float64 `json:"servings,omitempty" jsonschema:"scale ingredient amounts to this many servings; needs the recipe to state its servings"`
	Scale    float64 `json:"scale,omitempty" jsonschema:"multiply ingredient amounts by this factor, e.g. 2 to double or 0.5 to halve"`
	Format   string  `json:"format,omitempty" jsonschema:"markdown (default) for display, or jsonld for schema.org Recipe JSON-LD to export to other recipe apps"`
}

func (h *handlers) get(ctx context.Context, _ *mcp.CallToolRequest, in GetInput) (*mcp.CallToolResult, *recipe.Recipe, error) {
	r, err := h.st.Get(ctx, in.ID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil, fmt.Errorf("no recipe with id or slug %q; use search_recipes to find one", in.ID)
	}
	if err != nil {
		return nil, nil, err
	}
	factor := in.Scale
	if in.Servings > 0 {
		if r.Servings <= 0 {
			return nil, nil, fmt.Errorf("%q doesn't say how many it serves, so it can't be scaled by servings; "+
				"use scale (a multiplier) instead", r.Title)
		}
		factor = in.Servings / r.Servings
	}
	if in.Format != "" && in.Format != "markdown" && in.Format != "jsonld" {
		return nil, nil, fmt.Errorf("unknown format %q: use markdown or jsonld", in.Format)
	}
	orig := render.ForOutput(r)
	out := orig
	if factor > 0 && factor != 1 {
		out = render.ForOutput(ingredient.ScaleRecipe(r, factor))
	}
	if in.Format == "jsonld" {
		b, err := jsonld.Marshal(out, true)
		if err != nil {
			return nil, nil, err
		}
		return text(string(b)), out, nil
	}
	if out == orig {
		return text(render.Markdown(out)), out, nil
	}
	return text(render.ScaledMarkdown(out, orig, factor)), out, nil
}

type TagsInput struct {
	Kind  string `json:"kind,omitempty" jsonschema:"only this kind: category, ingredient, cuisine, or diet"`
	Limit int    `json:"limit,omitempty" jsonschema:"max tags, default 100"`
}

type TagsOutput struct {
	Tags []store.TagCount `json:"tags"`
}

func (h *handlers) tags(ctx context.Context, _ *mcp.CallToolRequest, in TagsInput) (*mcp.CallToolResult, TagsOutput, error) {
	tags, err := h.st.Tags(ctx, in.Kind, in.Limit)
	if err != nil {
		return nil, TagsOutput{}, err
	}
	if tags == nil {
		tags = []store.TagCount{}
	}
	var b []byte
	for _, t := range tags {
		b = fmt.Appendf(b, "- %s (%s, %d)\n", t.Name, t.Kind, t.Count)
	}
	if len(b) == 0 {
		b = []byte("No tags.")
	}
	return text(string(b)), TagsOutput{Tags: tags}, nil
}

func text(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}
