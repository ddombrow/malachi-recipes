package store

import (
	"context"
	"strings"
	"unicode"

	"github.com/ddombrow/malachi-recipes/internal/recipe"
)

// SearchParams filters a recipe search. All filters are ANDed together.
type SearchParams struct {
	Query       string   // free text over title, description, ingredients, steps, tags
	Ingredients []string // each must appear in the ingredient list
	Exclude     []string // none of these may appear in the ingredient list
	Tags        []string // each must be an exact tag name (any kind)
	MaxMinutes  int      // total time limit; recipes with unknown time are excluded
	Source      string
	Limit       int
	Offset      int
}

// TagCount is a tag with the number of recipes carrying it.
type TagCount struct {
	Kind  string `json:"kind"`
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// Search returns matching recipes ranked by relevance (or by title when there is no text query),
// along with the total number of matches.
func (s *Store) Search(ctx context.Context, p SearchParams) ([]recipe.Summary, int, error) {
	if p.Limit <= 0 {
		p.Limit = 10
	}

	var match []string
	if q := ftsTerms(p.Query, true); q != "" {
		match = append(match, q)
	}
	for _, ing := range p.Ingredients {
		if phrase := ftsPhrase(ing); phrase != "" {
			match = append(match, "ingredients : "+phrase)
		}
	}
	var excl []string
	for _, ing := range p.Exclude {
		if phrase := ftsPhrase(ing); phrase != "" {
			excl = append(excl, "ingredients : "+phrase)
		}
	}
	// Exclusions run as a separate NOT IN subquery: FTS5's NOT is binary and can't stand alone.

	var where []string
	var args []any
	from := `recipes r`
	order := `r.title COLLATE NOCASE`
	if len(match) > 0 {
		from = `recipes_fts f JOIN recipes r ON r.id = f.rowid`
		where = append(where, `recipes_fts MATCH ?`)
		args = append(args, strings.Join(match, " AND "))
		// Weight columns: title, description, ingredients, steps, tags.
		order = `bm25(recipes_fts, 10.0, 2.0, 4.0, 1.0, 3.0)`
	}
	if len(excl) > 0 {
		where = append(where, `r.id NOT IN (SELECT rowid FROM recipes_fts WHERE recipes_fts MATCH ?)`)
		args = append(args, strings.Join(excl, " OR "))
	}
	for _, t := range p.Tags {
		where = append(where, `EXISTS (SELECT 1 FROM tags t WHERE t.recipe_id = r.id AND t.name = ?)`)
		args = append(args, strings.ToLower(strings.TrimSpace(t)))
	}
	if p.MaxMinutes > 0 {
		where = append(where, `r.total_minutes > 0 AND r.total_minutes <= ?`)
		args = append(args, p.MaxMinutes)
	}
	if p.Source != "" {
		where = append(where, `r.source = ?`)
		args = append(args, p.Source)
	}
	whereSQL := ""
	if len(where) > 0 {
		whereSQL = " WHERE " + strings.Join(where, " AND ")
	}

	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM `+from+whereSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	rows, err := s.db.QueryContext(ctx, `SELECT r.id, r.slug, r.title, r.description, r.source,
		r.total_minutes, r.servings_text FROM `+from+whereSQL+` ORDER BY `+order+` LIMIT ? OFFSET ?`,
		append(args, p.Limit, p.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	var out []recipe.Summary
	for rows.Next() {
		var sm recipe.Summary
		if err := rows.Scan(&sm.ID, &sm.Slug, &sm.Title, &sm.Description, &sm.Source,
			&sm.TotalMinutes, &sm.ServingsText); err != nil {
			rows.Close()
			return nil, 0, err
		}
		out = append(out, sm)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	for i := range out {
		trows, err := s.db.QueryContext(ctx, `SELECT name FROM tags WHERE recipe_id = ? AND kind != ?
			ORDER BY kind, name LIMIT 8`, out[i].ID, recipe.TagIngredient)
		if err != nil {
			return nil, 0, err
		}
		for trows.Next() {
			var name string
			if err := trows.Scan(&name); err != nil {
				trows.Close()
				return nil, 0, err
			}
			out[i].Tags = append(out[i].Tags, name)
		}
		trows.Close()
	}
	return out, total, nil
}

// Tags lists tags with recipe counts, most common first. kind may be empty for all kinds.
func (s *Store) Tags(ctx context.Context, kind string, limit int) ([]TagCount, error) {
	if limit <= 0 {
		limit = 100
	}
	q := `SELECT kind, name, count(*) AS n FROM tags`
	var args []any
	if kind != "" {
		q += ` WHERE kind = ?`
		args = append(args, kind)
	}
	q += ` GROUP BY kind, name ORDER BY n DESC, name LIMIT ?`
	rows, err := s.db.QueryContext(ctx, q, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TagCount
	for rows.Next() {
		var t TagCount
		if err := rows.Scan(&t.Kind, &t.Name, &t.Count); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ftsWords splits text into plain word tokens, dropping FTS5 syntax characters entirely.
func ftsWords(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// ftsTerms turns free text into an FTS5 query that ANDs quoted terms. With prefix, the last term
// also matches as a prefix so partial words ("choc") still find results.
func ftsTerms(s string, prefix bool) string {
	words := ftsWords(s)
	for i, w := range words {
		words[i] = `"` + w + `"`
		if prefix && i == len(words)-1 && len([]rune(w)) >= 3 {
			words[i] += "*"
		}
	}
	return strings.Join(words, " ")
}

// ftsPhrase turns text into a single quoted FTS5 phrase ("green onion").
func ftsPhrase(s string) string {
	words := ftsWords(s)
	if len(words) == 0 {
		return ""
	}
	return `"` + strings.Join(words, " ") + `"`
}
