package hub_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/hub"
	"github.com/NandishwarSingh/nexus/hub/internal/safehttp"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

// withSongs opens a hub with twenty songs of one topic: ten slow ones and ten fast ones, by twenty people.
func withSongs(t *testing.T) (*site, map[string]string) {
	t.Helper()
	s, ctx, ids := open(t), context.Background(), map[string]string{}
	if _, err := s.hub.DB.Exec(`INSERT INTO topics (id, name, slot) VALUES ('music', 'Music', 'like')`); err != nil {
		t.Fatal(err)
	}
	for m, mood := range []string{"slow", "fast"} {
		for k := range 10 {
			yt := fmt.Sprintf("%s_______%d", mood[:3], k)
			i := store.Item{Kind: "song", Topic: "music", Title: strings.Repeat(string(rune('A'+k)), 4) + " " + mood, By: fmt.Sprintf("Singer %d", m*10+k), Site: "YouTube", URL: "https://youtube.com/watch?v=" + yt, YT: yt, Date: time.Now().AddDate(-k, -1, 0).Unix(), Views: 5e6, Likes: 1e5, Len: 200}
			if _, err := s.hub.DB.Put(ctx, i); err != nil {
				t.Fatal(err)
			}
			if err := s.hub.DB.QueryRow(`SELECT id FROM items WHERE yt = ?`, yt).Scan(&i.ID); err != nil {
				t.Fatal(err)
			}
			ids[fmt.Sprint(mood, k)] = i.ID
			if _, err := s.hub.DB.Exec(`INSERT INTO alike_asked (yt, at, n) VALUES (?, unixepoch(), 10)`, yt); err != nil {
				t.Fatal(err)
			}
			for place := range 10 {
				other := fmt.Sprintf("%s_______%d", mood[:3], (k+place)%10)
				if _, err := s.hub.DB.Exec(`INSERT INTO alike (yt, place, other, title, by, views, likes, len) VALUES (?,?,?,?,?,1,1,200)`, yt, place, other, "x", ""); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	for k := range 24 {
		i := store.Item{Kind: "video", Topic: "boats", Title: fmt.Sprintf("How boat number %d was built", k), By: fmt.Sprintf("Builder %d", k), Site: "YouTube", URL: fmt.Sprintf("https://youtube.com/watch?v=boat%d", k), YT: fmt.Sprintf("boat%07d", k), Date: time.Now().AddDate(0, 0, -k-1).Unix(), Views: 1e5, Likes: 5e3, Len: 600}
		if _, err := s.hub.DB.Put(ctx, i); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.hub.DB.Exec(`UPDATE items SET fit = 1, img_state = 'ok'`); err != nil {
		t.Fatal(err)
	}
	s.want(200, s.ask("POST", "/api/vault/password", map[string]string{"next": "a long password"}))
	return s, ids
}

func (s *site) list(path string) []hub.View {
	s.t.Helper()
	var r struct{ Items []hub.View }
	if err := json.Unmarshal([]byte(s.want(200, s.ask("GET", path, nil))), &r); err != nil {
		s.t.Fatal(err)
	}
	return r.Items
}

// daysPass moves everything the owner did and saw into the past.
func (s *site) daysPass(n int) {
	s.t.Helper()
	err := s.hub.Vault.With(func(db *sql.DB) error {
		for _, table := range []string{"marks", "shown"} {
			if _, err := db.Exec(`UPDATE `+table+` SET at = at - ?`, n*86400); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		s.t.Fatal(err)
	}
}

func place(l []hub.View, id string) int {
	return slices.IndexFunc(l, func(v hub.View) bool { return v.ID == id })
}

func TestALikedSongComesBackAndASkippedOneDoesNot(t *testing.T) {
	s, ids := withSongs(t)
	liked, skipped := ids["slow0"], ids["fast0"]
	for id, what := range map[string]string{liked: "up", skipped: "down"} {
		s.want(200, s.ask("POST", "/api/shown", []map[string]string{{"ID": id, "Slot": "like"}}))
		s.want(200, s.ask("PUT", "/api/marks/"+id+"/"+what, nil))
	}
	if place(s.list("/api/feed?n=50"), liked) >= 0 {
		t.Error("it's back at once")
	}
	s.daysPass(2)
	l := s.list("/api/feed?n=50")
	if at := place(l, liked); at < 0 || l[at].Note != "You like this one" {
		t.Errorf("the liked song didn't come back: place %d", at)
	}
	if place(l, skipped) >= 0 {
		t.Error("the skipped song is in the feed")
	}
	s.daysPass(200)
	if place(s.list("/api/feed?n=50"), skipped) >= 0 {
		t.Error("the skipped song came back later")
	}
}

func TestALikedSongPassedOverWaitsLonger(t *testing.T) {
	s, ids := withSongs(t)
	id := ids["slow0"]
	s.want(200, s.ask("PUT", "/api/marks/"+id+"/up", nil))
	for range 3 {
		s.daysPass(1)
		s.want(200, s.ask("POST", "/api/shown", []map[string]string{{"ID": id, "Slot": "like"}}))
	}
	s.daysPass(2)
	if place(s.list("/api/feed?n=50"), id) >= 0 {
		t.Error("passed over three times and back after two days")
	}
	s.want(200, s.ask("PUT", "/api/marks/"+id+"/seen", nil))
	s.daysPass(1)
	if place(s.list("/api/feed?n=50"), id) < 0 {
		t.Error("played it, and it still waits")
	}
}

func TestALikeLiftsSongsLikeItAndNotTheTopic(t *testing.T) {
	s, ids := withSongs(t)
	s.want(200, s.ask("PUT", "/api/marks/"+ids["slow0"]+"/up", nil))
	s.want(200, s.ask("PUT", "/api/marks/"+ids["fast0"]+"/down", nil))
	slow, fast := 0, 0
	// The order has some chance in it, so several feeds are counted.
	for range 12 {
		for _, v := range s.list("/api/feed?n=20") {
			switch {
			case strings.HasSuffix(v.Title, "slow"):
				slow++
			case strings.HasSuffix(v.Title, "fast"):
				fast++
			}
		}
	}
	if slow < 20 || slow < 3*fast {
		t.Errorf("%d cards like the liked song, %d like the skipped one", slow, fast)
	}
}

func TestWhatPlaysNextIsAlike(t *testing.T) {
	s, ids := withSongs(t)
	s.want(200, s.ask("PUT", "/api/marks/"+ids["slow3"]+"/down", nil))
	l := s.list("/api/after/" + ids["slow1"] + "?n=8")
	if len(l) != 8 || place(l, ids["slow1"]) >= 0 || place(l, ids["slow3"]) >= 0 {
		t.Fatalf("%d songs, itself at %d, the skipped one at %d", len(l), place(l, ids["slow1"]), place(l, ids["slow3"]))
	}
	for _, v := range l[:5] {
		if !strings.HasSuffix(v.Title, "slow") {
			t.Errorf("%s comes right after a slow song", v.Title)
		}
	}
	s.want(404, s.ask("GET", "/api/after/nothing", nil))
}

func TestOldThingsThatWereLookedForComeUp(t *testing.T) {
	s, _ := withSongs(t)
	old := time.Now().AddDate(-13, 0, 0).Unix()
	for k := range 9 {
		i := store.Item{Kind: "video", Topic: "boats", Title: fmt.Sprintf("Old boat %d", k), By: fmt.Sprintf("Archive %d", k), Site: "YouTube", URL: fmt.Sprintf("https://youtube.com/watch?v=oldb%d", k), YT: fmt.Sprintf("oldb%07d", k), Date: old, Views: 1e5, Likes: 5e3, Len: 600}
		if _, err := s.hub.DB.Put(context.Background(), i); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.hub.DB.Exec(`UPDATE items SET fit = 1, img_state = 'ok'`); err != nil {
		t.Fatal(err)
	}
	seen := 0
	for range 6 {
		for _, v := range s.list("/api/feed?n=20") {
			if strings.HasPrefix(v.Title, "Old boat") {
				seen++
			}
		}
	}
	if seen < 3 {
		t.Errorf("%d of them in six feeds of twenty", seen)
	}
}

type answers func(*http.Request) string

func (a answers) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(a(r))), Request: r}, nil
}

func TestNewSongsAroundALikedOne(t *testing.T) {
	s, ids := withSongs(t)
	old := safehttp.Client
	t.Cleanup(func() { safehttp.Client = old })
	safehttp.Client = &http.Client{Transport: answers(func(r *http.Request) string {
		if r.Method == "POST" {
			return `{"contents":{"singleColumnMusicWatchNextResultsRenderer":{"tabbedRenderer":{"watchNextTabbedResultsRenderer":{"tabs":[{}]}}}}}`
		}
		return `<meta itemprop="datePublished" content="2024-05-06T07:08:09-07:00">"playableInEmbed":true`
	})}
	add := func(yt string, at int, other, title string, views, likes, long int) {
		t.Helper()
		if _, err := s.hub.DB.Exec(`INSERT INTO alike (yt, place, other, title, by, views, likes, len) VALUES (?,?,?,?,'New Singer '||?,?,?,?)`, yt, at, other, title, other, views, likes, long); err != nil {
			t.Fatal(err)
		}
	}
	add("slo_______0", 20, "good_______", "A Good One", 3e6, 5e4, 200)
	add("slo_______0", 21, "live_______", "A Good Other (Live)", 3e6, 5e4, 200)
	add("slo_______0", 22, "small______", "Nobody Heard This", 3e3, 50, 200)
	add("slo_______0", 23, "long_______", "One Hour of Songs", 3e6, 5e4, 3600)
	add("slo_______0", 24, "hated______", "Also Around the Skipped One", 3e6, 5e4, 200)
	add("fas_______0", 11, "hated______", "Also Around the Skipped One", 3e6, 5e4, 200)
	add("fas_______1", 20, "other______", "Around No Vote", 3e6, 5e4, 200)
	s.want(200, s.ask("PUT", "/api/marks/"+ids["fast0"]+"/down", nil))
	s.want(200, s.ask("PUT", "/api/marks/"+ids["slow0"]+"/up", nil))
	var got []string
	for range 60 {
		time.Sleep(200 * time.Millisecond)
		got = nil
		rows, err := s.hub.DB.Query(`SELECT yt FROM items WHERE why LIKE 'Often played together with AAAA slow%'`)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var yt string
			_ = rows.Scan(&yt)
			got = append(got, yt)
		}
		rows.Close()
		if len(got) > 0 {
			break
		}
	}
	time.Sleep(300 * time.Millisecond)
	if !slices.Equal(got, []string{"good_______"}) {
		t.Fatalf("brought in %v", got)
	}
}
