package wikibooks

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/ddombrow/malachi-recipes/internal/ingredient"
	"github.com/ddombrow/malachi-recipes/internal/recipe"
	"github.com/ddombrow/malachi-recipes/internal/store"
)

// ImportOptions controls an import run.
type ImportOptions struct {
	Offline bool      // skip the network and re-parse the local page cache
	Limit   int       // fetch at most this many changed pages (0 = all); useful for trying it out
	Log     io.Writer // progress output; nil for silence
}

// ImportStats summarizes an import run.
type ImportStats struct {
	PagesListed  int
	PagesFetched int
	PagesCached  int
	Recipes      int
	NotRecipes   int
	Incomplete   int
	Removed      int
}

// Import syncs the Wikibooks Cookbook into the store.
//
//  1. List every Cookbook page with its latest revision id (cheap: 500 pages per request).
//  2. Fetch wikitext only for pages that are new or changed since the last run.
//  3. Parse every cached page and upsert the ones that are recipes.
func Import(ctx context.Context, c *Client, st *store.Store, opt ImportOptions) (ImportStats, error) {
	logf := func(format string, args ...any) {
		if opt.Log != nil {
			fmt.Fprintf(opt.Log, format+"\n", args...)
		}
	}
	var stats ImportStats

	if !opt.Offline {
		logf("listing Cookbook pages…")
		pages, err := c.ListCookbookPages(ctx, nil)
		if err != nil {
			return stats, fmt.Errorf("list pages: %w", err)
		}
		stats.PagesListed = len(pages)

		cached, err := st.WikiRevisions(ctx)
		if err != nil {
			return stats, err
		}
		live := map[int64]bool{}
		var todo []int64
		for _, p := range pages {
			live[p.ID] = true
			if cached[p.ID] != p.RevID {
				todo = append(todo, p.ID)
			}
		}
		if opt.Limit > 0 && len(todo) > opt.Limit {
			todo = todo[:opt.Limit]
		}
		logf("%d pages listed, %d new or changed (~%s at %s/request)", len(pages), len(todo),
			(time.Duration((len(todo)+49)/50) * c.Delay).Round(time.Second), c.Delay)

		for i := 0; i < len(todo); i += 50 {
			batch := todo[i:min(i+50, len(todo))]
			fetched, err := c.FetchPages(ctx, batch)
			if err != nil {
				return stats, fmt.Errorf("fetch pages: %w", err)
			}
			rows := make([]store.WikiPage, len(fetched))
			for j, p := range fetched {
				rows[j] = store.WikiPage{PageID: p.ID, Title: p.Title, RevID: p.RevID, Wikitext: p.Wikitext}
			}
			if err := st.PutWikiPages(ctx, rows); err != nil {
				return stats, err
			}
			stats.PagesFetched += len(fetched)
			logf("fetched %d/%d", stats.PagesFetched, len(todo))
		}
		if opt.Limit == 0 {
			if err := st.DeleteWikiPagesExcept(ctx, live); err != nil {
				return stats, err
			}
		}

		logf("fetching cuisine categories (%s)…", OriginRoot)
		edges, err := c.CategoryTree(ctx, OriginRoot, 6)
		if err != nil {
			return stats, fmt.Errorf("category tree: %w", err)
		}
		rows := make([]store.CategoryEdge, len(edges))
		for i, e := range edges {
			rows[i] = store.CategoryEdge{Child: e.Child, Parent: e.Parent}
		}
		if err := st.PutCategoryTree(ctx, OriginRoot, rows); err != nil {
			return stats, err
		}
	}

	cached, err := st.CategoryTree(ctx, OriginRoot)
	if err != nil {
		return stats, err
	}
	var tax *Taxonomy
	if len(cached) > 0 {
		edges := make([]CategoryEdge, len(cached))
		for i, e := range cached {
			edges[i] = CategoryEdge{Child: e.Child, Parent: e.Parent}
		}
		tax = NewTaxonomy(edges)
		logf("%d cuisine categories known", len(tax.byCategory))
	} else {
		logf("no cuisine categories cached; run an online import to get cuisine tags")
	}

	logf("parsing cached pages…")
	var recipes []*recipe.Recipe
	keep := map[string]bool{}
	err = st.EachWikiPage(ctx, func(p store.WikiPage) error {
		stats.PagesCached++
		r, err := Parse(Page{ID: p.PageID, Title: p.Title, RevID: p.RevID, Wikitext: p.Wikitext}, tax)
		if errors.Is(err, ErrNotRecipe) {
			stats.NotRecipes++
			return nil
		}
		if err != nil {
			logf("skip %q: %v", p.Title, err)
			return nil
		}
		ingredient.Fill(r)
		if r.Incomplete {
			stats.Incomplete++
		}
		recipes = append(recipes, r)
		keep[r.SourceID] = true
		return nil
	})
	if err != nil {
		return stats, err
	}

	if err := st.UpsertMany(ctx, recipes); err != nil {
		return stats, err
	}
	stats.Recipes = len(recipes)
	if stats.Removed, err = st.DeleteSourceExcept(ctx, SourceName, keep); err != nil {
		return stats, err
	}
	logf("%d recipes imported (%d marked incomplete), %d non-recipe pages skipped, %d removed",
		stats.Recipes, stats.Incomplete, stats.NotRecipes, stats.Removed)
	return stats, nil
}
