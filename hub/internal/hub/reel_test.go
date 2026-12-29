package hub

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"
)

// set changes what everyone may see, where say changes what's in the vault.
func (s *copySite) set(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := s.h.DB.ExecContext(t.Context(), query, args...); err != nil {
		t.Fatal(err)
	}
}

func TestTheScrollPageNeverRunsDry(t *testing.T) {
	s := openBrain(t)
	for _, id := range []string{"old1", "old2", "bad"} {
		s.readyItem(t, id, "A boat in a storm, "+id, "boats", "short")
	}
	for id, what := range map[string]string{"old1": "seen", "old2": "seen", "bad": "down"} {
		s.say(t, `INSERT INTO marks (item, what, at, topic, slot) VALUES (?, ?, unixepoch() - 1000, 'boats', 'like')`, id, what)
	}
	l := brainFeed(t, s.web(), "/api/reel?n=30")
	if brainPlace(l, "old1") < 0 || brainPlace(l, "old2") < 0 {
		t.Fatalf("with nothing new it's empty: %+v", l)
	}
	if brainPlace(l, "bad") >= 0 {
		t.Fatal("something that was skipped came round again")
	}

	for k := range fewLeft {
		id := fmt.Sprintf("new%d", k)
		s.readyItem(t, id, fmt.Sprintf("Boat number %d comes home", k), "boats", "short")
	}
	l = brainFeed(t, s.web(), "/api/reel?n=30")
	if brainPlace(l, "old1") >= 0 || brainPlace(l, "old2") >= 0 {
		t.Fatal("things from before came round while there were enough new ones")
	}
	if len(l) != fewLeft {
		t.Fatalf("%d things, want %d", len(l), fewLeft)
	}
}

func TestTheScrollPageHasOnlyVideos(t *testing.T) {
	s := openBrain(t)
	for id, kind := range map[string]string{"short": "short", "clip": "post", "photo": "post", "picture": "picture", "comic": "comic", "long": "video", "words": "article"} {
		s.readyItem(t, id, "A boat at sea, "+id, "boats", kind)
	}
	s.set(t, `UPDATE items SET src = 'https://example.org/clip.mp4', net = 'Reddit' WHERE id = 'clip'`)
	s.set(t, `UPDATE items SET img = 'https://example.org/photo.jpg', net = 'Reddit' WHERE id = 'photo'`)
	// A good short is as good years later.
	s.set(t, `UPDATE items SET date = unixepoch() - 3 * 365 * 86400 WHERE id = 'short'`)
	l := brainFeed(t, s.web(), "/api/reel?n=30")
	if len(l) != 2 || brainPlace(l, "short") < 0 || brainPlace(l, "clip") < 0 {
		t.Fatalf("it shows %+v", l)
	}
}

func TestOneMakerNeverComesTwiceInShortOrder(t *testing.T) {
	s := openBrain(t)
	for maker := range 14 {
		for k := range 6 {
			id := fmt.Sprintf("m%dv%d", maker, k)
			s.readyItem(t, id, fmt.Sprintf("Boat %d of harbour %d", k, maker), "boats", "short")
			s.set(t, `UPDATE items SET by = ? WHERE id = ?`, fmt.Sprintf("Maker %d", maker), id)
		}
	}
	// One of them is far more popular than the rest.
	s.set(t, `UPDATE items SET views = 900000000, likes = 9000000 WHERE by = 'Maker 3'`)
	web, name, got := s.web(), "", []View{}
	for len(got) < 60 {
		w := plReq(web, "GET", fmt.Sprintf("/api/reel?name=%s&at=%d&n=12", name, len(got)), nil)
		var r struct {
			Name  string
			Items []View
		}
		if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil || len(r.Items) == 0 {
			t.Fatalf("after %d: %s", len(got), w.Body)
		}
		name, got = r.Name, append(got, r.Items...)
	}
	last := map[string]int{}
	for k, v := range got {
		if was, ok := last[v.By]; ok && k-was <= 4 {
			t.Errorf("%s came at %d and again at %d", v.By, was, k)
		}
		last[v.By] = k
	}
	// Once in a while chance leaves one of them out, but never this many.
	if len(last) < 10 {
		t.Errorf("only %d of 14 makers in %d videos", len(last), len(got))
	}
}

func TestAnAppGoesOnWithTheFeedItKept(t *testing.T) {
	s := openBrain(t)
	for k := range 12 {
		s.readyItem(t, fmt.Sprintf("b%d", k), fmt.Sprintf("Boat number %d comes home", k), "boats", "article")
	}
	type boot struct {
		Feed struct {
			Name  string
			Items []View
		}
	}
	web := s.web()
	ask := func(path string) (b boot) {
		t.Helper()
		if err := json.Unmarshal(plReq(web, "GET", path, nil).Body.Bytes(), &b); err != nil {
			t.Fatal(err)
		}
		return b
	}
	first := ask("/api/boot")
	again := ask("/api/boot?feed=" + first.Feed.Name)
	if len(first.Feed.Items) == 0 || again.Feed.Name != first.Feed.Name || len(again.Feed.Items) != len(first.Feed.Items) {
		t.Fatalf("%q with %d became %q with %d", first.Feed.Name, len(first.Feed.Items), again.Feed.Name, len(again.Feed.Items))
	}
	for k, v := range first.Feed.Items {
		if again.Feed.Items[k].ID != v.ID {
			t.Fatalf("place %d changed from %s to %s", k, v.ID, again.Feed.Items[k].ID)
		}
	}
	if gone := ask("/api/boot?feed=0123456789abcdef"); gone.Feed.Name == "0123456789abcdef" || len(gone.Feed.Items) == 0 {
		t.Errorf("a feed nobody knows gave %q with %d", gone.Feed.Name, len(gone.Feed.Items))
	}
}

func TestAnswersArePackedForWhoeverCanUnpackThem(t *testing.T) {
	s := openBrain(t)
	for k := range 12 {
		s.readyItem(t, fmt.Sprintf("b%d", k), fmt.Sprintf("Boat number %d comes home", k), "boats", "article")
	}
	web := s.web()
	ask := func(how string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/api/items?n=12", nil)
		r.Host = testHost
		r.Header.Set("Tailscale-User-Login", testOwner)
		r.Header.Set("Accept-Encoding", how)
		w := httptest.NewRecorder()
		web.ServeHTTP(w, r)
		return w
	}
	plain, packed := ask("identity"), ask("gzip, br")
	if plain.Header().Get("Content-Encoding") != "" || !json.Valid(plain.Body.Bytes()) {
		t.Fatalf("asked for plain, got %q", plain.Header().Get("Content-Encoding"))
	}
	if packed.Header().Get("Content-Encoding") != "gzip" || packed.Body.Len() >= plain.Body.Len()/2 {
		t.Fatalf("%d bytes became %d", plain.Body.Len(), packed.Body.Len())
	}
	z, err := gzip.NewReader(packed.Body)
	if err != nil {
		t.Fatal(err)
	}
	var v struct{ Items []View }
	if err := json.NewDecoder(z).Decode(&v); err != nil || len(v.Items) != 12 {
		t.Fatalf("%d items, %v", len(v.Items), err)
	}
}
