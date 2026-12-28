package hub

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

// SaveBookmarkChange saves or updates a bookmark and writes down how to put it back.
func (h *Hub) SaveBookmarkChange(ctx context.Context, who, raw, title, folder, note string) (Bookmark, bool, string, int64, error) {
	u, canonical, site, err := cleanBookmarkURL(raw)
	if err != nil {
		return Bookmark{}, false, "", 0, err
	}
	cleanTitle, cleanFolder, cleanNote, err := cleanFields(title, folder, note, site)
	if err != nil {
		return Bookmark{}, false, "", 0, err
	}
	id := store.ID(canonical)
	var do, back []Step
	fresh := false
	savedTitle := cleanTitle
	err = h.Vault.With(func(db *sql.DB) error {
		var oldTitle, oldFolder, oldNote string
		var oldGone int64
		err := db.QueryRowContext(ctx, `SELECT title, folder, note, gone FROM bookmarks WHERE id = ?`, id).Scan(&oldTitle, &oldFolder, &oldNote, &oldGone)
		if errors.Is(err, sql.ErrNoRows) {
			fresh = true
			do = []Step{locked(`INSERT INTO bookmarks (id, url, title, site, folder, note, at, gone, state, tries) VALUES (?, ?, ?, ?, ?, ?, ?, 0, 'new', 0)`,
				id, u, cleanTitle, site, cleanFolder, cleanNote, time.Now().Unix())}
			back = []Step{locked(`DELETE FROM bookmarks WHERE id = ?`, id)}
			return nil
		}
		if err != nil {
			return err
		}
		newTitle, newFolder, newNote := oldTitle, oldFolder, oldNote
		if strings.TrimSpace(title) != "" || newTitle == "" {
			newTitle = cleanTitle
		}
		if strings.TrimSpace(folder) != "" {
			newFolder = cleanFolder
		}
		if strings.TrimSpace(note) != "" {
			newNote = cleanNote
		}
		savedTitle = newTitle
		do = []Step{locked(`UPDATE bookmarks SET gone = 0, title = ?, folder = ?, note = ? WHERE id = ?`, newTitle, newFolder, newNote, id)}
		back = []Step{locked(`UPDATE bookmarks SET gone = ?, title = ?, folder = ?, note = ? WHERE id = ?`, oldGone, oldTitle, oldFolder, oldNote, id)}
		return nil
	})
	if err != nil {
		return Bookmark{}, false, "", 0, err
	}
	say := fmt.Sprintf("Saved %q", savedTitle)
	c, err := h.change(ctx, who, "save_bookmark", say, do, back)
	if err != nil {
		return Bookmark{}, false, "", 0, err
	}
	b, _, err := h.ReadBookmark(ctx, id)
	return b, fresh, say, c, err
}

// MakePlaylistChange makes a playlist and writes down how to take it away again.
func (h *Hub) MakePlaylistChange(ctx context.Context, who, name, about string, items []string) (Playlist, string, int64, error) {
	ids := []string{}
	seen := map[string]bool{}
	for _, it := range items {
		if seen[it] {
			continue
		}
		seen[it] = true
		ids = append(ids, it)
	}
	var id string
	err := h.Vault.With(func(db *sql.DB) error {
		var err error
		name, about, err = cleanPlaylist(name, about)
		if err != nil {
			return err
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if err := checkPlaylistName(ctx, tx, name, ""); err != nil {
			return err
		}
		if err := h.requirePlaylistSongs(ctx, ids); err != nil {
			return err
		}
		if len(ids) > playlistMost {
			return bad(fmt.Sprintf("a playlist can hold at most %d songs", playlistMost))
		}
		id, err = newPlaylistID()
		return err
	})
	if err != nil {
		return Playlist{}, "", 0, err
	}
	now := time.Now().Unix()
	do := []Step{locked(`INSERT INTO playlists (id, name, about, made, changed) VALUES (?, ?, ?, ?, ?)`, id, name, about, now, now)}
	for k, it := range ids {
		do = append(do, locked(`INSERT INTO playlist_songs (list, item, place, at) VALUES (?, ?, ?, ?)`, id, it, k, now))
	}
	back := []Step{locked(`DELETE FROM playlist_songs WHERE list = ?`, id), locked(`DELETE FROM playlists WHERE id = ?`, id)}
	say := fmt.Sprintf("Made the playlist %q", name)
	c, err := h.change(ctx, who, "make_playlist", say, do, back)
	if err != nil {
		return Playlist{}, "", 0, err
	}
	p, err := h.ReadPlaylist(ctx, id)
	return p, say, c, err
}

type playlistSongRow struct {
	item  string
	place int
	at    int64
}

// ChangePlaylistChange changes a playlist and writes down its old name, songs and order.
func (h *Hub) ChangePlaylistChange(ctx context.Context, who, id, name string, add, take, order []string) (Playlist, string, int64, error) {
	hasName := strings.TrimSpace(name) != ""
	if !hasName && len(add) == 0 && len(take) == 0 && order == nil {
		return Playlist{}, "", 0, errors.New("say what to change: a name, songs to add or take, or an order")
	}
	var do, back []Step
	var oldName, oldAbout, finalName string
	var oldMade, oldChanged, oldGone, oldRowid int64
	var oldRows []playlistSongRow
	noop := false
	err := h.Vault.With(func(db *sql.DB) error {
		err := db.QueryRowContext(ctx, `SELECT name, about, made, changed, gone, rowid FROM playlists WHERE id = ?`, id).Scan(
			&oldName, &oldAbout, &oldMade, &oldChanged, &oldGone, &oldRowid)
		if errors.Is(err, sql.ErrNoRows) {
			return os.ErrNotExist
		}
		if err != nil {
			return err
		}
		if oldGone != 0 {
			return os.ErrNotExist
		}
		finalName = oldName
		if hasName {
			n, _, err := cleanPlaylist(name, oldAbout)
			if err != nil {
				return err
			}
			finalName = n
			if err := playlistNameFree(ctx, db, finalName, id); err != nil {
				return err
			}
		}
		rows, err := db.QueryContext(ctx, `SELECT item, place, at FROM playlist_songs WHERE list = ? ORDER BY place, at, item`, id)
		if err != nil {
			return err
		}
		for rows.Next() {
			var r playlistSongRow
			if err := rows.Scan(&r.item, &r.place, &r.at); err != nil {
				rows.Close()
				return err
			}
			oldRows = append(oldRows, r)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		current := make([]string, 0, len(oldRows))
		for _, r := range oldRows {
			current = append(current, r.item)
		}
		present := map[string]bool{}
		for _, it := range current {
			present[it] = true
		}
		takeSet := map[string]bool{}
		for _, it := range take {
			takeSet[it] = true
		}
		var removed []string
		if len(takeSet) > 0 {
			kept := make([]string, 0, len(current))
			for _, it := range current {
				if takeSet[it] {
					removed = append(removed, it)
					delete(takeSet, it)
					delete(present, it)
					continue
				}
				kept = append(kept, it)
			}
			current = kept
		}
		var added []string
		seenAdd := map[string]bool{}
		for _, it := range add {
			if present[it] || seenAdd[it] {
				continue
			}
			seenAdd[it] = true
			added = append(added, it)
		}
		if len(added) > 0 {
			if err := h.requirePlaylistSongs(ctx, added); err != nil {
				return err
			}
			if len(current)+len(added) > playlistMost {
				return bad(fmt.Sprintf("a playlist can hold at most %d songs", playlistMost))
			}
			for _, it := range added {
				present[it] = true
			}
			current = append(current, added...)
		}
		if order != nil {
			seen := map[string]bool{}
			for _, it := range order {
				if seen[it] {
					return bad(fmt.Sprintf("%q is in the order twice", it))
				}
				if !present[it] {
					return bad(fmt.Sprintf("%q is not in this playlist", it))
				}
				seen[it] = true
			}
			if len(seen) != len(current) {
				missing := ""
				for _, it := range current {
					if !seen[it] {
						missing = it
						break
					}
				}
				return bad(fmt.Sprintf("%q is missing from the order", missing))
			}
			current = append([]string{}, order...)
		}
		if !hasName && len(removed) == 0 && len(added) == 0 && order == nil {
			noop = true
			return nil
		}
		now := time.Now().Unix()
		var nextRowid int64
		if err := db.QueryRowContext(ctx, `SELECT coalesce(max(rowid), 0) + 1 FROM playlists`).Scan(&nextRowid); err != nil {
			return err
		}
		places := map[string]int{}
		for _, r := range oldRows {
			if present[r.item] && !slices.Contains(added, r.item) {
				places[r.item] = r.place
			}
		}
		maxPlace := -1
		for _, p := range places {
			if p > maxPlace {
				maxPlace = p
			}
		}
		finalPlace := map[string]int{}
		if order != nil {
			for k, it := range current {
				finalPlace[it] = k
			}
		}
		if hasName {
			do = append(do, locked(`UPDATE playlists SET name = ? WHERE id = ?`, finalName, id))
		}
		for _, it := range removed {
			do = append(do, locked(`DELETE FROM playlist_songs WHERE list = ? AND item = ?`, id, it))
		}
		for k, it := range added {
			place := maxPlace + 1 + k
			if order != nil {
				place = finalPlace[it]
			}
			do = append(do, locked(`INSERT INTO playlist_songs (list, item, place, at) VALUES (?, ?, ?, ?)`, id, it, place, now))
		}
		if order != nil {
			for k, it := range current {
				do = append(do, locked(`UPDATE playlist_songs SET place = ? WHERE list = ? AND item = ?`, k, id, it))
			}
		}
		do = append(do, locked(`UPDATE playlists SET changed = ?, rowid = ? WHERE id = ?`, now, nextRowid, id))
		back = append(back, locked(`DELETE FROM playlist_songs WHERE list = ?`, id))
		for _, r := range oldRows {
			back = append(back, locked(`INSERT INTO playlist_songs (list, item, place, at) VALUES (?, ?, ?, ?)`, id, r.item, r.place, r.at))
		}
		back = append(back, locked(`UPDATE playlists SET name = ?, about = ?, made = ?, changed = ?, gone = ?, rowid = ? WHERE id = ?`,
			oldName, oldAbout, oldMade, oldChanged, oldGone, oldRowid, id))
		return nil
	})
	if err != nil {
		return Playlist{}, "", 0, err
	}
	if noop {
		p, err := h.ReadPlaylist(ctx, id)
		return p, fmt.Sprintf("Nothing changed in the playlist %q", oldName), 0, err
	}
	say := fmt.Sprintf("Changed the playlist %q", finalName)
	c, err := h.change(ctx, who, "change_playlist", say, do, back)
	if err != nil {
		return Playlist{}, "", 0, err
	}
	p, err := h.ReadPlaylist(ctx, id)
	return p, say, c, err
}

func playlistNameFree(ctx context.Context, db *sql.DB, name, except string) error {
	rows, err := db.QueryContext(ctx, `SELECT id, name FROM playlists WHERE gone = 0`)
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

// SetGoalChange adds a goal and writes down how to put things back.
func (h *Hub) SetGoalChange(ctx context.Context, who, what string) (int64, string, int64, error) {
	what = strings.Join(strings.Fields(what), " ")
	if n := utf8.RuneCountInString(what); n < 3 || n > 300 {
		return 0, "", 0, bad("say it in 3 to 300 letters")
	}
	var id int64
	var back []Step
	err := h.Vault.With(func(db *sql.DB) error {
		var n int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM aims WHERE done = 0`).Scan(&n); err != nil {
			return err
		}
		if n >= 8 {
			return bad("Eight goals at a time is the most. Remove one first.")
		}
		if err := db.QueryRowContext(ctx, `SELECT coalesce(max(id), 0) + 1 FROM aims`).Scan(&id); err != nil {
			return err
		}
		back = append([]Step{locked(`DELETE FROM aims WHERE id = ?`, id)}, markAgain()...)
		return nil
	})
	if err != nil {
		return 0, "", 0, err
	}
	do := append([]Step{locked(`INSERT INTO aims (id, what, at) VALUES (?, ?, unixepoch())`, id, what)}, markAgain()...)
	say := fmt.Sprintf("Added the goal %q", what)
	c, err := h.change(ctx, who, "set_goal", say, do, back)
	if err != nil {
		return 0, "", 0, err
	}
	h.Wake()
	return id, say, c, nil
}

// RestGoalChange rests or wakes a goal, with a way back to how it was.
func (h *Hub) RestGoalChange(ctx context.Context, who string, id int64, resting bool) (string, int64, error) {
	if id < 1 {
		return "", 0, bad("there's no goal with that number")
	}
	var what string
	var oldOff int
	var back []Step
	err := h.Vault.With(func(db *sql.DB) error {
		err := db.QueryRowContext(ctx, `SELECT what, off FROM aims WHERE id = ? AND done = 0`, id).Scan(&what, &oldOff)
		if errors.Is(err, sql.ErrNoRows) {
			return bad("there's no goal with that number")
		}
		if err != nil {
			return err
		}
		back = append([]Step{locked(`UPDATE aims SET off = ? WHERE id = ?`, oldOff, id)}, markAgain()...)
		return nil
	})
	if err != nil {
		return "", 0, err
	}
	off := 0
	if resting {
		off = 1
	}
	do := append([]Step{locked(`UPDATE aims SET off = ? WHERE id = ?`, off, id)}, markAgain()...)
	say := fmt.Sprintf("Woke the goal %q", what)
	if resting {
		say = fmt.Sprintf("Rested the goal %q", what)
	}
	c, err := h.change(ctx, who, "rest_goal", say, do, back)
	if err != nil {
		return "", 0, err
	}
	h.Wake()
	return say, c, nil
}

// markAgain has everything in the feed looked at again, now that the goals are others.
func markAgain() []Step {
	return []Step{
		locked(`UPDATE picks SET at = 0`),
		locked(`DELETE FROM hunts WHERE done = 0`),
		locked(`INSERT INTO prefs (k, v) VALUES ('brain-again', '1') ON CONFLICT (k) DO UPDATE SET v = '1'`),
	}
}
