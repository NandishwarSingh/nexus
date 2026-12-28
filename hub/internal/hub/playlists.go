package hub

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/NandishwarSingh/nexus/hub/internal/vault"
)

// Playlists are the owner's own orderings of songs. They live in the vault, so a locked
// hub keeps them out of sight, and a song in one that isn't removed is kept by the nightly clean-up.

const (
	playlistMost = 500
	playlistBin  = 30 * 24 * time.Hour
)

type Playlist struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	About   string   `json:"about,omitempty"`
	N       int      `json:"n"`
	Len     int      `json:"len"`
	Pics    []string `json:"pics"`
	Changed string   `json:"changed"`
	Has     bool     `json:"has,omitempty"`
	Songs   []View   `json:"songs,omitempty"`
}

func newPlaylistID() (string, error) {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func playlistTx(ctx context.Context, db *sql.DB, f func(*sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := f(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// touchPlaylist sets changed, and moves it to the end of the same-second ties in the list order.
func touchPlaylist(ctx context.Context, tx *sql.Tx, id string) error {
	var next int64
	if err := tx.QueryRowContext(ctx, `SELECT coalesce(max(rowid), 0) + 1 FROM playlists`).Scan(&next); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE playlists SET changed = ?, rowid = ? WHERE id = ?`, time.Now().Unix(), next, id)
	return err
}

func cleanPlaylist(name, about string) (string, string, error) {
	name, about = strings.TrimSpace(name), strings.TrimSpace(about)
	if n := utf8.RuneCountInString(name); n < 1 || n > 80 {
		return "", "", bad("a playlist needs a name of 1 to 80 letters")
	}
	if utf8.RuneCountInString(about) > 300 {
		return "", "", bad("a playlist's description can be at most 300 letters")
	}
	return name, about, nil
}

func checkPlaylistName(ctx context.Context, tx *sql.Tx, name, except string) error {
	rows, err := tx.QueryContext(ctx, `SELECT id, name FROM playlists WHERE gone = 0`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, other string
		if err := rows.Scan(&id, &other); err != nil {
			return err
		}
		if id != except && strings.EqualFold(other, name) {
			return bad(fmt.Sprintf("a playlist named %q is already here; %q cannot be used because two lists may not have the same name", other, name))
		}
	}
	return rows.Err()
}

func (h *Hub) songsInPublic(ctx context.Context, ids []string) (map[string]bool, error) {
	out := map[string]bool{}
	for start := 0; start < len(ids); start += 400 {
		part := ids[start:min(start+400, len(ids))]
		marks := strings.TrimSuffix(strings.Repeat("?,", len(part)), ",")
		args := make([]any, len(part))
		for k, id := range part {
			args[k] = id
		}
		rows, err := h.DB.QueryContext(ctx, `SELECT id FROM items WHERE kind = 'song' AND id IN (`+marks+`)`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, err
			}
			out[id] = true
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	return out, nil
}

// requirePlaylistSongs checks every item is a song, and names the first that isn't.
func (h *Hub) requirePlaylistSongs(ctx context.Context, items []string) error {
	var pub []string
	seen := map[string]bool{}
	own := false
	for _, id := range items {
		if seen[id] {
			continue
		}
		seen[id] = true
		if strings.HasPrefix(id, "lib-") {
			own = true
		} else {
			pub = append(pub, id)
		}
	}
	have, err := h.songsInPublic(ctx, pub)
	if err != nil {
		return err
	}
	if own && h.Lib != nil {
		views := h.ownViews(ctx)
		for id := range seen {
			if v, ok := views[id]; ok && strings.HasPrefix(id, "lib-") && v.Kind == "song" {
				have[id] = true
			}
		}
	}
	for _, id := range items {
		if !have[id] {
			return bad(fmt.Sprintf("only songs can go in a playlist, and %q is not a song", id))
		}
	}
	return nil
}

type playlistSong struct {
	sec int
	img string
}

// playlistLookup gets the length and picture of the songs that are still here.
func (h *Hub) playlistLookup(ctx context.Context, ids []string) (map[string]playlistSong, error) {
	out := map[string]playlistSong{}
	var pub, own []string
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		if strings.HasPrefix(id, "lib-") {
			own = append(own, id)
		} else {
			pub = append(pub, id)
		}
	}
	for start := 0; start < len(pub); start += 400 {
		part := pub[start:min(start+400, len(pub))]
		marks := strings.TrimSuffix(strings.Repeat("?,", len(part)), ",")
		args := make([]any, len(part))
		for k, id := range part {
			args[k] = id
		}
		rows, err := h.DB.QueryContext(ctx, `SELECT id, len, img_state FROM items WHERE id IN (`+marks+`)`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id, state string
			var sec int
			if err := rows.Scan(&id, &sec, &state); err != nil {
				rows.Close()
				return nil, err
			}
			info := playlistSong{sec: sec}
			if state == "ok" {
				info.img = "/img/" + id + ".jpg"
			}
			out[id] = info
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	if len(own) > 0 && h.Lib != nil {
		views := h.ownViews(ctx)
		for _, id := range own {
			if v, ok := views[id]; ok {
				out[id] = playlistSong{sec: clockSeconds(v.Len), img: v.Img}
			}
		}
	}
	return out, nil
}

func clockSeconds(s string) int {
	if s == "" {
		return 0
	}
	n := 0
	for _, part := range strings.Split(s, ":") {
		x, _ := strconv.Atoi(part)
		n = n*60 + x
	}
	return n
}

// allSongs guesses the whole length from the songs whose length is known.
func allSongs(length, timed, n int) int {
	if timed == 0 {
		return 0
	}
	return length * n / timed
}

func playlistCounts(ids []string, look map[string]playlistSong) (n, length int, pics []string) {
	pics = []string{}
	timed := 0
	defer func() { length = allSongs(length, timed, n) }()
	for _, id := range ids {
		info, ok := look[id]
		if !ok {
			continue
		}
		n++
		if info.sec > 0 {
			timed++
		}
		length += info.sec
		if info.img != "" && len(pics) < 4 {
			pics = append(pics, info.img)
		}
	}
	return
}

func viewCounts(vs []View) (n, length int, pics []string) {
	pics = []string{}
	timed := 0
	defer func() { length = allSongs(length, timed, n) }()
	for _, v := range vs {
		n++
		if v.Len != "" {
			timed++
		}
		length += clockSeconds(v.Len)
		if v.Img != "" && len(pics) < 4 {
			pics = append(pics, v.Img)
		}
	}
	return
}

// MakePlaylist starts a list, checking its name and songs first.
func (h *Hub) MakePlaylist(ctx context.Context, name, about string, items []string) (Playlist, error) {
	var id string
	err := h.Vault.With(func(db *sql.DB) error {
		name, about, err := cleanPlaylist(name, about)
		if err != nil {
			return err
		}
		return playlistTx(ctx, db, func(tx *sql.Tx) error {
			if err := checkPlaylistName(ctx, tx, name, ""); err != nil {
				return err
			}
			ids := []string{}
			seen := map[string]bool{}
			for _, it := range items {
				if seen[it] {
					continue
				}
				seen[it] = true
				ids = append(ids, it)
			}
			if err := h.requirePlaylistSongs(ctx, ids); err != nil {
				return err
			}
			if len(ids) > playlistMost {
				return bad(fmt.Sprintf("a playlist can hold at most %d songs", playlistMost))
			}
			if id, err = newPlaylistID(); err != nil {
				return err
			}
			now := time.Now().Unix()
			if _, err := tx.ExecContext(ctx, `INSERT INTO playlists (id, name, about, made, changed) VALUES (?, ?, ?, ?, ?)`, id, name, about, now, now); err != nil {
				return err
			}
			for k, it := range ids {
				if _, err := tx.ExecContext(ctx, `INSERT INTO playlist_songs (list, item, place, at) VALUES (?, ?, ?, ?)`, id, it, k, now); err != nil {
					return err
				}
			}
			return nil
		})
	})
	if err != nil {
		return Playlist{}, err
	}
	return h.ReadPlaylist(ctx, id)
}

// Playlists gives the lists that aren't removed, newest change first, without their songs.
func (h *Hub) Playlists(ctx context.Context, item string) ([]Playlist, error) {
	out := []Playlist{}
	var members [][]string
	err := h.Vault.With(func(db *sql.DB) error {
		rows, err := db.QueryContext(ctx, `SELECT p.id, p.name, p.about, p.changed, s.item
			FROM playlists p LEFT JOIN playlist_songs s ON s.list = p.id
			WHERE p.gone = 0
			ORDER BY p.changed DESC, p.rowid DESC, s.place, s.item`)
		if err != nil {
			return err
		}
		defer rows.Close()
		at := map[string]int{}
		for rows.Next() {
			var id, name, about string
			var changed int64
			var song sql.NullString
			if err := rows.Scan(&id, &name, &about, &changed, &song); err != nil {
				return err
			}
			k, ok := at[id]
			if !ok {
				k = len(out)
				at[id] = k
				out = append(out, Playlist{ID: id, Name: name, About: about, Changed: time.Unix(changed, 0).UTC().Format(time.RFC3339), Pics: []string{}})
				members = append(members, nil)
			}
			if song.Valid {
				members[k] = append(members[k], song.String)
				if item != "" && song.String == item {
					out[k].Has = true
				}
			}
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	var all []string
	for _, ids := range members {
		all = append(all, ids...)
	}
	look, err := h.playlistLookup(ctx, all)
	if err != nil {
		return nil, err
	}
	for k := range out {
		n, length, pics := playlistCounts(members[k], look)
		out[k].N, out[k].Len, out[k].Pics = n, length, pics
	}
	return out, nil
}

// ReadPlaylist gives one list with its songs in order. A removed or unknown one is not here.
func (h *Hub) ReadPlaylist(ctx context.Context, id string) (Playlist, error) {
	var p Playlist
	var ids []string
	err := h.Vault.With(func(db *sql.DB) error {
		var changed int64
		err := db.QueryRowContext(ctx, `SELECT id, name, about, changed FROM playlists WHERE id = ? AND gone = 0`, id).Scan(&p.ID, &p.Name, &p.About, &changed)
		if errors.Is(err, sql.ErrNoRows) {
			return os.ErrNotExist
		}
		if err != nil {
			return err
		}
		p.Changed = time.Unix(changed, 0).UTC().Format(time.RFC3339)
		rows, err := db.QueryContext(ctx, `SELECT item FROM playlist_songs WHERE list = ? ORDER BY place, at, item`, id)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var it string
			if err := rows.Scan(&it); err != nil {
				return err
			}
			ids = append(ids, it)
		}
		return rows.Err()
	})
	if err != nil {
		return Playlist{}, err
	}
	vs, err := h.Views(ctx, ids)
	if err != nil {
		return Playlist{}, err
	}
	p.Songs = vs
	p.N, p.Len, p.Pics = viewCounts(vs)
	return p, nil
}

// EditPlaylist changes a list's name and description.
func (h *Hub) EditPlaylist(ctx context.Context, id, name, about string) error {
	return h.Vault.With(func(db *sql.DB) error {
		return playlistTx(ctx, db, func(tx *sql.Tx) error {
			var gone int
			err := tx.QueryRowContext(ctx, `SELECT gone FROM playlists WHERE id = ?`, id).Scan(&gone)
			if errors.Is(err, sql.ErrNoRows) {
				return os.ErrNotExist
			}
			if err != nil {
				return err
			}
			if gone != 0 {
				return os.ErrNotExist
			}
			name, about, err = cleanPlaylist(name, about)
			if err != nil {
				return err
			}
			if err := checkPlaylistName(ctx, tx, name, id); err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, `UPDATE playlists SET name = ?, about = ? WHERE id = ? AND gone = 0`, name, about, id); err != nil {
				return err
			}
			return touchPlaylist(ctx, tx, id)
		})
	})
}

// AddToPlaylist puts songs at the end, in the order given, skipping ones already there.
func (h *Hub) AddToPlaylist(ctx context.Context, id string, items []string) (added int, err error) {
	err = h.Vault.With(func(db *sql.DB) error {
		return playlistTx(ctx, db, func(tx *sql.Tx) error {
			var gone int
			err := tx.QueryRowContext(ctx, `SELECT gone FROM playlists WHERE id = ?`, id).Scan(&gone)
			if errors.Is(err, sql.ErrNoRows) {
				return os.ErrNotExist
			}
			if err != nil {
				return err
			}
			if gone != 0 {
				return os.ErrNotExist
			}
			rows, err := tx.QueryContext(ctx, `SELECT item, place FROM playlist_songs WHERE list = ?`, id)
			if err != nil {
				return err
			}
			have := map[string]bool{}
			maxPlace := -1
			for rows.Next() {
				var it string
				var place int
				if err := rows.Scan(&it, &place); err != nil {
					rows.Close()
					return err
				}
				have[it] = true
				if place > maxPlace {
					maxPlace = place
				}
			}
			if err := rows.Err(); err != nil {
				rows.Close()
				return err
			}
			rows.Close()
			var add []string
			seen := map[string]bool{}
			for _, it := range items {
				if have[it] || seen[it] {
					continue
				}
				seen[it] = true
				add = append(add, it)
			}
			if err := h.requirePlaylistSongs(ctx, add); err != nil {
				return err
			}
			if len(have)+len(add) > playlistMost {
				return bad(fmt.Sprintf("a playlist can hold at most %d songs", playlistMost))
			}
			if len(add) == 0 {
				return nil
			}
			now := time.Now().Unix()
			for k, it := range add {
				if _, err := tx.ExecContext(ctx, `INSERT INTO playlist_songs (list, item, place, at) VALUES (?, ?, ?, ?)`, id, it, maxPlace+1+k, now); err != nil {
					return err
				}
			}
			if err := touchPlaylist(ctx, tx, id); err != nil {
				return err
			}
			added = len(add)
			return nil
		})
	})
	return added, err
}

// TakeFromPlaylist removes one song, leaving the rest in the same order.
func (h *Hub) TakeFromPlaylist(ctx context.Context, id, item string) error {
	return h.Vault.With(func(db *sql.DB) error {
		return playlistTx(ctx, db, func(tx *sql.Tx) error {
			var gone int
			err := tx.QueryRowContext(ctx, `SELECT gone FROM playlists WHERE id = ?`, id).Scan(&gone)
			if errors.Is(err, sql.ErrNoRows) {
				return os.ErrNotExist
			}
			if err != nil {
				return err
			}
			if gone != 0 {
				return os.ErrNotExist
			}
			r, err := tx.ExecContext(ctx, `DELETE FROM playlist_songs WHERE list = ? AND item = ?`, id, item)
			if err != nil {
				return err
			}
			if n, _ := r.RowsAffected(); n == 0 {
				return nil
			}
			return touchPlaylist(ctx, tx, id)
		})
	})
}

// OrderPlaylist sets the whole order, and refuses anything but exactly the songs already in it.
func (h *Hub) OrderPlaylist(ctx context.Context, id string, items []string) error {
	return h.Vault.With(func(db *sql.DB) error {
		return playlistTx(ctx, db, func(tx *sql.Tx) error {
			var gone int
			err := tx.QueryRowContext(ctx, `SELECT gone FROM playlists WHERE id = ?`, id).Scan(&gone)
			if errors.Is(err, sql.ErrNoRows) {
				return os.ErrNotExist
			}
			if err != nil {
				return err
			}
			if gone != 0 {
				return os.ErrNotExist
			}
			rows, err := tx.QueryContext(ctx, `SELECT item FROM playlist_songs WHERE list = ?`, id)
			if err != nil {
				return err
			}
			current := map[string]bool{}
			for rows.Next() {
				var it string
				if err := rows.Scan(&it); err != nil {
					rows.Close()
					return err
				}
				current[it] = true
			}
			if err := rows.Err(); err != nil {
				rows.Close()
				return err
			}
			rows.Close()
			seen := map[string]bool{}
			for _, it := range items {
				if seen[it] {
					return bad(fmt.Sprintf("%q is in the order twice", it))
				}
				if !current[it] {
					return bad(fmt.Sprintf("%q is not in this playlist", it))
				}
				seen[it] = true
			}
			if len(seen) != len(current) {
				missing := ""
				for it := range current {
					if !seen[it] {
						missing = it
						break
					}
				}
				return bad(fmt.Sprintf("%q is missing from the order", missing))
			}
			for k, it := range items {
				if _, err := tx.ExecContext(ctx, `UPDATE playlist_songs SET place = ? WHERE list = ? AND item = ?`, k, id, it); err != nil {
					return err
				}
			}
			return touchPlaylist(ctx, tx, id)
		})
	})
}

// RemovePlaylist marks a list as gone, or brings it and its songs back.
func (h *Hub) RemovePlaylist(ctx context.Context, id string, back bool) error {
	return h.Vault.With(func(db *sql.DB) error {
		return playlistTx(ctx, db, func(tx *sql.Tx) error {
			var name string
			var gone int
			err := tx.QueryRowContext(ctx, `SELECT name, gone FROM playlists WHERE id = ?`, id).Scan(&name, &gone)
			if errors.Is(err, sql.ErrNoRows) {
				return os.ErrNotExist
			}
			if err != nil {
				return err
			}
			if back {
				if gone == 0 {
					return nil
				}
				if err := checkPlaylistName(ctx, tx, name, id); err != nil {
					return err
				}
			} else if gone != 0 {
				return nil
			}
			v := 0
			if !back {
				v = 1
			}
			if _, err = tx.ExecContext(ctx, `UPDATE playlists SET gone = ? WHERE id = ?`, v, id); err != nil {
				return err
			}
			return touchPlaylist(ctx, tx, id)
		})
	})
}

// EmptyPlaylists deletes for good the lists removed more than thirty days ago.
func (h *Hub) EmptyPlaylists(ctx context.Context, now time.Time) error {
	err := h.Vault.With(func(db *sql.DB) error {
		return playlistTx(ctx, db, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `DELETE FROM playlists WHERE gone = 1 AND changed < ?`, now.Add(-playlistBin).Unix())
			return err
		})
	})
	if errors.Is(err, vault.ErrLocked) {
		return nil
	}
	return err
}

func (h *Hub) playlistRoutes(on route2) {
	on("GET /api/playlists", func(w http.ResponseWriter, r *http.Request) error {
		l, err := h.Playlists(r.Context(), r.URL.Query().Get("item"))
		if err != nil {
			return err
		}
		return reply(w, map[string]any{"playlists": l})
	})
	on("POST /api/playlists", func(w http.ResponseWriter, r *http.Request) error {
		var b struct {
			Name, About string
			Items       []string
		}
		if err := read(w, r, &b); err != nil {
			return err
		}
		p, err := h.MakePlaylist(r.Context(), b.Name, b.About, b.Items)
		if err != nil {
			return err
		}
		return reply(w, p)
	})
	on("GET /api/playlists/{id}", func(w http.ResponseWriter, r *http.Request) error {
		p, err := h.ReadPlaylist(r.Context(), r.PathValue("id"))
		if err != nil {
			return err
		}
		return reply(w, p)
	})
	on("PATCH /api/playlists/{id}", func(w http.ResponseWriter, r *http.Request) error {
		var b struct {
			Name  *string
			About *string
		}
		if err := read(w, r, &b); err != nil {
			return err
		}
		id := r.PathValue("id")
		p, err := h.ReadPlaylist(r.Context(), id)
		if err != nil {
			return err
		}
		name, about := p.Name, p.About
		if b.Name != nil {
			name = *b.Name
		}
		if b.About != nil {
			about = *b.About
		}
		if err := h.EditPlaylist(r.Context(), id, name, about); err != nil {
			return err
		}
		return reply(w, map[string]bool{"ok": true})
	})
	on("DELETE /api/playlists/{id}", func(w http.ResponseWriter, r *http.Request) error {
		if err := h.RemovePlaylist(r.Context(), r.PathValue("id"), false); err != nil {
			return err
		}
		return reply(w, map[string]bool{"ok": true})
	})
	on("POST /api/playlists/{id}/back", func(w http.ResponseWriter, r *http.Request) error {
		if err := h.RemovePlaylist(r.Context(), r.PathValue("id"), true); err != nil {
			return err
		}
		return reply(w, map[string]bool{"ok": true})
	})
	on("POST /api/playlists/{id}/songs", func(w http.ResponseWriter, r *http.Request) error {
		var b struct{ Items []string }
		if err := read(w, r, &b); err != nil {
			return err
		}
		n, err := h.AddToPlaylist(r.Context(), r.PathValue("id"), b.Items)
		if err != nil {
			return err
		}
		return reply(w, map[string]int{"added": n})
	})
	on("PUT /api/playlists/{id}/songs", func(w http.ResponseWriter, r *http.Request) error {
		var b struct{ Items []string }
		if err := read(w, r, &b); err != nil {
			return err
		}
		if err := h.OrderPlaylist(r.Context(), r.PathValue("id"), b.Items); err != nil {
			return err
		}
		return reply(w, map[string]bool{"ok": true})
	})
	on("DELETE /api/playlists/{id}/songs/{item}", func(w http.ResponseWriter, r *http.Request) error {
		if err := h.TakeFromPlaylist(r.Context(), r.PathValue("id"), r.PathValue("item")); err != nil {
			return err
		}
		return reply(w, map[string]bool{"ok": true})
	})
}
