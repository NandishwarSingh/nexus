package hub

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/store"
	"github.com/NandishwarSingh/nexus/hub/internal/vault"
)

func plSong(t *testing.T, s *copySite, id string, sec int, pic bool) {
	t.Helper()
	s.put(store.Item{ID: id, Kind: "song", Title: "Song " + id, By: "Singer", Len: sec})
	state := ""
	if pic {
		state = "ok"
	}
	if _, err := s.h.DB.Exec(`UPDATE items SET img_state = ? WHERE id = ?`, state, id); err != nil {
		t.Fatal(err)
	}
}

func plManySongs(t *testing.T, s *copySite, prefix string, n int) []string {
	t.Helper()
	now := time.Now().Unix()
	ids := make([]string, n)
	tx, err := s.h.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for k := range n {
		id := fmt.Sprintf("%s%03d", prefix, k)
		ids[k] = id
		if _, err := tx.Exec(`INSERT INTO items (id, topic, kind, title, url, date, added, len) VALUES (?, 'boats', 'song', ?, ?, ?, ?, 60)`, id, "Song "+id, "https://example.org/"+id, now, now); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return ids
}

func plOwnPart(t *testing.T, s *copySite, partID, kind string, sec float64, pic bool) string {
	t.Helper()
	sha, work := "sha-"+partID, "w-"+partID
	if _, err := s.h.DB.Exec(`INSERT INTO files (sha, size, added) VALUES (?, 1, 1)`, sha); err != nil {
		t.Fatal(err)
	}
	if _, err := s.h.DB.Exec(`INSERT INTO works (id, kind, title, by, added) VALUES (?, ?, ?, 'Maker', 1)`, work, kind, "Work "+partID); err != nil {
		t.Fatal(err)
	}
	img := ""
	if pic {
		img = partID + ".jpg"
	}
	if _, err := s.h.DB.Exec(`INSERT INTO parts (id, work, title, file, name, len, img, state) VALUES (?, ?, ?, ?, ?, ?, ?, 'ready')`, partID, work, "Part "+partID, sha, partID+".mp3", sec, img); err != nil {
		t.Fatal(err)
	}
	return "lib-" + partID
}

func plChanged(t *testing.T, s *copySite, id string) int64 {
	t.Helper()
	var n int64
	if err := s.h.Vault.With(func(db *sql.DB) error {
		return db.QueryRow(`SELECT changed FROM playlists WHERE id = ?`, id).Scan(&n)
	}); err != nil {
		t.Fatal(err)
	}
	return n
}

func plSetChanged(t *testing.T, s *copySite, id string, n int64) {
	t.Helper()
	if err := s.h.Vault.With(func(db *sql.DB) error {
		_, err := db.Exec(`UPDATE playlists SET changed = ? WHERE id = ?`, n, id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func plAlive(t *testing.T, s *copySite, id string) (lists, songs int) {
	t.Helper()
	if err := s.h.Vault.With(func(db *sql.DB) error {
		if err := db.QueryRow(`SELECT count(*) FROM playlists WHERE id = ?`, id).Scan(&lists); err != nil {
			return err
		}
		return db.QueryRow(`SELECT count(*) FROM playlist_songs WHERE list = ?`, id).Scan(&songs)
	}); err != nil {
		t.Fatal(err)
	}
	return
}

func plReq(h http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	var r io.Reader
	if body != nil {
		j, err := json.Marshal(body)
		if err != nil {
			panic(err)
		}
		r = bytes.NewReader(j)
	}
	q := httptest.NewRequest(method, "http://"+testHost+path, r)
	q.Header.Set("Tailscale-User-Login", testOwner)
	q.Header.Set("X-Forwarded-For", "100.64.0.2")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, q)
	return w
}

func plVisitorReq(h http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	var r io.Reader
	if body != nil {
		j, _ := json.Marshal(body)
		r = bytes.NewReader(j)
	}
	q := httptest.NewRequest(method, "http://"+testHost+":8443"+path, r)
	q.Header.Set("X-Forwarded-For", "203.0.113.7")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, q)
	return w
}

func plIDs(p Playlist) []string {
	out := make([]string, len(p.Songs))
	for k, v := range p.Songs {
		out[k] = v.ID
	}
	return out
}

func TestPlaylistNamesOrderAndPictures(t *testing.T) {
	s := newCopySite(t)
	s.useLib()
	ctx := context.Background()
	for k, x := range []struct {
		id  string
		sec int
		pic bool
	}{{"chand1", 120, true}, {"chand2", 200, true}, {"chand3", 50, false}, {"chand4", 90, true}, {"chand5", 60, true}, {"chand6", 30, true}} {
		plSong(t, s, x.id, x.sec, x.pic)
		_ = k
	}
	p, err := s.h.MakePlaylist(ctx, "  चाँदनी रात  ", "for the evening", []string{"chand1", "chand2", "chand3", "chand4", "chand5", "chand6"})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.ID) != 12 {
		t.Fatalf("a playlist id is %d letters, want 12", len(p.ID))
	}
	if _, err := hex.DecodeString(p.ID); err != nil {
		t.Fatalf("the id isn't hex: %q", p.ID)
	}
	if p.Name != "चाँदनी रात" || p.About != "for the evening" {
		t.Fatalf("name %q about %q", p.Name, p.About)
	}
	if p.N != 6 || p.Len != 550 {
		t.Fatalf("n %d len %d, want 6 and 550", p.N, p.Len)
	}
	wantPics := []string{"/img/chand1.jpg", "/img/chand2.jpg", "/img/chand4.jpg", "/img/chand5.jpg"}
	if strings.Join(p.Pics, ",") != strings.Join(wantPics, ",") {
		t.Fatalf("pics %v, want %v", p.Pics, wantPics)
	}
	if got := strings.Join(plIDs(p), ","); got != "chand1,chand2,chand3,chand4,chand5,chand6" {
		t.Fatalf("songs %s", got)
	}
	if at, err := time.Parse(time.RFC3339, p.Changed); err != nil || !strings.HasSuffix(p.Changed, "Z") || time.Since(at) > time.Minute {
		t.Fatalf("changed %q (%v)", p.Changed, err)
	}

	empty, err := s.h.MakePlaylist(ctx, "Empty", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if empty.N != 0 || empty.Len != 0 || empty.Pics == nil || len(empty.Pics) != 0 || len(empty.Songs) != 0 {
		t.Fatalf("empty playlist: %+v", empty)
	}
	if b, _ := json.Marshal(empty); !strings.Contains(string(b), `"pics":[]`) {
		t.Fatalf("an empty playlist has no empty pics list: %s", b)
	}
	if empty.ID == p.ID {
		t.Fatal("two playlists got the same id")
	}

	for _, c := range []struct {
		name, about string
		ok          bool
	}{
		{"", "", false},
		{"   ", "", false},
		{strings.Repeat("क", 81), "", false},
		{strings.Repeat("क", 80), "", true},
		{"Fine", strings.Repeat("x", 301), false},
		{"Fine again", strings.Repeat("x", 300), true},
	} {
		_, err := s.h.MakePlaylist(ctx, c.name, c.about, nil)
		if (err == nil) != c.ok {
			t.Errorf("name %d letters, about %d letters: err %v, want ok %v", len([]rune(c.name)), len([]rune(c.about)), err, c.ok)
		}
	}

	if _, err := s.h.MakePlaylist(ctx, "Road Trip", "", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.h.MakePlaylist(ctx, "road trip", "", nil); err == nil || !strings.Contains(err.Error(), "already") || !strings.Contains(err.Error(), "same name") {
		t.Fatalf("a name used in another case was taken: %v", err)
	}
	if _, err := s.h.Playlists(ctx, ""); err != nil {
		t.Fatal(err)
	}

	ls, err := s.h.Playlists(ctx, "chand3")
	if err != nil {
		t.Fatal(err)
	}
	if len(ls) < 3 {
		t.Fatalf("only %d playlists", len(ls))
	}
	for _, l := range ls {
		if len(l.Songs) != 0 {
			t.Errorf("%s came with songs", l.Name)
		}
		if l.ID == p.ID && !l.Has {
			t.Error("Has is false for a song in the list")
		}
		if l.ID == empty.ID && l.Has {
			t.Error("Has is true for a song not in the list")
		}
	}
	plSetChanged(t, s, p.ID, 10)
	plSetChanged(t, s, empty.ID, 20)
	ls, err = s.h.Playlists(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	atP, atEmpty := -1, -1
	for k, l := range ls {
		if l.ID == p.ID {
			atP = k
		}
		if l.ID == empty.ID {
			atEmpty = k
		}
	}
	if atP < 0 || atEmpty < 0 || atEmpty > atP {
		t.Fatalf("last changed isn't first: empty at %d, p at %d", atEmpty, atP)
	}

	if _, err := s.h.ReadPlaylist(ctx, "missing"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unknown playlist: %v", err)
	}
	if _, err := s.h.ReadPlaylist(ctx, strings.Repeat("0", 12)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("wrong id: %v", err)
	}
}

func TestPlaylistLeavesOutSongsThatAreGone(t *testing.T) {
	s := newCopySite(t)
	s.useLib()
	ctx := context.Background()
	plSong(t, s, "gone1", 100, true)
	plSong(t, s, "gone2", 200, true)
	plSong(t, s, "gone3", 300, true)
	p, err := s.h.MakePlaylist(ctx, "Driving", "", []string{"gone1", "gone2", "gone3"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.h.DB.Exec(`DELETE FROM items WHERE id = 'gone2'`); err != nil {
		t.Fatal(err)
	}
	r, err := s.h.ReadPlaylist(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if r.N != 2 || r.Len != 400 || strings.Join(plIDs(r), ",") != "gone1,gone3" {
		t.Fatalf("after the song left: n %d len %d songs %v", r.N, r.Len, plIDs(r))
	}
	if strings.Join(r.Pics, ",") != "/img/gone1.jpg,/img/gone3.jpg" {
		t.Fatalf("pics %v", r.Pics)
	}
}

func TestPlaylistAddTakeAndOrder(t *testing.T) {
	s := newCopySite(t)
	s.useLib()
	ctx := context.Background()
	plSong(t, s, "song1", 60, false)
	plSong(t, s, "song2", 70, false)
	plSong(t, s, "song3", 80, false)
	plSong(t, s, "song4", 90, false)
	plSong(t, s, "song5", 100, false)
	plSong(t, s, "song6", 110, false)
	plSong(t, s, "song7", 120, false)
	if _, err := s.h.DB.Put(ctx, store.Item{ID: "paper1", Kind: "article", Title: "A paper", URL: "https://example.org/paper1", Topic: "boats", Date: time.Now().Unix()}); err != nil {
		t.Fatal(err)
	}
	p, err := s.h.MakePlaylist(ctx, "Mix", "", []string{"song1", "song2"})
	if err != nil {
		t.Fatal(err)
	}
	plSetChanged(t, s, p.ID, 100)
	n, err := s.h.AddToPlaylist(ctx, p.ID, []string{"song2", "song3", "song4", "song1", "song3"})
	if err != nil || n != 2 {
		t.Fatalf("added %d: %v", n, err)
	}
	if plChanged(t, s, p.ID) <= 100 {
		t.Fatal("adding didn't set changed")
	}
	r, _ := s.h.ReadPlaylist(ctx, p.ID)
	if got := strings.Join(plIDs(r), ","); got != "song1,song2,song3,song4" {
		t.Fatalf("order after adding: %s", got)
	}

	n, err = s.h.AddToPlaylist(ctx, p.ID, []string{"song5", "paper1"})
	if err == nil || n != 0 || !strings.Contains(err.Error(), "paper1") {
		t.Fatalf("an article was accepted: %d %v", n, err)
	}
	r, _ = s.h.ReadPlaylist(ctx, p.ID)
	if got := strings.Join(plIDs(r), ","); got != "song1,song2,song3,song4" {
		t.Fatalf("a failed add changed the list: %s", got)
	}
	n, err = s.h.AddToPlaylist(ctx, p.ID, []string{"song5", "song5"})
	if err != nil || n != 1 {
		t.Fatalf("added %d: %v", n, err)
	}

	plSetChanged(t, s, p.ID, 100)
	if err := s.h.TakeFromPlaylist(ctx, p.ID, "song2"); err != nil {
		t.Fatal(err)
	}
	if plChanged(t, s, p.ID) <= 100 {
		t.Fatal("taking one out didn't set changed")
	}
	r, _ = s.h.ReadPlaylist(ctx, p.ID)
	if got := strings.Join(plIDs(r), ","); got != "song1,song3,song4,song5" {
		t.Fatalf("order after taking one out: %s", got)
	}
	if _, err := s.h.AddToPlaylist(ctx, p.ID, []string{"song6"}); err != nil {
		t.Fatal(err)
	}
	r, _ = s.h.ReadPlaylist(ctx, p.ID)
	if got := strings.Join(plIDs(r), ","); got != "song1,song3,song4,song5,song6" {
		t.Fatalf("order after adding once more: %s", got)
	}

	good := []string{"song6", "song1", "song5", "song4", "song3"}
	plSetChanged(t, s, p.ID, 100)
	if err := s.h.OrderPlaylist(ctx, p.ID, good); err != nil {
		t.Fatal(err)
	}
	if plChanged(t, s, p.ID) <= 100 {
		t.Fatal("ordering didn't set changed")
	}
	for _, bad := range [][]string{
		{"song6", "song1", "song5", "song4"},
		{"song6", "song1", "song5", "song4", "song3", "song3"},
		{"song6", "song1", "song5", "song4", "song3", "song2"},
		{"song6", "song1", "song5", "song4", "song7"},
	} {
		if err := s.h.OrderPlaylist(ctx, p.ID, bad); err == nil {
			t.Errorf("took order %v", bad)
		}
		r, _ = s.h.ReadPlaylist(ctx, p.ID)
		if strings.Join(plIDs(r), ",") != strings.Join(good, ",") {
			t.Fatalf("a refused order changed the list to %v", plIDs(r))
		}
	}
	if err := s.h.OrderPlaylist(ctx, p.ID, []string{}); err == nil {
		t.Fatal("emptying a full list by order was allowed")
	}

	blank, err := s.h.MakePlaylist(ctx, "Blank", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.h.OrderPlaylist(ctx, blank.ID, nil); err != nil {
		t.Fatalf("ordering an empty list: %v", err)
	}
	if err := s.h.OrderPlaylist(ctx, blank.ID, []string{"song1"}); err == nil {
		t.Fatal("an empty list took a song in its order")
	}
	if _, err := s.h.AddToPlaylist(ctx, "missing", []string{"song1"}); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("adding to an unknown list: %v", err)
	}
	if err := s.h.TakeFromPlaylist(ctx, "missing", "song1"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("taking from an unknown list: %v", err)
	}
	if err := s.h.OrderPlaylist(ctx, "missing", nil); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("ordering an unknown list: %v", err)
	}
}

func TestPlaylistsKeepOnlySongsAndFitFiveHundred(t *testing.T) {
	s := newCopySite(t)
	s.useLib()
	ctx := context.Background()
	plSong(t, s, "pub1", 111, false)
	own := plOwnPart(t, s, "own1", "album", 222, true)
	ownFilm := plOwnPart(t, s, "film1", "film", 3600, false)
	if _, err := s.h.DB.Put(ctx, store.Item{ID: "story1", Kind: "article", Title: "A story", URL: "https://example.org/story1", Topic: "boats", Date: time.Now().Unix()}); err != nil {
		t.Fatal(err)
	}
	p, err := s.h.MakePlaylist(ctx, "Mine", "", []string{"pub1", own})
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.h.ReadPlaylist(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if r.N != 2 || r.Len != 333 || r.Songs[1].ID != own || r.Songs[1].Len != "3:42" {
		t.Fatalf("own song: %+v", r)
	}
	if len(r.Pics) != 1 || r.Pics[0] != "/art/own1.jpg" {
		t.Fatalf("own picture: %v", r.Pics)
	}
	for _, bad := range []string{"story1", "nowhere", ownFilm} {
		if _, err := s.h.MakePlaylist(ctx, "No "+bad, "", []string{bad}); err == nil || !strings.Contains(err.Error(), bad) {
			t.Errorf("%q: %v", bad, err)
		}
		if _, err := s.h.AddToPlaylist(ctx, p.ID, []string{bad}); err == nil || !strings.Contains(err.Error(), bad) {
			t.Errorf("adding %q: %v", bad, err)
		}
	}

	many := plManySongs(t, s, "many", 501)
	if _, err := s.h.MakePlaylist(ctx, "Too many", "", many); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("501 songs: %v", err)
	}
	full, err := s.h.MakePlaylist(ctx, "Five hundred", "", many[:500])
	if err != nil {
		t.Fatal(err)
	}
	if full.N != 500 {
		t.Fatalf("500 songs gave n %d", full.N)
	}
	if _, err := s.h.AddToPlaylist(ctx, full.ID, []string{many[500]}); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("the 501st song: %v", err)
	}
	if n, err := s.h.AddToPlaylist(ctx, full.ID, []string{many[0]}); err != nil || n != 0 {
		t.Fatalf("adding one already there to a full list: %d %v", n, err)
	}
}

func TestPlaylistRemovedComesBackWhole(t *testing.T) {
	s := newCopySite(t)
	s.useLib()
	ctx := context.Background()
	plSong(t, s, "back1", 40, false)
	plSong(t, s, "back2", 50, false)
	p, err := s.h.MakePlaylist(ctx, "Songs for Rain", "about this", []string{"back1", "back2"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.h.EditPlaylist(ctx, p.ID, "Songs for Rain", "changed about"); err != nil {
		t.Fatal(err)
	}
	plSetChanged(t, s, p.ID, 100)
	if err := s.h.RemovePlaylist(ctx, p.ID, false); err != nil {
		t.Fatal(err)
	}
	if plChanged(t, s, p.ID) <= 100 {
		t.Fatal("removing didn't set changed")
	}
	if _, err := s.h.ReadPlaylist(ctx, p.ID); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("reading a removed list: %v", err)
	}
	ls, _ := s.h.Playlists(ctx, "back1")
	for _, l := range ls {
		if l.ID == p.ID {
			t.Fatal("a removed list is still listed")
		}
	}
	if err := s.h.EditPlaylist(ctx, p.ID, "X", ""); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("editing a removed list: %v", err)
	}
	if _, err := s.h.AddToPlaylist(ctx, p.ID, []string{"back1"}); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("adding to a removed list: %v", err)
	}
	if err := s.h.TakeFromPlaylist(ctx, p.ID, "back1"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("taking from a removed list: %v", err)
	}
	if err := s.h.OrderPlaylist(ctx, p.ID, []string{"back1", "back2"}); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("ordering a removed list: %v", err)
	}
	plSetChanged(t, s, p.ID, 100)
	if err := s.h.RemovePlaylist(ctx, p.ID, true); err != nil {
		t.Fatal(err)
	}
	if plChanged(t, s, p.ID) <= 100 {
		t.Fatal("bringing back didn't set changed")
	}
	r, err := s.h.ReadPlaylist(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if r.Name != "Songs for Rain" || r.About != "changed about" || strings.Join(plIDs(r), ",") != "back1,back2" {
		t.Fatalf("the list came back changed: %+v", r)
	}
	if err := s.h.RemovePlaylist(ctx, "missing", false); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("removing an unknown list: %v", err)
	}
	if err := s.h.RemovePlaylist(ctx, "missing", true); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("bringing back an unknown list: %v", err)
	}

	if _, err := s.h.MakePlaylist(ctx, "Twin", "", nil); err != nil {
		t.Fatal(err)
	}
	old, err := s.h.MakePlaylist(ctx, "Twin", "", nil)
	if err == nil {
		t.Fatal("two active lists took the same name")
	}
	_ = old
	ls, _ = s.h.Playlists(ctx, "")
	var twin Playlist
	for _, l := range ls {
		if strings.EqualFold(l.Name, "Twin") {
			twin = l
		}
	}
	if err := s.h.RemovePlaylist(ctx, twin.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.h.MakePlaylist(ctx, "TWIN", "", nil); err != nil {
		t.Fatalf("the old name couldn't be used after removing the list: %v", err)
	}
	if err := s.h.RemovePlaylist(ctx, twin.ID, true); err == nil || !strings.Contains(err.Error(), "same name") {
		t.Fatalf("bringing back a clashing name: %v", err)
	}
}

func TestPlaylistConcurrentAdds(t *testing.T) {
	s := newCopySite(t)
	s.useLib()
	ctx := context.Background()
	ids := plManySongs(t, s, "rain", 12)
	p, err := s.h.MakePlaylist(ctx, "Together", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, len(ids))
	for _, id := range ids {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			_, err := s.h.AddToPlaylist(ctx, p.ID, []string{id})
			errs <- err
		}(id)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	r, err := s.h.ReadPlaylist(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if r.N != len(ids) {
		t.Fatalf("after adding together: n %d, want %d", r.N, len(ids))
	}
	seen := map[string]bool{}
	for _, v := range r.Songs {
		if seen[v.ID] {
			t.Fatalf("%s is in the list twice", v.ID)
		}
		seen[v.ID] = true
	}
	if len(seen) != len(ids) {
		t.Fatalf("only %d of %d songs arrived", len(seen), len(ids))
	}
}

func TestPlaylistSongsSurvivePruning(t *testing.T) {
	s := newCopySite(t)
	s.useLib()
	ctx := context.Background()
	old := time.Now().AddDate(-2, 0, 0).Unix()
	for _, id := range []string{"oldkeep", "olddrop", "oldgone"} {
		s.put(store.Item{ID: id, Kind: "song", Title: "Old " + id, URL: "https://example.org/" + id})
		if _, err := s.h.DB.Exec(`UPDATE items SET date = ?, added = ? WHERE id = ?`, old, old, id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.h.MakePlaylist(ctx, "Keep", "", []string{"oldkeep"}); err != nil {
		t.Fatal(err)
	}
	gone, err := s.h.MakePlaylist(ctx, "Gone", "", []string{"oldgone"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.h.RemovePlaylist(ctx, gone.ID, false); err != nil {
		t.Fatal(err)
	}
	keep, err := s.h.dear(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if !keep["oldkeep"] || keep["olddrop"] || keep["oldgone"] {
		t.Fatalf("dear kept %v", keep)
	}
	if err := s.h.prune(ctx); err != nil {
		t.Fatal(err)
	}
	for id, shouldBeThere := range map[string]bool{"oldkeep": true, "olddrop": false, "oldgone": false} {
		_, err := s.h.DB.Item(ctx, id)
		if exists := err == nil; exists != shouldBeThere {
			t.Errorf("%s exists = %v, want %v (%v)", id, exists, shouldBeThere, err)
		}
	}
}

func TestPlaylistEmptyDeletesAfterThirtyDays(t *testing.T) {
	s := newCopySite(t)
	s.useLib()
	ctx := context.Background()
	plSong(t, s, "bin1", 30, false)
	plSong(t, s, "bin2", 30, false)
	p, err := s.h.MakePlaylist(ctx, "Bin", "", []string{"bin1"})
	if err != nil {
		t.Fatal(err)
	}
	active, err := s.h.MakePlaylist(ctx, "Active", "", []string{"bin2"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.h.RemovePlaylist(ctx, p.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := s.h.Vault.SetPassword(ctx, "a long password"); err != nil {
		t.Fatal(err)
	}
	if err := s.h.Vault.Lock(); err != nil {
		t.Fatal(err)
	}
	if err := s.h.EmptyPlaylists(ctx, time.Now().Add(40*24*time.Hour)); err != nil {
		t.Fatalf("emptying while locked: %v", err)
	}
	if err := s.h.Vault.Unlock(ctx, "a long password"); err != nil {
		t.Fatal(err)
	}
	if lists, songs := plAlive(t, s, p.ID); lists != 1 || songs != 1 {
		t.Fatalf("while locked it removed: %d lists, %d songs", lists, songs)
	}
	if err := s.h.EmptyPlaylists(ctx, time.Now().Add(29*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if lists, _ := plAlive(t, s, p.ID); lists != 1 {
		t.Fatal("a list removed 29 days ago was deleted")
	}
	if err := s.h.EmptyPlaylists(ctx, time.Now().Add(31*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if lists, songs := plAlive(t, s, p.ID); lists != 0 || songs != 0 {
		t.Fatalf("the old removed list stayed: %d lists, %d songs", lists, songs)
	}
	if lists, _ := plAlive(t, s, active.ID); lists != 1 {
		t.Fatal("an active list was deleted")
	}
}

func TestPlaylistEveryRoute(t *testing.T) {
	s := newCopySite(t)
	s.useLib()
	ctx := context.Background()
	plSong(t, s, "route1", 100, true)
	plSong(t, s, "route2", 200, false)
	plSong(t, s, "route3", 300, false)
	plSong(t, s, "route4", 400, false)
	if _, err := s.h.DB.Put(ctx, store.Item{ID: "routepaper", Kind: "article", Title: "A paper", URL: "https://example.org/routepaper", Topic: "boats", Date: time.Now().Unix()}); err != nil {
		t.Fatal(err)
	}
	h := s.h.Handler(Door{Owner: testOwner, Host: testHost}, testApp(), nil)

	w := plReq(h, "POST", "/api/playlists", map[string]any{"Name": "बारिश", "About": "monsoon", "Items": []string{"route1", "route2"}})
	if w.Code != 200 {
		t.Fatalf("making: %d %s", w.Code, w.Body)
	}
	var p Playlist
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	if p.Name != "बारिश" || p.About != "monsoon" || p.N != 2 || strings.Join(plIDs(p), ",") != "route1,route2" {
		t.Fatalf("made: %+v", p)
	}

	w = plReq(h, "GET", "/api/playlists?item=route2", nil)
	if w.Code != 200 {
		t.Fatalf("listing: %d %s", w.Code, w.Body)
	}
	var box struct{ Playlists []Playlist }
	if err := json.Unmarshal(w.Body.Bytes(), &box); err != nil || len(box.Playlists) != 1 || !box.Playlists[0].Has || len(box.Playlists[0].Songs) != 0 {
		t.Fatalf("listed: %+v %v", box, err)
	}
	if b := w.Body.String(); !strings.Contains(b, `"playlists":[`) {
		t.Fatalf("the list wrapper: %s", b)
	}

	w = plReq(h, "GET", "/api/playlists/"+p.ID, nil)
	if w.Code != 200 {
		t.Fatalf("reading: %d %s", w.Code, w.Body)
	}
	var got Playlist
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || strings.Join(plIDs(got), ",") != "route1,route2" {
		t.Fatalf("read: %+v %v", got, err)
	}

	w = plReq(h, "PATCH", "/api/playlists/"+p.ID, map[string]any{"Name": "बारिश की रात", "About": "another"})
	if w.Code != 200 {
		t.Fatalf("editing: %d %s", w.Code, w.Body)
	}
	w = plReq(h, "GET", "/api/playlists/"+p.ID, nil)
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.Name != "बारिश की रात" || got.About != "another" {
		t.Fatalf("after edit: %+v %v", got, err)
	}

	w = plReq(h, "POST", "/api/playlists/"+p.ID+"/songs", map[string]any{"Items": []string{"route2", "route3"}})
	if w.Code != 200 {
		t.Fatalf("adding: %d %s", w.Code, w.Body)
	}
	var added struct{ Added int }
	if err := json.Unmarshal(w.Body.Bytes(), &added); err != nil || added.Added != 1 {
		t.Fatalf("added %+v %v: %s", added, err, w.Body)
	}

	w = plReq(h, "PUT", "/api/playlists/"+p.ID+"/songs", map[string]any{"Items": []string{"route3", "route1", "route2"}})
	if w.Code != 200 {
		t.Fatalf("ordering: %d %s", w.Code, w.Body)
	}
	w = plReq(h, "GET", "/api/playlists/"+p.ID, nil)
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || strings.Join(plIDs(got), ",") != "route3,route1,route2" {
		t.Fatalf("after order: %v %v", plIDs(got), err)
	}
	w = plReq(h, "PUT", "/api/playlists/"+p.ID+"/songs", map[string]any{"Items": []string{"route3", "route1"}})
	if w.Code != 400 {
		t.Fatalf("a missing song in order gave %d: %s", w.Code, w.Body)
	}

	w = plReq(h, "DELETE", "/api/playlists/"+p.ID+"/songs/route1", nil)
	if w.Code != 200 {
		t.Fatalf("taking: %d %s", w.Code, w.Body)
	}
	w = plReq(h, "GET", "/api/playlists/"+p.ID, nil)
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || strings.Join(plIDs(got), ",") != "route3,route2" {
		t.Fatalf("after take: %v %v", plIDs(got), err)
	}

	w = plReq(h, "DELETE", "/api/playlists/"+p.ID, nil)
	if w.Code != 200 {
		t.Fatalf("removing: %d %s", w.Code, w.Body)
	}
	if w := plReq(h, "GET", "/api/playlists/"+p.ID, nil); w.Code != 404 {
		t.Fatalf("reading a removed list: %d %s", w.Code, w.Body)
	}
	if w := plReq(h, "GET", "/api/playlists/"+strings.Repeat("a", 12), nil); w.Code != 404 {
		t.Fatalf("reading a wrong id: %d %s", w.Code, w.Body)
	}
	w = plReq(h, "POST", "/api/playlists/"+p.ID+"/back", nil)
	if w.Code != 200 {
		t.Fatalf("bringing back: %d %s", w.Code, w.Body)
	}
	w = plReq(h, "GET", "/api/playlists/"+p.ID, nil)
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || strings.Join(plIDs(got), ",") != "route3,route2" {
		t.Fatalf("back with songs: %v %v", plIDs(got), err)
	}

	w = plReq(h, "POST", "/api/playlists", map[string]any{"Name": "Bad", "Items": []string{"routepaper"}})
	if w.Code != 400 || !strings.Contains(w.Body.String(), "routepaper") {
		t.Fatalf("a non-song through the route gave %d: %s", w.Code, w.Body)
	}
	if w := plReq(h, "POST", "/api/playlists", map[string]any{"Name": "Storm"}); w.Code != 200 {
		t.Fatalf("making Storm: %d %s", w.Code, w.Body)
	}
	w = plReq(h, "POST", "/api/playlists", map[string]any{"Name": "storm"})
	if w.Code != 400 || !strings.Contains(w.Body.String(), "same name") {
		t.Fatalf("a clashing name through the route gave %d: %s", w.Code, w.Body)
	}
}

func TestPlaylistRoutesSayLocked(t *testing.T) {
	s := newCopySite(t)
	s.useLib()
	ctx := context.Background()
	plSong(t, s, "lock1", 60, false)
	p, err := s.h.MakePlaylist(ctx, "Locked", "", []string{"lock1"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.h.Vault.SetPassword(ctx, "a long password"); err != nil {
		t.Fatal(err)
	}
	if err := s.h.Vault.Lock(); err != nil {
		t.Fatal(err)
	}

	if _, err := s.h.MakePlaylist(ctx, "New", "", nil); !errors.Is(err, vault.ErrLocked) {
		t.Errorf("MakePlaylist: %v", err)
	}
	if _, err := s.h.Playlists(ctx, ""); !errors.Is(err, vault.ErrLocked) {
		t.Errorf("Playlists: %v", err)
	}
	if _, err := s.h.ReadPlaylist(ctx, p.ID); !errors.Is(err, vault.ErrLocked) {
		t.Errorf("ReadPlaylist: %v", err)
	}
	if err := s.h.EditPlaylist(ctx, p.ID, "X", ""); !errors.Is(err, vault.ErrLocked) {
		t.Errorf("EditPlaylist: %v", err)
	}
	if _, err := s.h.AddToPlaylist(ctx, p.ID, []string{"lock1"}); !errors.Is(err, vault.ErrLocked) {
		t.Errorf("AddToPlaylist: %v", err)
	}
	if err := s.h.TakeFromPlaylist(ctx, p.ID, "lock1"); !errors.Is(err, vault.ErrLocked) {
		t.Errorf("TakeFromPlaylist: %v", err)
	}
	if err := s.h.OrderPlaylist(ctx, p.ID, []string{"lock1"}); !errors.Is(err, vault.ErrLocked) {
		t.Errorf("OrderPlaylist: %v", err)
	}
	if err := s.h.RemovePlaylist(ctx, p.ID, false); !errors.Is(err, vault.ErrLocked) {
		t.Errorf("RemovePlaylist: %v", err)
	}
	if err := s.h.EmptyPlaylists(ctx, time.Now()); err != nil {
		t.Errorf("EmptyPlaylists while locked: %v", err)
	}

	h := s.h.Handler(Door{Owner: testOwner, Host: testHost}, testApp(), nil)
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{"GET", "/api/playlists", nil},
		{"POST", "/api/playlists", map[string]any{"Name": "New"}},
		{"GET", "/api/playlists/" + p.ID, nil},
		{"PATCH", "/api/playlists/" + p.ID, map[string]any{"Name": "New"}},
		{"DELETE", "/api/playlists/" + p.ID, nil},
		{"POST", "/api/playlists/" + p.ID + "/back", nil},
		{"POST", "/api/playlists/" + p.ID + "/songs", map[string]any{"Items": []string{"lock1"}}},
		{"PUT", "/api/playlists/" + p.ID + "/songs", map[string]any{"Items": []string{"lock1"}}},
		{"DELETE", "/api/playlists/" + p.ID + "/songs/lock1", nil},
	} {
		w := plReq(h, c.method, c.path, c.body)
		if w.Code != http.StatusLocked {
			t.Errorf("%s %s gave %d: %s", c.method, c.path, w.Code, w.Body)
		}
	}
}

func TestPlaylistVisitorsGetNothing(t *testing.T) {
	s := newCopySite(t)
	s.useLib()
	ctx := context.Background()
	plSong(t, s, "vis1", 60, false)
	p, err := s.h.MakePlaylist(ctx, "Private", "", []string{"vis1"})
	if err != nil {
		t.Fatal(err)
	}
	h := s.h.Visitors().GuestHandler(testHost, testApp(), func() bool { return true })
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{"GET", "/api/playlists", nil},
		{"GET", "/api/playlists?item=vis1", nil},
		{"GET", "/api/playlists/" + p.ID, nil},
		{"POST", "/api/playlists", map[string]any{"Name": "New"}},
		{"PATCH", "/api/playlists/" + p.ID, map[string]any{"Name": "New"}},
		{"DELETE", "/api/playlists/" + p.ID, nil},
		{"POST", "/api/playlists/" + p.ID + "/back", nil},
		{"POST", "/api/playlists/" + p.ID + "/songs", map[string]any{"Items": []string{"vis1"}}},
		{"PUT", "/api/playlists/" + p.ID + "/songs", map[string]any{"Items": []string{"vis1"}}},
		{"DELETE", "/api/playlists/" + p.ID + "/songs/vis1", nil},
	} {
		w := plVisitorReq(h, c.method, c.path, c.body)
		if w.Code != http.StatusNotFound && w.Code != http.StatusMethodNotAllowed {
			t.Errorf("a visitor got %d from %s %s: %s", w.Code, c.method, c.path, w.Body)
		}
		if strings.Contains(w.Body.String(), "Private") || strings.Contains(w.Body.String(), p.ID) {
			t.Errorf("a visitor was told about the list from %s", c.path)
		}
	}
	if w := plVisitorReq(h, "GET", "/api/playlists/", nil); w.Code != http.StatusNotFound && w.Code != http.StatusMethodNotAllowed {
		t.Errorf("a visitor got %d from /api/playlists/", w.Code)
	}
	_ = ctx
}
