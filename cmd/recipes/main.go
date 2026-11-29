// Command recipes is a recipe MCP server and the CLI for managing its database.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ddombrow/malachi-recipes/internal/jsonld"
	"github.com/ddombrow/malachi-recipes/internal/mcpserver"
	"github.com/ddombrow/malachi-recipes/internal/render"
	"github.com/ddombrow/malachi-recipes/internal/store"
	"github.com/ddombrow/malachi-recipes/internal/webimport"
	"github.com/ddombrow/malachi-recipes/internal/wikibooks"
)

const version = "0.1.0"

var usage = `usage: recipes [-db path] <command> [args]

commands:
  serve                     run the MCP server on stdio
  import wikibooks [flags]  sync the Wikibooks Cookbook (CC BY-SA)
      -offline              re-parse cached pages without fetching
      -limit N              fetch at most N new/changed pages
  import url <url>          import a recipe from a web page
  import url -reparse       rebuild imported recipes from their cached pages, without fetching
  search [query]            search recipes from the terminal
  show <id|slug>            print a recipe as markdown
  export jsonld [flags] [id|slug ...]
                            write recipes as schema.org Recipe JSON-LD, one per line
                            (all recipes when none are named)
      -o path               write to a file instead of stdout
      -source name          only recipes from this source, e.g. wikibooks
      -pretty               write one indented JSON array instead of JSON Lines

environment:
  RECIPES_DB          database path (default: $XDG_DATA_HOME/malachi-recipes/recipes.db)
  RECIPES_USER_AGENT  User-Agent for Wikibooks requests. With contact info, e.g.
                      "recipes/0.1 (you@example.com)", Wikimedia allows 200 req/min instead of 10.
  RECIPES_WEB_USER_AGENT
                      User-Agent for recipe pages (default: "` + webimport.DefaultUserAgent + `").
                      Kept apart from RECIPES_USER_AGENT so your contact details don't go to every site.
`

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func defaultDBPath() string {
	if p := os.Getenv("RECIPES_DB"); p != "" {
		return p
	}
	dir := os.Getenv("XDG_DATA_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "recipes.db"
		}
		dir = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(dir, "malachi-recipes", "recipes.db")
}

func run() error {
	fs := flag.NewFlagSet("recipes", flag.ExitOnError)
	dbPath := fs.String("db", defaultDBPath(), "database path")
	fs.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	fs.Parse(os.Args[1:])
	args := fs.Args()
	if len(args) == 0 {
		fs.Usage()
		os.Exit(2)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	st, err := store.Open(*dbPath)
	if err != nil {
		return fmt.Errorf("open %s: %w", *dbPath, err)
	}
	defer st.Close()

	switch args[0] {
	case "serve":
		// stdout is the MCP channel; anything else must go to stderr.
		return mcpserver.New(st, version, newFetcher()).Run(ctx, &mcp.StdioTransport{})

	case "import":
		if len(args) == 3 && args[1] == "url" && args[2] == "-reparse" {
			res, err := webimport.Reparse(ctx, st)
			if err != nil {
				return err
			}
			fmt.Fprintf(os.Stderr, "%d imported recipes rebuilt from cached pages\n", res.Updated)
			for u, err := range res.Failed {
				fmt.Fprintf(os.Stderr, "  kept as stored, no longer readable: %s: %v\n", u, err)
			}
			if res.Uncached > 0 {
				fmt.Fprintf(os.Stderr, "%d imported before pages were cached; import their URLs again to include them\n", res.Uncached)
			}
			return nil
		}
		if len(args) == 3 && args[1] == "url" {
			r, existed, err := webimport.Import(ctx, newFetcher(), st, args[2])
			if err != nil {
				return err
			}
			verb := "imported"
			if existed {
				verb = "updated"
			}
			fmt.Fprintf(os.Stderr, "%s %s (%d ingredients, %d steps)\n\n", verb, r.Slug, len(r.Ingredients), len(r.Steps))
			fmt.Print(render.Markdown(r))
			return nil
		}
		if len(args) < 2 || args[1] != "wikibooks" {
			return errors.New("usage: recipes import wikibooks [-offline] [-limit N] | recipes import url <url>")
		}
		ifs := flag.NewFlagSet("import wikibooks", flag.ExitOnError)
		offline := ifs.Bool("offline", false, "re-parse cached pages without fetching")
		limit := ifs.Int("limit", 0, "fetch at most N new/changed pages")
		ifs.Parse(args[2:])
		ua := os.Getenv("RECIPES_USER_AGENT")
		if !*offline && !wikibooks.HasContactInfo(ua) {
			fmt.Fprintln(os.Stderr, "note: RECIPES_USER_AGENT has no contact info, so Wikimedia allows only 10 requests/min;\n"+
				"      set it to e.g. \"recipes/0.1 (you@example.com)\" for 200/min.")
		}
		client := wikibooks.NewClient(ua)
		_, err := wikibooks.Import(ctx, client, st, wikibooks.ImportOptions{
			Offline: *offline, Limit: *limit, Log: os.Stderr,
		})
		return err

	case "search":
		items, total, err := st.Search(ctx, store.SearchParams{Query: strings.Join(args[1:], " "), Limit: 20})
		if err != nil {
			return err
		}
		fmt.Print(render.SummaryList(items, total, 0))
		return nil

	case "show":
		if len(args) != 2 {
			return errors.New("usage: recipes show <id|slug>")
		}
		r, err := st.Get(ctx, args[1])
		if err != nil {
			return err
		}
		fmt.Print(render.Markdown(r))
		return nil

	case "export":
		if len(args) < 2 || args[1] != "jsonld" {
			return errors.New("usage: recipes export jsonld [-o path] [-source name] [-pretty] [id|slug ...]")
		}
		efs := flag.NewFlagSet("export jsonld", flag.ExitOnError)
		out := efs.String("o", "", "write to a file instead of stdout")
		source := efs.String("source", "", "only recipes from this source")
		pretty := efs.Bool("pretty", false, "write one indented JSON array")
		efs.Parse(args[2:])
		return exportJSONLD(ctx, st, efs.Args(), *source, *out, *pretty)
	}
	fs.Usage()
	os.Exit(2)
	return nil
}

func newFetcher() *webimport.Fetcher {
	return webimport.NewFetcher(os.Getenv("RECIPES_WEB_USER_AGENT"), false)
}

func exportJSONLD(ctx context.Context, st *store.Store, refs []string, source, outPath string, pretty bool) error {
	if len(refs) == 0 {
		ids, err := st.IDs(ctx, source)
		if err != nil {
			return err
		}
		for _, id := range ids {
			refs = append(refs, fmt.Sprint(id))
		}
	}
	w := bufio.NewWriter(os.Stdout)
	if outPath != "" {
		f, err := os.Create(outPath)
		if err != nil {
			return err
		}
		defer f.Close()
		w = bufio.NewWriter(f)
	}
	var all []*jsonld.Recipe
	n := 0
	for _, ref := range refs {
		r, err := st.Get(ctx, ref)
		if err != nil {
			return fmt.Errorf("%s: %w", ref, err)
		}
		if source != "" && r.Source != source {
			continue
		}
		n++
		if pretty {
			all = append(all, jsonld.FromRecipe(r))
			continue
		}
		b, err := json.Marshal(jsonld.FromRecipe(r))
		if err != nil {
			return err
		}
		w.Write(append(b, '\n'))
	}
	if pretty {
		if all == nil {
			all = []*jsonld.Recipe{}
		}
		b, err := json.MarshalIndent(all, "", "  ")
		if err != nil {
			return err
		}
		w.Write(append(b, '\n'))
	}
	if outPath != "" {
		fmt.Fprintf(os.Stderr, "%d recipes written to %s\n", n, outPath)
	}
	return w.Flush()
}
