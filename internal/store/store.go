// Package store persists recipes in SQLite with FTS5 full-text search.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite" // pure-Go driver, includes FTS5

	"github.com/ddombrow/malachi-recipes/internal/recipe"
)

// ErrNotFound is returned when a recipe does not exist.
var ErrNotFound = errors.New("recipe not found")

// Store is a handle to the recipe database.
type Store struct {
	db *sql.DB
}

// Open opens (creating if needed) the database at path and applies migrations.
func Open(path string) (*Store, error) {
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, fmt.Errorf("create db dir: %w", err)
		}
	}
	dsn := "file:" + path + "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	if path == ":memory:" {
		db.SetMaxOpenConns(1) // each connection would otherwise get its own empty database
	}
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// migrations are applied in order; PRAGMA user_version records how many have run.
var migrations = []string{`
CREATE TABLE recipes (
	id            INTEGER PRIMARY KEY,
	slug          TEXT NOT NULL UNIQUE,
	title         TEXT NOT NULL,
	description   TEXT NOT NULL DEFAULT '',
	source        TEXT NOT NULL,
	source_id     TEXT,
	source_url    TEXT NOT NULL DEFAULT '',
	license       TEXT NOT NULL DEFAULT '',
	attribution   TEXT NOT NULL DEFAULT '',
	servings      REAL NOT NULL DEFAULT 0,
	servings_text TEXT NOT NULL DEFAULT '',
	yield         TEXT NOT NULL DEFAULT '',
	prep_minutes  INTEGER NOT NULL DEFAULT 0,
	cook_minutes  INTEGER NOT NULL DEFAULT 0,
	total_minutes INTEGER NOT NULL DEFAULT 0,
	time_text     TEXT NOT NULL DEFAULT '',
	difficulty    INTEGER NOT NULL DEFAULT 0,
	image_url     TEXT NOT NULL DEFAULT '',
	notes         TEXT NOT NULL DEFAULT '',
	incomplete    INTEGER NOT NULL DEFAULT 0,
	created_at    TEXT NOT NULL,
	updated_at    TEXT NOT NULL,
	UNIQUE (source, source_id)
);

CREATE TABLE ingredients (
	recipe_id    INTEGER NOT NULL REFERENCES recipes(id) ON DELETE CASCADE,
	position     INTEGER NOT NULL,
	section      TEXT NOT NULL DEFAULT '',
	raw          TEXT NOT NULL,
	quantity     REAL NOT NULL DEFAULT 0,
	quantity_max REAL NOT NULL DEFAULT 0,
	unit         TEXT NOT NULL DEFAULT '',
	item         TEXT NOT NULL DEFAULT '',
	note         TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (recipe_id, position)
);

CREATE TABLE steps (
	recipe_id INTEGER NOT NULL REFERENCES recipes(id) ON DELETE CASCADE,
	position  INTEGER NOT NULL,
	section   TEXT NOT NULL DEFAULT '',
	text      TEXT NOT NULL,
	PRIMARY KEY (recipe_id, position)
);

CREATE TABLE tags (
	recipe_id INTEGER NOT NULL REFERENCES recipes(id) ON DELETE CASCADE,
	kind      TEXT NOT NULL,
	name      TEXT NOT NULL,
	PRIMARY KEY (recipe_id, kind, name)
);
CREATE INDEX tags_by_name ON tags (name, kind);

CREATE VIRTUAL TABLE recipes_fts USING fts5(
	title, description, ingredients, steps, tags,
	tokenize = 'porter unicode61 remove_diacritics 2'
);

-- Raw page cache for the Wikibooks importer, so re-imports only fetch changed pages
-- and parser improvements can be re-applied without hitting the network.
CREATE TABLE wikibooks_pages (
	page_id    INTEGER PRIMARY KEY,
	title      TEXT NOT NULL,
	rev_id     INTEGER NOT NULL,
	wikitext   TEXT NOT NULL,
	fetched_at TEXT NOT NULL
);
`, `
-- Wikibooks category hierarchy (e.g. the "Recipes by origin" tree that defines cuisines),
-- cached so offline re-parses classify categories the same way.
CREATE TABLE wikibooks_category_edges (
	root   TEXT NOT NULL,
	child  TEXT NOT NULL,
	parent TEXT NOT NULL,
	PRIMARY KEY (root, child, parent)
);
`, `
ALTER TABLE recipes ADD COLUMN author TEXT NOT NULL DEFAULT '';
UPDATE recipes SET author = 'Wikibooks contributors' WHERE source = 'wikibooks';
`, `
-- Pages recipes were imported from (their JSON-LD and metadata, as JSON), keyed like the
-- recipe's source_id, so imports can be rebuilt with an improved reader without refetching.
CREATE TABLE web_pages (
	source_id  TEXT PRIMARY KEY,
	page       TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
`}

func (s *Store) migrate() error {
	var version int
	if err := s.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	for i := version; i < len(migrations); i++ {
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(migrations[i]); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
		if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, i+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

func now() string { return time.Now().UTC().Format(time.RFC3339) }

// Upsert inserts r, or replaces the existing recipe with the same (Source, SourceID).
// It returns the recipe's id and sets r.ID and r.Slug.
func (s *Store) Upsert(ctx context.Context, r *recipe.Recipe) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	id, err := upsertTx(ctx, tx, r)
	if err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

// UpsertMany upserts recipes in a single transaction, which is much faster for bulk imports.
func (s *Store) UpsertMany(ctx context.Context, rs []*recipe.Recipe) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, r := range rs {
		if _, err := upsertTx(ctx, tx, r); err != nil {
			return fmt.Errorf("%s: %w", r.Title, err)
		}
	}
	return tx.Commit()
}

func upsertTx(ctx context.Context, tx *sql.Tx, r *recipe.Recipe) (int64, error) {
	var id int64
	if r.SourceID != "" {
		err := tx.QueryRowContext(ctx, `SELECT id FROM recipes WHERE source = ? AND source_id = ?`,
			r.Source, r.SourceID).Scan(&id)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
	}

	slug, err := uniqueSlug(ctx, tx, Slugify(r.Title), id)
	if err != nil {
		return 0, err
	}
	r.Slug = slug

	var sourceID any
	if r.SourceID != "" {
		sourceID = r.SourceID
	}
	ts := now()
	cols := []any{slug, r.Title, r.Description, r.Source, sourceID, r.SourceURL, r.License, r.Attribution,
		r.Servings, r.ServingsText, r.Yield, r.PrepMinutes, r.CookMinutes, r.TotalMinutes, r.TimeText,
		r.Difficulty, r.ImageURL, r.Notes, r.Incomplete, r.Author}

	if id == 0 {
		res, err := tx.ExecContext(ctx, `INSERT INTO recipes (slug, title, description, source, source_id,
			source_url, license, attribution, servings, servings_text, yield, prep_minutes, cook_minutes,
			total_minutes, time_text, difficulty, image_url, notes, incomplete, author, created_at, updated_at)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, append(cols, ts, ts)...)
		if err != nil {
			return 0, err
		}
		if id, err = res.LastInsertId(); err != nil {
			return 0, err
		}
	} else {
		if _, err := tx.ExecContext(ctx, `UPDATE recipes SET slug=?, title=?, description=?, source=?,
			source_id=?, source_url=?, license=?, attribution=?, servings=?, servings_text=?, yield=?,
			prep_minutes=?, cook_minutes=?, total_minutes=?, time_text=?, difficulty=?, image_url=?,
			notes=?, incomplete=?, author=?, updated_at=? WHERE id=?`, append(cols, ts, id)...); err != nil {
			return 0, err
		}
		for _, q := range []string{
			`DELETE FROM ingredients WHERE recipe_id = ?`,
			`DELETE FROM steps WHERE recipe_id = ?`,
			`DELETE FROM tags WHERE recipe_id = ?`,
			`DELETE FROM recipes_fts WHERE rowid = ?`,
		} {
			if _, err := tx.ExecContext(ctx, q, id); err != nil {
				return 0, err
			}
		}
	}
	r.ID = id

	var ingText, stepText, tagText []string
	for i, in := range r.Ingredients {
		if _, err := tx.ExecContext(ctx, `INSERT INTO ingredients (recipe_id, position, section, raw,
			quantity, quantity_max, unit, item, note) VALUES (?,?,?,?,?,?,?,?,?)`,
			id, i, in.Section, in.Raw, in.Quantity, in.QuantityMax, in.Unit, in.Item, in.Note); err != nil {
			return 0, err
		}
		ingText = append(ingText, in.Raw)
	}
	for i, st := range r.Steps {
		if _, err := tx.ExecContext(ctx, `INSERT INTO steps (recipe_id, position, section, text)
			VALUES (?,?,?,?)`, id, i, st.Section, st.Text); err != nil {
			return 0, err
		}
		stepText = append(stepText, st.Text)
	}
	for _, t := range r.Tags {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO tags (recipe_id, kind, name) VALUES (?,?,?)`,
			id, t.Kind, strings.ToLower(t.Name)); err != nil {
			return 0, err
		}
		tagText = append(tagText, t.Name)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO recipes_fts (rowid, title, description, ingredients,
		steps, tags) VALUES (?,?,?,?,?,?)`, id, r.Title, r.Description,
		strings.Join(ingText, "\n"), strings.Join(stepText, "\n"), strings.Join(tagText, "\n")); err != nil {
		return 0, err
	}
	return id, nil
}

func uniqueSlug(ctx context.Context, tx *sql.Tx, base string, selfID int64) (string, error) {
	if base == "" {
		base = "recipe"
	}
	for n := 1; ; n++ {
		slug := base
		if n > 1 {
			slug = base + "-" + strconv.Itoa(n)
		}
		var other int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM recipes WHERE slug = ?`, slug).Scan(&other)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && other == selfID) {
			return slug, nil
		}
		if err != nil {
			return "", err
		}
	}
}

// DeleteSourceExcept removes recipes from source whose source_id is not in keep.
// Importers use it to drop recipes that disappeared upstream. It returns the count removed.
func (s *Store) DeleteSourceExcept(ctx context.Context, source string, keep map[string]bool) (int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, source_id FROM recipes WHERE source = ?`, source)
	if err != nil {
		return 0, err
	}
	var drop []int64
	for rows.Next() {
		var id int64
		var sid sql.NullString
		if err := rows.Scan(&id, &sid); err != nil {
			rows.Close()
			return 0, err
		}
		if !keep[sid.String] {
			drop = append(drop, id)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, id := range drop {
		if err := s.Delete(ctx, id); err != nil {
			return 0, err
		}
	}
	return len(drop), nil
}

// Delete removes a recipe by id.
func (s *Store) Delete(ctx context.Context, id int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM recipes_fts WHERE rowid = ?`, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM web_pages WHERE source_id =
		(SELECT source_id FROM recipes WHERE id = ? AND source = 'url')`, id); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM recipes WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

// Get loads a full recipe by numeric id or slug.
func (s *Store) Get(ctx context.Context, idOrSlug string) (*recipe.Recipe, error) {
	where, arg := `slug = ?`, any(idOrSlug)
	if id, err := strconv.ParseInt(idOrSlug, 10, 64); err == nil {
		where, arg = `id = ?`, id
	}
	r := &recipe.Recipe{}
	var sourceID sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT id, slug, title, description, source, source_id, source_url,
		license, attribution, servings, servings_text, yield, prep_minutes, cook_minutes, total_minutes,
		time_text, difficulty, image_url, notes, incomplete, author FROM recipes WHERE `+where, arg).Scan(
		&r.ID, &r.Slug, &r.Title, &r.Description, &r.Source, &sourceID, &r.SourceURL, &r.License,
		&r.Attribution, &r.Servings, &r.ServingsText, &r.Yield, &r.PrepMinutes, &r.CookMinutes,
		&r.TotalMinutes, &r.TimeText, &r.Difficulty, &r.ImageURL, &r.Notes, &r.Incomplete, &r.Author)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r.SourceID = sourceID.String

	rows, err := s.db.QueryContext(ctx, `SELECT section, raw, quantity, quantity_max, unit, item, note
		FROM ingredients WHERE recipe_id = ? ORDER BY position`, r.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var in recipe.Ingredient
		if err := rows.Scan(&in.Section, &in.Raw, &in.Quantity, &in.QuantityMax, &in.Unit, &in.Item, &in.Note); err != nil {
			rows.Close()
			return nil, err
		}
		r.Ingredients = append(r.Ingredients, in)
	}
	rows.Close()

	rows, err = s.db.QueryContext(ctx, `SELECT section, text FROM steps WHERE recipe_id = ? ORDER BY position`, r.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var st recipe.Step
		if err := rows.Scan(&st.Section, &st.Text); err != nil {
			rows.Close()
			return nil, err
		}
		r.Steps = append(r.Steps, st)
	}
	rows.Close()

	rows, err = s.db.QueryContext(ctx, `SELECT kind, name FROM tags WHERE recipe_id = ? ORDER BY kind, name`, r.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var t recipe.Tag
		if err := rows.Scan(&t.Kind, &t.Name); err != nil {
			return nil, err
		}
		r.Tags = append(r.Tags, t)
	}
	return r, rows.Err()
}

// PutWebPage caches the page an imported recipe came from.
func (s *Store) PutWebPage(ctx context.Context, sourceID string, page []byte) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO web_pages (source_id, page, updated_at) VALUES (?, ?, ?)
		ON CONFLICT (source_id) DO UPDATE SET page = excluded.page, updated_at = excluded.updated_at`,
		sourceID, string(page), now())
	return err
}

// EachWebPage calls fn with every cached page.
func (s *Store) EachWebPage(ctx context.Context, fn func(sourceID string, page []byte) error) error {
	rows, err := s.db.QueryContext(ctx, `SELECT source_id, page FROM web_pages ORDER BY source_id`)
	if err != nil {
		return err
	}
	type row struct {
		key  string
		page []byte
	}
	var all []row // read everything first: fn may write, and SQLite connections are few
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.key, &r.page); err != nil {
			rows.Close()
			return err
		}
		all = append(all, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, r := range all {
		if err := fn(r.key, r.page); err != nil {
			return err
		}
	}
	return nil
}

// SourceIDs returns the source ids of a source's recipes.
func (s *Store) SourceIDs(ctx context.Context, source string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT source_id FROM recipes WHERE source = ? AND source_id IS NOT NULL`, source)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// Exists reports whether a recipe with this source and source id is stored.
func (s *Store) Exists(ctx context.Context, source, sourceID string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM recipes WHERE source = ? AND source_id = ?`,
		source, sourceID).Scan(&n)
	return n > 0, err
}

// IDs returns every recipe's id, optionally limited to one source, in title order.
func (s *Store) IDs(ctx context.Context, source string) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM recipes WHERE ? = '' OR source = ?
		ORDER BY title COLLATE NOCASE, id`, source, source)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// Count returns the number of recipes, optionally limited to one source.
func (s *Store) Count(ctx context.Context, source string) (int, error) {
	var n int
	q, args := `SELECT count(*) FROM recipes`, []any{}
	if source != "" {
		q, args = q+` WHERE source = ?`, append(args, source)
	}
	err := s.db.QueryRowContext(ctx, q, args...).Scan(&n)
	return n, err
}
