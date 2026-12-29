package store

import (
	"context"
	"database/sql"
	"strings"
)

// NoPage is what a thing has instead of a Wikidata id when Wikidata has no page about it.
const NoPage = "-"

// IsQ says whether this is an id of Wikidata's, such as Q388.
func IsQ(id string) bool {
	return len(id) > 1 && id[0] == 'Q' && strings.Trim(id[1:], "0123456789") == ""
}

// WikidataPage is the address of a Wikidata id.
func WikidataPage(q string) string { return "https://www.wikidata.org/wiki/" + q }

// Pin says which Wikidata page a thing is. What the page it was taken for before had to say goes,
// and when the right one is on the map already under Wikidata's own name, the two become one.
func Pin(ctx context.Context, tx *sql.Tx, id, wd string) error {
	var was string
	if err := tx.QueryRowContext(ctx, `SELECT wd FROM nodes WHERE id = ?`, id).Scan(&was); err != nil || was == wd {
		return err
	}
	if IsQ(was) {
		if _, err := tx.ExecContext(ctx, `DELETE FROM links WHERE (a = ? OR b = ?) AND source = ?`, id, id, WikidataPage(was)); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE nodes SET about = '' WHERE id = ?`, id); err != nil {
			return err
		}
	}
	// A page that wasn't known before has to be asked, even if a search for the thing came to nothing.
	if _, err := tx.ExecContext(ctx, `UPDATE nodes SET wd = ?, looked = 0 WHERE id = ?`, wd, id); err != nil {
		return err
	}
	if !IsQ(wd) || wd == id {
		return nil
	}
	var twin int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM nodes WHERE id = ?`, wd).Scan(&twin); err != nil || twin == 0 {
		return err
	}
	for _, do := range []string{
		`UPDATE OR IGNORE links SET a = ?1 WHERE a = ?2 AND b <> ?1`,
		`UPDATE OR IGNORE links SET b = ?1 WHERE b = ?2 AND a <> ?1`,
		`UPDATE OR IGNORE mentions SET node = ?1 WHERE node = ?2`,
		`UPDATE topics SET node = ?1 WHERE node = ?2`,
		`UPDATE nodes SET topic = CASE topic WHEN '' THEN (SELECT topic FROM nodes WHERE id = ?2) ELSE topic END WHERE id = ?1`,
		// What is still tied to it was there twice, and goes along.
		`DELETE FROM nodes WHERE id = ?2`,
	} {
		if _, err := tx.ExecContext(ctx, do, id, wd); err != nil {
			return err
		}
	}
	return nil
}
