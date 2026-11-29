package store

import "context"

// WikiPage is a cached Wikibooks page.
type WikiPage struct {
	PageID   int64
	Title    string
	RevID    int64
	Wikitext string
}

// WikiRevisions returns the cached revision id for every cached page, keyed by page id.
func (s *Store) WikiRevisions(ctx context.Context) (map[int64]int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT page_id, rev_id FROM wikibooks_pages`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int64{}
	for rows.Next() {
		var p, r int64
		if err := rows.Scan(&p, &r); err != nil {
			return nil, err
		}
		out[p] = r
	}
	return out, rows.Err()
}

// PutWikiPages stores or replaces cached pages.
func (s *Store) PutWikiPages(ctx context.Context, pages []WikiPage) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	ts := now()
	for _, p := range pages {
		if _, err := tx.ExecContext(ctx, `INSERT INTO wikibooks_pages (page_id, title, rev_id, wikitext, fetched_at)
			VALUES (?,?,?,?,?) ON CONFLICT (page_id) DO UPDATE SET title=excluded.title, rev_id=excluded.rev_id,
			wikitext=excluded.wikitext, fetched_at=excluded.fetched_at`,
			p.PageID, p.Title, p.RevID, p.Wikitext, ts); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeleteWikiPagesExcept drops cached pages that no longer exist upstream.
func (s *Store) DeleteWikiPagesExcept(ctx context.Context, keep map[int64]bool) error {
	revs, err := s.WikiRevisions(ctx)
	if err != nil {
		return err
	}
	for id := range revs {
		if !keep[id] {
			if _, err := s.db.ExecContext(ctx, `DELETE FROM wikibooks_pages WHERE page_id = ?`, id); err != nil {
				return err
			}
		}
	}
	return nil
}

// EachWikiPage calls fn for every cached page.
func (s *Store) EachWikiPage(ctx context.Context, fn func(WikiPage) error) error {
	rows, err := s.db.QueryContext(ctx, `SELECT page_id, title, rev_id, wikitext FROM wikibooks_pages ORDER BY page_id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var p WikiPage
		if err := rows.Scan(&p.PageID, &p.Title, &p.RevID, &p.Wikitext); err != nil {
			return err
		}
		if err := fn(p); err != nil {
			return err
		}
	}
	return rows.Err()
}

// CategoryEdge is a child→parent link in a cached Wikibooks category tree.
type CategoryEdge struct {
	Child, Parent string
}

// PutCategoryTree replaces the cached tree under root.
func (s *Store) PutCategoryTree(ctx context.Context, root string, edges []CategoryEdge) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM wikibooks_category_edges WHERE root = ?`, root); err != nil {
		return err
	}
	for _, e := range edges {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO wikibooks_category_edges (root, child, parent)
			VALUES (?,?,?)`, root, e.Child, e.Parent); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// CategoryTree returns the cached tree under root (empty if never fetched).
func (s *Store) CategoryTree(ctx context.Context, root string) ([]CategoryEdge, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT child, parent FROM wikibooks_category_edges WHERE root = ?`, root)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CategoryEdge
	for rows.Next() {
		var e CategoryEdge
		if err := rows.Scan(&e.Child, &e.Parent); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
