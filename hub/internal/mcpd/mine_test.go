package mcpd_test

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/safehttp"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

type mineRoundTrip func(*http.Request) (*http.Response, error)

func (f mineRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func mineSong(t *testing.T, s *site, id string, sec int) {
	t.Helper()
	now := time.Now().Unix()
	s.exec(`INSERT INTO items (id, topic, kind, title, url, date, added, len) VALUES (?, 'boats', 'song', ?, ?, ?, ?, ?)`, id, "Song "+id, "https://example.org/"+id, now, now, sec)
}

func minePlaylistID(t *testing.T, s *site) string {
	t.Helper()
	res, text, failed := s.call("playlists", map[string]any{})
	if failed {
		t.Fatalf("playlists: %s", text)
	}
	out := decodeOut[struct {
		Playlists []struct {
			ID string `json:"id"`
		} `json:"playlists"`
	}](t, res)
	if len(out.Playlists) != 1 {
		t.Fatalf("playlists: got %d lists", len(out.Playlists))
	}
	return out.Playlists[0].ID
}

func TestMineToolsListed(t *testing.T) {
	s := open(t)
	read := map[string]bool{
		"bookmarks": true, "read_bookmark": true,
		"playlists": true, "read_playlist": true,
		"goals": true, "search_elsewhere": true,
	}
	seen := map[string]bool{}
	for _, x := range s.tools() {
		seen[x.Name] = true
		if want, ok := read[x.Name]; ok {
			got := x.Annotations != nil && x.Annotations.ReadOnlyHint
			if got != want {
				t.Errorf("%s read-only is %v, want %v", x.Name, got, want)
			}
		}
		text := strings.ToLower(x.Name + " " + x.Description)
		for _, bad := range []string{"delete", "unlock", "password"} {
			if strings.Contains(text, bad) {
				t.Errorf("%q offers %q: %s", x.Name, bad, x.Description)
			}
		}
	}
	for name := range read {
		if !seen[name] {
			t.Fatalf("%s is missing", name)
		}
	}
	for _, name := range []string{"save_bookmark", "make_playlist", "change_playlist", "set_goal", "rest_goal"} {
		if !seen[name] {
			t.Fatalf("%s is missing", name)
		}
	}
}

func TestMinePersonalToolsNeedLockAndSwitches(t *testing.T) {
	personalReads := []struct {
		name string
		args any
	}{
		{"bookmarks", map[string]any{}},
		{"read_bookmark", map[string]any{"id": "nope"}},
		{"playlists", map[string]any{}},
		{"read_playlist", map[string]any{"id": "nope"}},
		{"goals", map[string]any{}},
	}
	personalChanges := []struct {
		name string
		args any
	}{
		{"save_bookmark", map[string]any{"url": "https://example.org/x", "title": "X"}},
		{"make_playlist", map[string]any{"name": "X", "songs": []string{}}},
		{"change_playlist", map[string]any{"id": "nope", "name": "Y"}},
		{"set_goal", map[string]any{"what": "Do a thing"}},
		{"rest_goal", map[string]any{"id": 1, "resting": true}},
	}

	s := open(t)
	s.lock()
	for _, c := range personalReads {
		t.Run("locked read "+c.name, func(t *testing.T) {
			_, text, failed := s.call(c.name, c.args)
			if !failed || !strings.Contains(text, "vault is locked") {
				t.Fatalf("%s with locked vault: failed=%v %s", c.name, failed, text)
			}
		})
	}
	for _, c := range personalChanges {
		t.Run("locked change "+c.name, func(t *testing.T) {
			_, text, failed := s.call(c.name, c.args)
			if !failed || !strings.Contains(text, "vault is locked") {
				t.Fatalf("%s with locked vault: failed=%v %s", c.name, failed, text)
			}
		})
	}

	s2 := open(t)
	for _, pref := range []string{"mcp-own", "mcp"} {
		t.Run(pref+" off", func(t *testing.T) {
			s2.setPref(pref, "off")
			for _, c := range personalReads {
				_, text, failed := s2.call(c.name, c.args)
				if !failed || !strings.Contains(text, "turned off reading") {
					t.Errorf("%s with %s off: failed=%v %s", c.name, pref, failed, text)
				}
			}
			for _, c := range personalChanges {
				_, text, failed := s2.call(c.name, c.args)
				if !failed || !strings.Contains(text, "turned off reading") {
					t.Errorf("%s with %s off: failed=%v %s", c.name, pref, failed, text)
				}
			}
			s2.setPref(pref, "on")
		})
	}

	t.Run("mcp-change off", func(t *testing.T) {
		s2.setPref("mcp-change", "off")
		for _, c := range personalChanges {
			_, text, failed := s2.call(c.name, c.args)
			if !failed || !strings.Contains(text, "turned off changes") {
				t.Errorf("%s with changes off: failed=%v %s", c.name, failed, text)
			}
		}
		for _, c := range personalReads {
			if c.name == "read_bookmark" || c.name == "read_playlist" {
				continue
			}
			if _, text, failed := s2.call(c.name, c.args); failed {
				t.Errorf("%s with changes off should still read: %s", c.name, text)
			}
		}
	})
}

func TestMineBookmarks(t *testing.T) {
	s := open(t)
	if _, text, failed := s.call("save_bookmark", map[string]any{"url": "javascript:alert(1)", "title": "Bad"}); !failed {
		t.Fatalf("saved a bad address: %s", text)
	}
	if _, text, failed := s.call("read_bookmark", map[string]any{"id": "nope"}); !failed {
		t.Fatalf("read an unknown bookmark: %s", text)
	}

	s.applyChange(t, "save_bookmark", map[string]any{
		"url": "https://example.org/one?utm_source=x", "title": "First", "folder": "Reading", "note": "old note",
	}, "Saved")
	s.applyChange(t, "save_bookmark", map[string]any{
		"url": "https://example.org/two", "title": "Second", "folder": "Work",
	}, "Saved")

	res, text, failed := s.call("bookmarks", map[string]any{})
	if failed {
		t.Fatal(text)
	}
	got := decodeOut[struct {
		Items   []struct{ ID, Title, Folder, Note string } `json:"items"`
		Folders map[string]int                             `json:"folders"`
		Total   int                                        `json:"total"`
	}](t, res)
	if got.Total != 2 || len(got.Items) != 2 {
		t.Fatalf("bookmarks: %+v", got)
	}
	if got.Items[0].Title != "Second" || got.Items[1].Title != "First" {
		t.Fatalf("not newest first: %+v", got.Items)
	}
	if got.Folders["Reading"] != 1 || got.Folders["Work"] != 1 {
		t.Fatalf("folders: %+v", got.Folders)
	}

	res, text, failed = s.call("bookmarks", map[string]any{"q": "Second"})
	if failed {
		t.Fatal(text)
	}
	found := decodeOut[struct {
		Items []struct{ Title string } `json:"items"`
		Total int                      `json:"total"`
	}](t, res)
	if found.Total != 1 || len(found.Items) != 1 || found.Items[0].Title != "Second" {
		t.Fatalf("search: %+v", found)
	}
	res, text, failed = s.call("bookmarks", map[string]any{"folder": "Reading"})
	if failed {
		t.Fatal(text)
	}
	one := decodeOut[struct {
		Items []struct{ Title string } `json:"items"`
		Total int                      `json:"total"`
	}](t, res)
	if one.Total != 1 || one.Items[0].Title != "First" {
		t.Fatalf("folder filter: %+v", one)
	}

	res, text, failed = s.call("read_bookmark", map[string]any{"id": got.Items[0].ID})
	if failed {
		t.Fatal(text)
	}
	read := decodeOut[struct {
		Title string `json:"title"`
		Text  string `json:"text"`
	}](t, res)
	if read.Title != "Second" {
		t.Fatalf("read bookmark: %+v", read)
	}

	before := s.vaultState("bookmarks")
	c3 := s.applyChange(t, "save_bookmark", map[string]any{
		"url": "https://example.org/one?utm_source=x", "title": "First again", "folder": "Later", "note": "new note",
	}, "Saved")
	if after := s.vaultState("bookmarks"); after == before {
		t.Fatal("saving an existing bookmark changed nothing")
	}
	s.undoChange(t, c3)
	if after := s.vaultState("bookmarks"); after != before {
		t.Fatalf("undo of save_bookmark changed the rows:\n%s\nwant:\n%s", after, before)
	}
	s.undoAgain(t, c3)

	beforeNew := s.vaultState("bookmarks")
	c4 := s.applyChange(t, "save_bookmark", map[string]any{"url": "https://example.org/three", "title": "Third"}, "Saved")
	s.undoChange(t, c4)
	if after := s.vaultState("bookmarks"); after != beforeNew {
		t.Fatalf("undo of a new bookmark changed the rows:\n%s\nwant:\n%s", after, beforeNew)
	}

	t.Run("long text is cut", func(t *testing.T) {
		s := open(t)
		long := strings.Repeat("a", 70000)
		if err := s.hub.Vault.With(func(db *sql.DB) error {
			_, err := db.Exec(`INSERT INTO bookmarks (id, url, title, site, at, text, state, tries) VALUES ('long1', 'https://example.org/long1', 'Long', 'example.org', 1, ?, 'read', 0)`, long)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		res, text, failed := s.call("read_bookmark", map[string]any{"id": "long1"})
		if failed {
			t.Fatal(text)
		}
		out := decodeOut[struct {
			Text string `json:"text"`
		}](t, res)
		if len([]rune(out.Text)) > 60000 {
			t.Fatalf("text was not cut: %d letters", len([]rune(out.Text)))
		}
	})

	t.Run("limits and paging", func(t *testing.T) {
		s := open(t)
		if err := s.hub.Vault.With(func(db *sql.DB) error {
			tx, err := db.Begin()
			if err != nil {
				return err
			}
			defer tx.Rollback()
			for k := range 60 {
				id := fmt.Sprintf("b%02d", k)
				if _, err := tx.Exec(`INSERT INTO bookmarks (id, url, title, site, at, state, tries) VALUES (?, ?, ?, 'example.org', ?, 'read', 0)`,
					id, "https://example.org/"+id, "Book", 100+k); err != nil {
					return err
				}
			}
			return tx.Commit()
		}); err != nil {
			t.Fatal(err)
		}
		res, text, failed := s.call("bookmarks", map[string]any{"n": 100})
		if failed {
			t.Fatal(text)
		}
		out := decodeOut[struct {
			Items []struct{ ID string } `json:"items"`
			Total int                   `json:"total"`
		}](t, res)
		if len(out.Items) != 50 || out.Total != 60 {
			t.Fatalf("n limit: got %d of %d, want 50 of 60", len(out.Items), out.Total)
		}
		res, text, failed = s.call("bookmarks", map[string]any{})
		if failed {
			t.Fatal(text)
		}
		def := decodeOut[struct {
			Items []struct{ ID string } `json:"items"`
		}](t, res)
		if len(def.Items) != 20 {
			t.Fatalf("default n: got %d, want 20", len(def.Items))
		}
	})
}

func TestMinePlaylists(t *testing.T) {
	s := open(t)
	for _, x := range []struct {
		id  string
		sec int
	}{{"song1", 60}, {"song2", 120}, {"song3", 30}, {"song4", 90}} {
		mineSong(t, s, x.id, x.sec)
	}

	if _, text, failed := s.call("read_playlist", map[string]any{"id": "nope"}); !failed {
		t.Fatalf("read an unknown playlist: %s", text)
	}
	if _, text, failed := s.call("change_playlist", map[string]any{"id": "nope", "name": "Other"}); !failed {
		t.Fatalf("changed an unknown playlist: %s", text)
	}
	if _, text, failed := s.call("make_playlist", map[string]any{"name": "Bad", "songs": []string{"not-a-song"}}); !failed {
		t.Fatalf("made a playlist with a non-song: %s", text)
	}
	if _, text, failed := s.call("make_playlist", map[string]any{"name": strings.Repeat("n", 81), "songs": []string{}}); !failed {
		t.Fatalf("made a playlist with a long name: %s", text)
	}

	c1 := s.applyChange(t, "make_playlist", map[string]any{
		"name": "Evening", "about": "for later", "songs": []string{"song1", "song2"},
	}, "Made the playlist")
	res, text, failed := s.call("playlists", map[string]any{})
	if failed {
		t.Fatal(text)
	}
	lists := decodeOut[struct {
		Playlists []struct {
			ID, Name string
			N        int `json:"n"`
			Len      int `json:"len"`
		} `json:"playlists"`
	}](t, res)
	if len(lists.Playlists) != 1 || lists.Playlists[0].Name != "Evening" || lists.Playlists[0].N != 2 || lists.Playlists[0].Len != 180 {
		t.Fatalf("playlists: %+v", lists.Playlists)
	}
	id := lists.Playlists[0].ID

	res, text, failed = s.call("read_playlist", map[string]any{"id": id})
	if failed {
		t.Fatal(text)
	}
	read := decodeOut[struct {
		Name  string `json:"name"`
		Songs []struct {
			ID string `json:"id"`
		} `json:"songs"`
	}](t, res)
	if read.Name != "Evening" || len(read.Songs) != 2 || read.Songs[0].ID != "song1" || read.Songs[1].ID != "song2" {
		t.Fatalf("read playlist: %+v", read)
	}

	s.undoChange(t, c1)
	if got := mineCountPlaylists(t, s); got != 0 {
		t.Fatalf("undo make_playlist left %d playlists", got)
	}
	s.undoAgain(t, c1)

	res, text, failed = s.call("make_playlist", map[string]any{"name": "Evening", "about": "for later", "songs": []string{"song1", "song2"}})
	if failed {
		t.Fatal(text)
	}
	id = decodeOut[struct{ Playlist struct{ ID string } }](t, res).Playlist.ID

	checkUndo := func(t *testing.T, name string, args map[string]any, phrase string, check func()) {
		t.Helper()
		before := s.vaultState("playlists", "playlist_songs")
		c := s.applyChange(t, name, args, phrase)
		if after := s.vaultState("playlists", "playlist_songs"); after == before {
			t.Fatalf("%s changed nothing", name)
		}
		if check != nil {
			check()
		}
		s.undoChange(t, c)
		if after := s.vaultState("playlists", "playlist_songs"); after != before {
			t.Fatalf("undo of %s changed the rows:\n%s\nwant:\n%s", name, after, before)
		}
		s.undoAgain(t, c)
	}
	checkSongs := func(want ...string) {
		t.Helper()
		res, text, failed := s.call("read_playlist", map[string]any{"id": id})
		if failed {
			t.Fatal(text)
		}
		out := decodeOut[struct {
			Songs []struct{ ID string } `json:"songs"`
		}](t, res)
		got := make([]string, len(out.Songs))
		for k, x := range out.Songs {
			got[k] = x.ID
		}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("songs %v, want %v", got, want)
		}
	}

	checkUndo(t, "change_playlist", map[string]any{"id": id, "add": []string{"song3"}}, "Changed the playlist", func() {
		checkSongs("song1", "song2", "song3")
	})
	checkSongs("song1", "song2")

	checkUndo(t, "change_playlist", map[string]any{"id": id, "take": []string{"song2"}}, "Changed the playlist", func() {
		checkSongs("song1")
	})
	checkSongs("song1", "song2")

	checkUndo(t, "change_playlist", map[string]any{"id": id, "order": []string{"song2", "song1"}}, "Changed the playlist", func() {
		checkSongs("song2", "song1")
	})
	checkSongs("song1", "song2")

	checkUndo(t, "change_playlist", map[string]any{"id": id, "name": "Night"}, "Changed the playlist", func() {
		if got := minePlaylistName(t, s, id); got != "Night" {
			t.Fatalf("name is %q, want Night", got)
		}
	})
	if got := minePlaylistName(t, s, id); got != "Evening" {
		t.Fatalf("name is %q, want Evening", got)
	}
	checkUndo(t, "change_playlist", map[string]any{
		"id": id, "name": "Later", "add": []string{"song3", "song4"}, "take": []string{"song1"}, "order": []string{"song4", "song2", "song3"},
	}, "Changed the playlist", func() {
		if got := minePlaylistName(t, s, id); got != "Later" {
			t.Fatalf("name is %q, want Later", got)
		}
		checkSongs("song4", "song2", "song3")
	})
	checkSongs("song1", "song2")

	if _, text, failed := s.call("change_playlist", map[string]any{"id": id, "order": []string{"song1"}}); !failed {
		t.Fatalf("accepted an incomplete order: %s", text)
	}
	if _, text, failed := s.call("change_playlist", map[string]any{"id": id, "add": []string{"missing-song"}}); !failed {
		t.Fatalf("added a non-song: %s", text)
	}

	t.Run("limit of songs", func(t *testing.T) {
		s := open(t)
		now := time.Now().Unix()
		tx, err := s.hub.DB.DB.Begin()
		if err != nil {
			t.Fatal(err)
		}
		for k := range 501 {
			id := fmt.Sprintf("s%03d", k)
			if _, err := tx.Exec(`INSERT INTO items (id, topic, kind, title, url, date, added, len) VALUES (?, 'boats', 'song', ?, ?, ?, ?, 60)`, id, id, "https://example.org/"+id, now, now); err != nil {
				tx.Rollback()
				t.Fatal(err)
			}
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		if _, text, failed := s.call("make_playlist", map[string]any{"name": "Too many", "songs": []string{}}); failed {
			t.Fatalf("empty playlist failed: %s", text)
		}
		id := minePlaylistID(t, s)
		ids := make([]string, 0, 500)
		for k := range 500 {
			ids = append(ids, fmt.Sprintf("s%03d", k))
		}
		_, text, failed := s.call("change_playlist", map[string]any{"id": id, "add": ids})
		if failed {
			t.Fatalf("adding 500 songs failed: %s", text)
		}
		if _, text, failed := s.call("change_playlist", map[string]any{"id": id, "add": []string{"s500"}}); !failed {
			t.Fatalf("added a 501st song: %s", text)
		}
	})
}

func mineCountPlaylists(t *testing.T, s *site) int {
	t.Helper()
	res, text, failed := s.call("playlists", map[string]any{})
	if failed {
		t.Fatal(text)
	}
	out := decodeOut[struct {
		Playlists []struct{} `json:"playlists"`
	}](t, res)
	return len(out.Playlists)
}

func minePlaylistName(t *testing.T, s *site, id string) string {
	t.Helper()
	res, text, failed := s.call("read_playlist", map[string]any{"id": id})
	if failed {
		t.Fatal(text)
	}
	out := decodeOut[struct {
		Name string `json:"name"`
	}](t, res)
	return out.Name
}

func TestMineGoals(t *testing.T) {
	s := open(t)
	s.vexec(`INSERT INTO aims (what, at) VALUES ('Old goal', 100)`)
	s.vexec(`INSERT INTO picks (item, fit, why, aim, help, at) VALUES ('x', 7, '', 1, '', 123)`)
	s.vexec(`INSERT INTO hunts (id, at, place, q, topic, why, aim, seen, found, done) VALUES (7, 50, 'hackernews', 'boats', 'boats', '', 0, 2, 1, 0)`)
	s.setPref("brain-again", "0")
	s.setPref("aims", "on")

	res, text, failed := s.call("goals", map[string]any{})
	if failed {
		t.Fatal(text)
	}
	g := decodeOut[struct {
		Goals []struct {
			ID   int64  `json:"id"`
			What string `json:"what"`
			Off  bool   `json:"off"`
			N    int    `json:"n"`
		} `json:"goals"`
		On bool `json:"goal_mode"`
	}](t, res)
	if len(g.Goals) != 1 || g.Goals[0].What != "Old goal" || g.Goals[0].N != 1 || !g.On {
		t.Fatalf("goals: %+v", g)
	}

	if _, text, failed := s.call("set_goal", map[string]any{"what": "no"}); !failed {
		t.Fatalf("accepted a too short goal: %s", text)
	}
	if _, text, failed := s.call("rest_goal", map[string]any{"id": 999, "resting": true}); !failed {
		t.Fatalf("rested an unknown goal: %s", text)
	}

	tables := []string{"aims"}
	before := s.vaultState(tables...)
	res, text, failed = s.call("set_goal", map[string]any{"what": "Learn Go"})
	if failed {
		t.Fatal(text)
	}
	added := decodeOut[struct {
		Say    string `json:"say"`
		Change int64  `json:"change"`
		Goal   struct {
			ID   int64  `json:"id"`
			What string `json:"what"`
		} `json:"goal"`
	}](t, res)
	if added.Change == 0 || added.Goal.ID == 0 || added.Goal.What != "Learn Go" {
		t.Fatalf("set_goal: %+v", added)
	}
	if got := s.vaultState(tables...); got == before {
		t.Fatal("set_goal changed nothing")
	}
	s.undoChange(t, added.Change)
	if after := s.vaultState(tables...); after != before {
		t.Fatalf("undo set_goal changed rows:\n%s\nwant:\n%s", after, before)
	}
	s.undoAgain(t, added.Change)

	t.Run("rest and wake undo", func(t *testing.T) {
		s2 := open(t)
		s2.vexec(`INSERT INTO aims (what, at) VALUES ('Get fit', 1)`)
		s2.vexec(`INSERT INTO picks (item, fit, why, aim, help, at) VALUES ('y', 8, '', 1, '', 99)`)
		s2.setPref("brain-again", "0")
		base := s2.vaultState("aims")
		c := s2.applyChange(t, "rest_goal", map[string]any{"id": 1, "resting": true}, "Rested")
		res, text, failed := s2.call("goals", map[string]any{})
		if failed {
			t.Fatal(text)
		}
		off := decodeOut[struct {
			Goals []struct {
				ID  int64 `json:"id"`
				Off bool  `json:"off"`
			} `json:"goals"`
		}](t, res)
		if len(off.Goals) != 1 || !off.Goals[0].Off {
			t.Fatalf("goal not resting: %+v", off.Goals)
		}
		s2.undoChange(t, c)
		if after := s2.vaultState("aims"); after != base {
			t.Fatalf("undo rest_goal changed rows:\n%s\nwant:\n%s", after, base)
		}
		s2.undoAgain(t, c)

		s2.vexec(`UPDATE aims SET off = 1 WHERE id = 1`)
		beforeWake := s2.vaultState("aims")
		c = s2.applyChange(t, "rest_goal", map[string]any{"id": 1, "resting": false}, "Woke")
		s2.undoChange(t, c)
		if after := s2.vaultState("aims"); after != beforeWake {
			t.Fatalf("undo wake changed rows:\n%s\nwant:\n%s", after, beforeWake)
		}
	})

	t.Run("limit of goals", func(t *testing.T) {
		s := open(t)
		for k := range 8 {
			s.vexec(`INSERT INTO aims (what, at) VALUES (?, ?)`, fmt.Sprintf("Goal number %d", k), k)
		}
		if _, text, failed := s.call("set_goal", map[string]any{"what": "One too many"}); !failed {
			t.Fatalf("accepted a ninth goal: %s", text)
		}
	})
}

func TestMineSearchElsewhere(t *testing.T) {
	s := open(t)
	existingURL := "https://example.org/story"
	existingID := store.ID(store.Canonical(existingURL))
	now := time.Now().Unix()
	s.exec(`INSERT INTO items (id, topic, kind, title, by, url, date, added, fit) VALUES (?, 'boats', 'article', 'Boat story', 'Alice', ?, ?, ?, 1)`, existingID, existingURL, now, now)

	old := safehttp.Client
	safehttp.Client = &http.Client{Transport: mineRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "hn.algolia.com" {
			return nil, errors.New("unexpected place: " + r.URL.String())
		}
		body := `{"hits":[
			{"objectID":"1","title":"Boat story","url":"https://example.org/story","points":42,"num_comments":3,"created_at_i":1700000000},
			{"objectID":"2","title":"New boat","url":"https://example.org/new","points":55,"num_comments":1,"created_at_i":1700000100}
		]}`
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})}
	t.Cleanup(func() { safehttp.Client = old })

	if _, text, failed := s.call("search_elsewhere", map[string]any{"q": "boats", "place": "nope"}); !failed {
		t.Fatalf("searched a place that isn't there: %s", text)
	}
	if _, text, failed := s.call("search_elsewhere", map[string]any{"q": "", "place": "hackernews"}); !failed {
		t.Fatalf("searched with no words: %s", text)
	}

	res, text, failed := s.call("search_elsewhere", map[string]any{"q": "boats", "place": "hackernews"})
	if failed {
		t.Fatal(text)
	}
	out := decodeOut[struct {
		Items []struct {
			ID     string `json:"id"`
			Kind   string `json:"kind"`
			Title  string `json:"title"`
			By     string `json:"by"`
			URL    string `json:"url"`
			Date   string `json:"date"`
			InFeed bool   `json:"in_feed"`
		} `json:"items"`
	}](t, res)
	if len(out.Items) != 2 {
		t.Fatalf("results: %+v", out.Items)
	}
	first := out.Items[0]
	if first.ID != existingID || !first.InFeed || first.Title != "Boat story" || first.Kind != "article" || first.URL != existingURL || first.Date == "" || first.By == "" {
		t.Fatalf("existing result: %+v", first)
	}
	if out.Items[1].InFeed || out.Items[1].Title != "New boat" {
		t.Fatalf("new result: %+v", out.Items[1])
	}
}

func TestMineOutputIsJSON(t *testing.T) {
	s := open(t)
	mineSong(t, s, "s1", 60)
	s.applyChange(t, "save_bookmark", map[string]any{"url": "https://example.org/json", "title": "A \"quote\" & <tag>"}, "Saved")
	res, text, failed := s.call("bookmarks", map[string]any{})
	if failed {
		t.Fatal(text)
	}
	var anyOut map[string]any
	if err := json.Unmarshal(res.StructuredContent, &anyOut); err != nil {
		t.Fatal(err)
	}
}
