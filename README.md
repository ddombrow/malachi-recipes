# malachi-recipes

A recipe MCP server in Go. It stores recipes in SQLite with full-text search, and seeds the
collection from the [Wikibooks Cookbook](https://en.wikibooks.org/wiki/Cookbook:Table_of_Contents)
(CC BY-SA 4.0).

## Quick start

```sh
go build -o bin/recipes ./cmd/recipes

# One-time import of the Wikibooks Cookbook (~5,200 pages, ~2,500+ recipes).
# Wikimedia rate-limits by User-Agent: with contact info you get 200 req/min, without it 10/min.
RECIPES_USER_AGENT="recipes/0.1 (you@example.com)" ./bin/recipes import wikibooks

./bin/recipes search lemon chicken
./bin/recipes show apple-crumb-cake
./bin/recipes import url https://www.bbcgoodfood.com/recipes/easy-pancakes
./bin/recipes import url -reparse                # rebuild imports from cached pages
./bin/recipes export jsonld -o recipes.jsonl     # schema.org Recipe JSON-LD, one per line
```

Re-running `import wikibooks` only fetches pages that changed. `import wikibooks -offline` re-parses
the local page cache, which is how you apply parser improvements without hitting the network.

## Use it from Claude

```sh
claude mcp add recipes -- "$PWD/bin/recipes" serve
```

Or in any MCP client's config:

```json
{ "mcpServers": { "recipes": { "command": "/abs/path/to/bin/recipes", "args": ["serve"] } } }
```

### Tools

| Tool | What it does |
|------|--------------|
| `search_recipes` | Free text, required/excluded ingredients, tags, max total time, paging |
| `get_recipe` | Full recipe by id or slug, as display-ready markdown plus structured JSON. `servings` or `scale` resizes the ingredients; `format: "jsonld"` returns schema.org Recipe JSON-LD instead |
| `list_tags` | Tags with counts, by kind: `category`, `ingredient`, `cuisine`, `diet` |
| `import_recipe` | Fetch a recipe page, extract and clean its recipe, and save it; re-importing a page updates it |
| `delete_recipe` | Delete a recipe imported from a URL (Wikibooks recipes stay in sync with the source) |

## Layout

```
cmd/recipes/          CLI and MCP server entry point
internal/recipe/      domain types
internal/store/       SQLite schema, migrations, FTS5 search
internal/wikibooks/   MediaWiki API client, wikitext → recipe parser, cuisine taxonomy, importer
internal/ingredient/  ingredient-line parser ("2 ¼ cups (290 g) flour, sifted") and scaling
internal/jsonld/      schema.org Recipe JSON-LD, both ways (export, and reading recipe sites' markup)
internal/webimport/   fetch a recipe page, extract its JSON-LD and metadata, store it
internal/mcpserver/   MCP tool definitions
internal/render/      markdown output
```

The database lives at `$XDG_DATA_HOME/malachi-recipes/recipes.db` (default
`~/.local/share/malachi-recipes/recipes.db`). Override it with `-db` or `RECIPES_DB`.

## JSON-LD

`export jsonld` and `get_recipe` with `format: "jsonld"` write [schema.org Recipe](https://schema.org/Recipe)
JSON-LD, which recipe apps (Mealie, Tandoor, Paprika, ...) import. Each recipe carries its
license, source (`isBasedOn`) and attribution (`creditText`). schema.org has no place for
ingredient group headings, notes, or difficulty, so those are left out.

The reader (`jsonld.Parse`) takes the markup recipe sites embed in their pages, tolerating the
usual variations (`@graph`, HTML in text, strings for lists, sections, tips). To check both
directions against the whole collection, run the round-trip test on a copy of the database:

```sh
cp ~/.local/share/malachi-recipes/recipes.db /tmp/copy.db
JSONLD_CORPUS=/tmp/copy.db go test ./internal/jsonld -run Corpus -v
```

## Importing from the web

`import_recipe` (or `recipes import url <url>`) reads the schema.org Recipe data that most recipe
sites embed for search engines, so it works wherever Google shows a recipe card. It cleans up
HTML, entities, and the ingredient text WordPress recipe plugins generate, and fills a missing
image or description from the page's metadata. The page's canonical address identifies the
recipe, so tracking parameters and fragments don't create duplicates. Sites' SEO keywords are
not kept as tags; their categories, cuisines, and diets are.

What doesn't work:

- **Sites that block non-browser clients.** AllRecipes and Serious Eats (Dotdash Meredith) answer
  HTTP 403. `RECIPES_WEB_USER_AGENT` sets the User-Agent sent to recipe sites.
- **Pages without recipe data**, or that build it with JavaScript. There's no fallback to
  reading the page text yet.
- **Local and private addresses** are refused (loopback, LAN, link-local such as cloud metadata),
  since the URL usually comes from a model.
- **In malachi**, servers share the session's sandbox, whose network is off by default: turn it on
  (`/network on`) to import.

Each import also caches the page's JSON-LD and metadata (`web_pages`), so reader improvements
reach earlier imports without fetching again: `recipes import url -reparse` rebuilds them all.

Imported recipes keep their author and source link in the attribution line. Their copyright
stays with the original site: they're for your own collection, not for redistribution.

## Licensing of recipe content

Wikibooks recipes are CC BY-SA 4.0. Each one keeps its source URL, revision, and an attribution
line, which `get_recipe` always shows. The cleaned-up text is an adaptation, so if you
**redistribute** it (a public server, a published dataset), it must stay under CC BY-SA.

## License

The code is MIT; see [LICENSE](LICENSE). Recipe content is not covered by it: Wikibooks recipes,
including the test pages in `internal/wikibooks/testdata`, are CC BY-SA 4.0, and recipes imported
from other sites stay under their owners' copyright.
