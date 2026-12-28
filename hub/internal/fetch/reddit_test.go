package fetch

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/safehttp"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

// Rows as the reader on Apify gives them.
const rows = `[
{"dataType":"post","id":"a1","title":"Boats &amp; bridges","body":null,"link":"https://i.redd.it/a1.jpeg","author":"ann","flair":"Pictures","score":900,"imageUrls":["https://i.redd.it/a1.jpeg","https://i.redd.it/a2.jpeg"],"videoUrl":null,"thumbnailUrl":"https://preview.redd.it/a1.jpeg?width=640","isNsfw":false,"createdAt":"%[1]s"},
{"dataType":"comment","id":"c1","postId":"a1","author":"gil","body":"What a boat","score":77,"isDeleted":false},
{"dataType":"comment","id":"c2","postId":"a1","author":"AutoModerator","body":"Read the rules","score":1},
{"dataType":"comment","id":"c3","postId":"a1","author":"hal","body":"[removed]","score":9},
{"dataType":"post","id":"b1","title":"A harbour at night","body":null,"link":"https://v.redd.it/b1","author":"bob","flair":null,"score":800,"imageUrls":[],"videoUrl":"https://v.redd.it/b1/HLSPlaylist.m3u8?a=1","thumbnailUrl":"https://external-preview.redd.it/b1.png","createdAt":"%[1]s"},
{"dataType":"post","id":"d1","title":"How a lock works","body":null,"link":"https://www.canals.example/locks?utm_source=x","author":"cat","flair":null,"score":700,"imageUrls":[],"thumbnailUrl":"https://external-preview.redd.it/d1.png","createdAt":"%[1]s"},
{"dataType":"comment","id":"c4","postId":"d1","author":"ivy","body":"I live next to one","score":5},
{"dataType":"post","id":"e1","title":"A song about the sea","body":null,"link":"https://www.youtube.com/watch?list=1&v=abcdefghijk","author":"dan","flair":null,"score":600,"imageUrls":[],"createdAt":"%[1]s"},
{"dataType":"post","id":"f1","title":"Six weeks on a river","body":"%[2]s\n\nThe end.","link":"https://www.reddit.com/r/boats/comments/f1/","author":"eve","flair":"Story","score":500,"imageUrls":null,"createdAt":"%[1]s"},
{"dataType":"post","id":"g1","title":"My mast fell off","body":"%[2]s","link":"https://www.reddit.com/r/boats/comments/g1/","author":"fay","flair":"Help Needed","score":400,"imageUrls":null,"createdAt":"%[1]s"},
{"dataType":"post","id":"h1","title":"Not for everyone","link":"https://i.redd.it/h1.jpeg","author":"gus","score":5000,"imageUrls":["https://i.redd.it/h1.jpeg"],"isNsfw":true,"createdAt":"%[1]s"},
{"dataType":"post","id":"i1","title":"Two words","body":"Hm.","link":"https://www.reddit.com/r/boats/comments/i1/","author":"hue","score":3000,"imageUrls":null,"createdAt":"%[1]s"},
{"dataType":"post","id":"j1","title":".","link":"https://i.redd.it/j1.jpeg","author":"ian","score":900,"imageUrls":["https://i.redd.it/j1.jpeg"],"createdAt":"%[1]s"},
{"dataType":"post","id":"k1","title":"A storm last week","link":"https://i.redd.it/k1.jpeg","author":"jan","score":9000,"imageUrls":["https://i.redd.it/k1.jpeg"],"createdAt":"2020-01-02T03:04:05Z"}
]`

// pretend is an Apify that knows one key, and a run that takes one look before it's done.
func pretend(t *testing.T, ends string) (asked map[string]any) {
	t.Helper()
	asked = map[string]any{}
	looks := 0
	mux := http.NewServeMux()
	guard := func(f http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer the-key" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			f(w, r)
		}
	}
	mux.HandleFunc("POST /acts/{actor}/runs", guard(func(w http.ResponseWriter, r *http.Request) {
		asked["actor"], asked["most"] = r.PathValue("actor"), r.URL.Query().Get("maxTotalChargeUsd")
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		asked["urls"], asked["time"] = fmt.Sprint(in["startUrls"]), in["time"]
		if ends == "poor" {
			w.WriteHeader(http.StatusPaymentRequired)
			return
		}
		w.WriteHeader(http.StatusCreated)
		fmt.Fprint(w, `{"data":{"id":"r1","status":"READY","defaultDatasetId":"d1"}}`)
	}))
	mux.HandleFunc("GET /actor-runs/r1", guard(func(w http.ResponseWriter, r *http.Request) {
		looks++
		s := "RUNNING"
		if looks > 1 {
			s = ends
		}
		fmt.Fprintf(w, `{"data":{"id":"r1","status":%q,"defaultDatasetId":"d1"}}`, s)
	}))
	mux.HandleFunc("GET /datasets/d1/items", guard(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, rows, time.Now().Add(-20*time.Hour).UTC().Format(time.RFC3339), strings.Repeat("The river was quiet. ", 20))
	}))
	mux.HandleFunc("GET /archive", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusBadGateway) })
	s := httptest.NewServer(mux)
	c, a, b, g := safehttp.Client, apifyAPI, archive, gap
	safehttp.Client, apifyAPI, archive, gap = s.Client(), s.URL, s.URL+"/archive?s=%s&a=%d&b=%d", 0
	t.Cleanup(func() {
		s.Close()
		safehttp.Client, apifyAPI, archive, gap = c, a, b, g
	})
	return asked
}

func key(t *testing.T, k string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "apify.key")
	if err := os.WriteFile(p, []byte(k+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRedditThroughApify(t *testing.T) {
	asked := pretend(t, "SUCCEEDED")
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO topics (id, name) VALUES ('boats', 'Boats'); INSERT INTO sources (id, kind, url, topic, every) VALUES (1, 'reddit', 'https://reddit.com/r/boats', 'boats', 86400)`); err != nil {
		t.Fatal(err)
	}
	f := &Fetcher{DB: db, Log: slog.New(slog.DiscardHandler), Apify: key(t, "the-key")}
	f.round(ctx)
	if l, _ := db.Sources(ctx, ``); l[0].Error != "" || l[0].Title != "r/boats" || l[0].NextAt < time.Now().Unix()+86000 {
		t.Fatalf("the source: %+v", l[0])
	}
	if asked["actor"] != "dami_studio~reddit-scraper" || asked["most"] != "0.02" || asked["time"] != "day" || asked["urls"] != "[https://www.reddit.com/r/boats]" {
		t.Errorf("asked for %v", asked)
	}
	l, err := db.Items(ctx, `ORDER BY likes DESC`)
	if err != nil {
		t.Fatal(err)
	}
	if len(l) != 5 {
		t.Fatalf("%d things are in: %+v", len(l), l)
	}
	if p := l[0]; p.Kind != "post" || p.Title != "Boats & bridges" || p.Img != "https://i.redd.it/a1.jpeg" || p.Net != "Reddit" || p.By != "r/boats" || p.At != "u/ann" || p.URL != "https://reddit.com/r/boats/comments/a1" {
		t.Errorf("the picture: %+v", p)
	}
	if l[0].Said != 1 || l[1].Said != 0 {
		t.Errorf("the counts: %d and %d", l[0].Said, l[1].Said)
	}
	if c, _ := db.Comments(ctx, l[0].ID); len(c) != 1 || c[0].Who != "gil" || c[0].Up != 77 {
		t.Errorf("what people said: %+v", c)
	}
	if p := l[1]; p.Kind != "post" || p.Src != "https://v.redd.it/b1/HLSPlaylist.m3u8?a=1" || p.Img != "https://external-preview.redd.it/b1.png" {
		t.Errorf("the video: %+v", p)
	}
	if p := l[2]; p.Kind != "article" || p.URL != "https://canals.example/locks" || p.Site != "canals.example" || p.By != "r/boats" {
		t.Errorf("the page somewhere else: %+v", p)
	}
	if p := l[3]; p.Kind != "video" || p.YT != "abcdefghijk" {
		t.Errorf("the one from YouTube: %+v", p)
	}
	if p := l[4]; p.Kind != "post" || p.Img != "" || !strings.HasSuffix(p.Body, "\n\nThe end.") {
		t.Errorf("the story: %+v", p)
	}
}

func TestRedditSaysWhatIsWrong(t *testing.T) {
	src := &store.Source{URL: "https://reddit.com/r/boats"}
	for _, c := range []struct{ name, ends, key, want string }{
		{"a wrong key", "SUCCEEDED", "another-key", "doesn't know this key"},
		{"nothing left this month", "poor", "the-key", "allowance"},
		{"the run failed", "FAILED", "the-key", "stopped: failed"},
	} {
		t.Run(c.name, func(t *testing.T) {
			pretend(t, c.ends)
			_, err := readReddit(context.Background(), &Fetcher{Apify: key(t, c.key)}, src)
			if err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), c.key) {
				t.Errorf("it said %v", err)
			}
		})
	}
	t.Run("no key and no archive", func(t *testing.T) {
		pretend(t, "")
		if _, err := readReddit(context.Background(), &Fetcher{}, src); err == nil || !strings.Contains(err.Error(), "needs an Apify key") {
			t.Errorf("it said %v", err)
		}
	})
}
