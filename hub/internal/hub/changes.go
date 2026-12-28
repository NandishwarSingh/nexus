package hub

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"
)

// An assistant can change things: the map, the sources, what's in the feed. A page it read may have
// talked it into something, so nothing it does is final. Each change is written down together with
// what puts it back, and the owner can do that with one tap.

// Step is one statement, for the open database or for the locked one.
type Step struct {
	Vault bool   `json:"vault,omitempty"`
	SQL   string `json:"sql"`
	Args  []any  `json:"args,omitempty"`
}

func step(sql string, args ...any) Step   { return Step{false, sql, args} }
func locked(sql string, args ...any) Step { return Step{true, sql, args} }

type Change struct {
	ID     int64  `json:"id"`
	At     string `json:"at"`
	Who    string `json:"who"`
	Tool   string `json:"tool"`
	What   string `json:"what"`
	Undone bool   `json:"undone,omitempty"`
}

// change does all of it or nothing, and writes it down. What an assistant did says something about the
// owner, so the note is in the locked part, and nothing can be changed while that is locked.
func (h *Hub) change(ctx context.Context, who, tool, what string, do, back []Step) (id int64, err error) {
	b, err := json.Marshal(back)
	if err != nil {
		return 0, err
	}
	err = h.steps(ctx, do, func(tx *sql.Tx) error {
		r, err := tx.ExecContext(ctx, `INSERT INTO changes (at, who, tool, what, back) VALUES (?, ?, ?, ?, ?)`, time.Now().Unix(), who, tool, what, string(b))
		if err == nil {
			id, err = r.LastInsertId()
		}
		return err
	})
	return id, err
}

func (h *Hub) steps(ctx context.Context, l []Step, note func(*sql.Tx) error) error {
	run := func(tx *sql.Tx, vault bool) error {
		for _, s := range l {
			if s.Vault == vault {
				if _, err := tx.ExecContext(ctx, s.SQL, s.Args...); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return h.Vault.With(func(db *sql.DB) error {
		private, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer private.Rollback()
		if err := errors.Join(run(private, true), note(private)); err != nil {
			return err
		}
		open, err := h.DB.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer open.Rollback()
		if err := run(open, false); err != nil {
			return err
		}
		if err := open.Commit(); err != nil {
			return err
		}
		return private.Commit()
	})
}

// Changes lists what assistants changed, the newest first.
func (h *Hub) Changes(ctx context.Context, most int) ([]Change, error) {
	out := []Change{}
	err := h.Vault.With(func(db *sql.DB) error {
		rows, err := db.QueryContext(ctx, `SELECT id, at, who, tool, what, undone FROM changes ORDER BY id DESC LIMIT ?`, most)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c Change
			var at, undone int64
			if err := rows.Scan(&c.ID, &at, &c.Who, &c.Tool, &c.What, &undone); err != nil {
				return err
			}
			c.At, c.Undone = time.Unix(at, 0).UTC().Format(time.RFC3339), undone > 0
			out = append(out, c)
		}
		return rows.Err()
	})
	return out, err
}

var errUndone = failure{http.StatusConflict, "That was already put back."}

// Undo puts one change back the way it was.
func (h *Hub) Undo(ctx context.Context, id int64) error {
	var back string
	var undone int64
	err := h.Vault.With(func(db *sql.DB) error {
		return db.QueryRowContext(ctx, `SELECT back, undone FROM changes WHERE id = ?`, id).Scan(&back, &undone)
	})
	if err != nil {
		return err
	}
	if undone > 0 {
		return errUndone
	}
	var l []Step
	d := json.NewDecoder(bytes.NewReader([]byte(back)))
	d.UseNumber()
	if err := d.Decode(&l); err != nil {
		return err
	}
	for _, s := range l {
		for k, a := range s.Args {
			// Whole numbers have to stay whole: a column with numbers in it refuses 3.0.
			if n, ok := a.(json.Number); ok {
				if v, err := n.Int64(); err == nil {
					s.Args[k] = v
				} else if v, err := n.Float64(); err == nil {
					s.Args[k] = v
				}
			}
		}
	}
	err = h.steps(ctx, l, func(tx *sql.Tx) error {
		r, err := tx.ExecContext(ctx, `UPDATE changes SET undone = ? WHERE id = ? AND undone = 0`, time.Now().Unix(), id)
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n == 0 {
			return errUndone
		}
		return nil
	})
	if err != nil {
		return err
	}
	return errors.Join(h.Graph.Reload(ctx), h.DB.Judge(ctx, 0))
}

func (h *Hub) changeRoutes(on route2) {
	on("GET /api/changes", func(w http.ResponseWriter, r *http.Request) error {
		l, err := h.Changes(r.Context(), min(max(num(r, "n", 60), 1), 300))
		if err != nil {
			return err
		}
		return reply(w, map[string]any{"changes": l})
	})
	on("POST /api/changes/{id}/undo", func(w http.ResponseWriter, r *http.Request) error {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			return bad("no such change")
		}
		if err := h.Undo(r.Context(), id); err != nil {
			return err
		}
		return reply(w, map[string]bool{"ok": true})
	})
}
