package hub

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/fetch"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

func mixTracks(t *testing.T, s *copySite, moods []string, each int) map[string][]string {
	t.Helper()
	ctx := context.Background()
	if _, err := s.h.DB.ExecContext(ctx, `INSERT INTO topics (id, name, slot) VALUES ('music', 'Music', 'like')`); err != nil {
		t.Fatal(err)
	}
	ids := map[string][]string{}
	for _, mood := range moods {
		for k := range each {
			yt := fmt.Sprintf("%s%06d", mood[:3], k)
			id := fmt.Sprintf("%s-%d", mood, k)
			i := store.Item{ID: id, Kind: "song", Topic: "music", Title: fmt.Sprintf("A %s boat song %d", mood, k), By: fmt.Sprintf("Singer %s %d", mood, k), Site: "YouTube", URL: "https://youtube.com/watch?v=" + yt, YT: yt, Date: time.Now().AddDate(0, -k-1, 0).Unix(), Views: 5e6, Likes: 1e5, Len: 200}
			if _, err := s.h.DB.Put(ctx, i); err != nil {
				t.Fatal(err)
			}
			if _, err := s.h.DB.ExecContext(ctx, `UPDATE items SET img_state = 'ok', read_state = 'read' WHERE id = ?`, id); err != nil {
				t.Fatal(err)
			}
			ids[mood] = append(ids[mood], id)
		}
	}
	for _, mood := range moods {
		for k := range each {
			yt := fmt.Sprintf("%s%06d", mood[:3], k)
			for place := range 10 {
				other := fmt.Sprintf("%s%06d", mood[:3], (k+place)%each)
				if _, err := s.h.DB.ExecContext(ctx, `INSERT INTO alike (yt, place, other, title, by, views, likes, len) VALUES (?, ?, ?, 'x', '', 1, 1, 200)`, yt, place, other); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	return ids
}

func mixLike(t *testing.T, s *copySite, id, what string) {
	t.Helper()
	s.say(t, `INSERT INTO marks (item, what, at, topic, slot) VALUES (?, ?, unixepoch(), 'music', 'like')`, id, what)
}

func TestFindBringsOneInAndTakesOnlyItOut(t *testing.T) {
	s := openBrain(t)
	ctx := context.Background()
	h := s.web()
	if w := plReq(h, "GET", "/api/find", nil); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "hackernews") {
		t.Fatalf("the places: %d %s", w.Code, w.Body)
	}
	if w := plReq(h, "GET", "/api/find?place=nowhere&q=boats", nil); w.Code != http.StatusBadRequest {
		t.Errorf("a place that doesn't exist gave %d", w.Code)
	}
	if w := plReq(h, "GET", "/api/find?place=hackernews&q=", nil); w.Code != http.StatusBadRequest {
		t.Errorf("a search with no words gave %d", w.Code)
	}
	now := time.Now().Unix()
	found := []fetch.Found{
		{Item: store.Item{ID: "found1", Kind: "article", Title: "A found boat story", By: "found.example", Site: "found.example", URL: "https://found.example/story", Date: now, Lede: "A lede about boats"}},
		{Item: store.Item{ID: "found2", Kind: "article", Title: "Another found boat story", By: "found.example", Site: "found.example", URL: "https://found.example/story2", Date: now}},
	}
	s.h.hits.keep(found)
	if w := plReq(h, "POST", "/api/find/never", map[string]string{}); w.Code != http.StatusBadRequest {
		t.Errorf("a search that never gave that id gave %d: %s", w.Code, w.Body)
	}
	if w := plReq(h, "POST", "/api/find/found1", map[string]string{"Topic": "boats"}); w.Code != http.StatusOK {
		t.Fatalf("bringing one in gave %d: %s", w.Code, w.Body)
	}
	var mine, kept, fit int
	var why, opinion string
	if err := s.h.DB.QueryRowContext(ctx, `SELECT mine, kept, fit, why, opinion FROM items WHERE id = 'found1'`).Scan(&mine, &kept, &fit, &why, &opinion); err != nil {
		t.Fatal(err)
	}
	if mine != 1 || kept != 1 || fit != 1 || why != youAdded || opinion != "yes" {
		t.Fatalf("brought in as mine %d kept %d fit %d why %q opinion %q", mine, kept, fit, why, opinion)
	}
	if w := plReq(h, "POST", "/api/find/found2", map[string]string{"Topic": "boats"}); w.Code != http.StatusOK {
		t.Fatalf("bringing the second one in gave %d: %s", w.Code, w.Body)
	}
	if w := plReq(h, "DELETE", "/api/find/found1", nil); w.Code != http.StatusOK {
		t.Fatalf("taking it out gave %d: %s", w.Code, w.Body)
	}
	var n int
	if err := s.h.DB.QueryRowContext(ctx, `SELECT count(*) FROM items WHERE id = 'found1'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatal("the found thing is still there")
	}
	if err := s.h.DB.QueryRowContext(ctx, `SELECT count(*) FROM items WHERE id = 'found2'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatal("taking one out took another with it")
	}
	if w := plReq(h, "DELETE", "/api/find/found1", nil); w.Code != http.StatusBadRequest {
		t.Errorf("taking the same one out twice gave %d", w.Code)
	}
	if _, err := s.h.DB.ExecContext(ctx, `INSERT INTO sources (id, kind, url, topic) VALUES (1, 'feed', 'https://src.example/feed', 'boats')`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.h.DB.Put(ctx, store.Item{ID: "fromsrc", Topic: "boats", Kind: "article", Title: "From a source", URL: "https://src.example/story", Date: now, Kept: true, Source: sql.NullInt64{Int64: 1, Valid: true}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.h.DB.ExecContext(ctx, `UPDATE items SET mine = 1, why = ?, kept = 1 WHERE id = 'fromsrc'`, youAdded); err != nil {
		t.Fatal(err)
	}
	if w := plReq(h, "DELETE", "/api/find/fromsrc", nil); w.Code != http.StatusBadRequest {
		t.Errorf("taking out something from a source gave %d: %s", w.Code, w.Body)
	}
	if err := s.h.DB.QueryRowContext(ctx, `SELECT count(*) FROM items WHERE id = 'fromsrc'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatal("something from a source was taken out")
	}
	s.readyItem(t, "plain1", "A plain boat story", "boats", "article")
	if w := plReq(h, "DELETE", "/api/find/plain1", nil); w.Code != http.StatusBadRequest {
		t.Errorf("taking out a plain thing gave %d", w.Code)
	}
	if w := plReq(h, "DELETE", "/api/find/found2", nil); w.Code != http.StatusOK {
		t.Fatalf("taking out the second one gave %d: %s", w.Code, w.Body)
	}
	for _, id := range []string{"fromsrc", "plain1"} {
		if err := s.h.DB.QueryRowContext(ctx, `SELECT count(*) FROM items WHERE id = ?`, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 1 {
			t.Errorf("%s was taken out", id)
		}
	}
}

func TestMixesAreAboutDifferentMoodsAndLeaveSkippedSongsOut(t *testing.T) {
	s := openBrain(t)
	ids := mixTracks(t, s, []string{"slow", "fast", "calm"}, 10)
	for _, id := range []string{ids["slow"][0], ids["slow"][1], ids["fast"][0], ids["calm"][0]} {
		mixLike(t, s, id, "up")
	}
	skipped := ids["slow"][5]
	mixLike(t, s, skipped, "down")
	w := plReq(s.web(), "GET", "/api/mixes", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("mixes gave %d: %s", w.Code, w.Body)
	}
	var r struct{ Mixes []Playlist }
	if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	if len(r.Mixes) != 3 {
		t.Fatalf("%d mixes: %+v", len(r.Mixes), r.Mixes)
	}
	seen := map[string]bool{}
	each := make([]map[string]bool, len(r.Mixes))
	for k, mix := range r.Mixes {
		if !strings.HasPrefix(mix.Name, "Songs like ") || seen[mix.Name] {
			t.Errorf("mix %d is called %q", k, mix.Name)
		}
		seen[mix.Name] = true
		if len(mix.Songs) < 8 {
			t.Errorf("%s has %d songs", mix.Name, len(mix.Songs))
		}
		each[k] = map[string]bool{}
		for _, v := range mix.Songs {
			if v.ID == skipped {
				t.Errorf("the skipped song is in %s", mix.Name)
			}
			each[k][v.ID] = true
		}
	}
	for a := range r.Mixes {
		for b := a + 1; b < len(r.Mixes); b++ {
			for id := range each[a] {
				if each[b][id] {
					t.Errorf("%q and %q are about the same mood, both holding %s", r.Mixes[a].Name, r.Mixes[b].Name, id)
				}
			}
		}
	}
}

func TestVisitorMixesAreNamedAfterTopicsOnly(t *testing.T) {
	s := openBrain(t)
	ids := mixTracks(t, s, []string{"slow", "fast"}, 10)
	for _, id := range []string{ids["slow"][0], ids["slow"][1], ids["fast"][0]} {
		mixLike(t, s, id, "up")
	}
	w := plReq(s.web(), "GET", "/api/mixes", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("the owner's mixes gave %d: %s", w.Code, w.Body)
	}
	var own struct{ Mixes []Playlist }
	if err := json.Unmarshal(w.Body.Bytes(), &own); err != nil {
		t.Fatal(err)
	}
	personal := false
	for _, mix := range own.Mixes {
		if strings.HasPrefix(mix.Name, "Songs like ") || mix.Name == "Songs you like" {
			personal = true
		}
	}
	if !personal {
		t.Fatalf("the owner has no mix from what they like: %+v", own.Mixes)
	}
	w = plVisitorReq(s.guestWeb(), "GET", "/api/mixes", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("a visitor's mixes gave %d: %s", w.Code, w.Body)
	}
	var guest struct{ Mixes []Playlist }
	if err := json.Unmarshal(w.Body.Bytes(), &guest); err != nil {
		t.Fatal(err)
	}
	if len(guest.Mixes) == 0 {
		t.Fatal("a visitor got no mixes")
	}
	topics, err := s.h.DB.Topics(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	named := map[string]bool{}
	for _, topic := range topics {
		named[topic.Name] = true
	}
	for _, mix := range guest.Mixes {
		if !named[mix.Name] {
			t.Errorf("a visitor's mix is called %q", mix.Name)
		}
	}
}
