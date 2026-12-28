package fetch

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/safehttp"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

const (
	listing = `{"data":{"children":[
{"kind":"t3","data":{"id":"a1","title":"Boats &amp; bridges","author":"ann","selftext":"","url":"https://www.reddit.com/gallery/a1","score":900,"num_comments":2,"created_utc":%[1]d,"removed_by_category":null,"gallery_data":{"items":[{"media_id":"m2"},{"media_id":"m1"}]},"media_metadata":{"m1":{"s":{"u":"https://preview.redd.it/one.jpg?s=1","x":10,"y":10}},"m2":{"s":{"u":"https://preview.redd.it/two.jpg?s=2","x":1200,"y":800}}}}},
{"kind":"t3","data":{"id":"a2","title":"A long story about a harbour","author":"bob","selftext":"raw *text*","selftext_html":"<div><p>%[2]s</p>\n<p>The end.</p></div>","url":"https://www.reddit.com/r/boats/comments/a2","score":300,"num_comments":0,"created_utc":%[1]d}},
{"kind":"t3","data":{"id":"a3","title":"Passed on","author":"cat","selftext":"","url":"https://www.reddit.com/r/x/comments/b9","score":200,"num_comments":0,"created_utc":%[1]d,"crosspost_parent_list":[{"id":"b9","url":"https://v.redd.it/b9","preview":{"images":[{"source":{"url":"https://external-preview.redd.it/b9.png?x=1&amp;s=3","width":640,"height":360}}]}}]}},
{"kind":"t3","data":{"id":"a4","title":"Not for everyone","author":"dan","over_18":true,"url":"https://i.redd.it/a4.jpg","score":5000,"created_utc":%[1]d}},
{"kind":"t3","data":{"id":"a5","title":"Rules","author":"mod","stickied":true,"url":"https://i.redd.it/a5.jpg","score":4000,"created_utc":%[1]d}},
{"kind":"t3","data":{"id":"a6","title":"Taken down","author":"eve","removed_by_category":"moderator","url":"https://i.redd.it/a6.jpg","score":4000,"created_utc":%[1]d}},
{"kind":"t3","data":{"id":"a7","title":"Two words","author":"fay","selftext":"Hm.","url":"https://www.reddit.com/r/boats/comments/a7","score":3000,"created_utc":%[1]d}}
]}}`
	talk = `[{"data":{"children":[{"kind":"t3","data":{"id":"a1"}}]}},{"data":{"children":[
{"kind":"t1","data":{"author":"AutoModerator","body":"Read the rules","score":1}},
{"kind":"t1","data":{"author":"gil","body":"What a **boat**","body_html":"<div><p>What a <strong>boat</strong></p></div>","score":77}},
{"kind":"t1","data":{"author":"[deleted]","body":"[deleted]","score":50}},
{"kind":"more","data":{}}]}}]`
)

// pretend is a Reddit that knows one key.
func pretend(t *testing.T) (signs, reads *atomic.Int32, agent *atomic.Value) {
	t.Helper()
	signs, reads, agent = &atomic.Int32{}, &atomic.Int32{}, &atomic.Value{}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /sign", func(w http.ResponseWriter, r *http.Request) {
		signs.Add(1)
		agent.Store(r.UserAgent())
		id, secret, _ := r.BasicAuth()
		if id != "the-id" || secret != "the-secret" || r.FormValue("grant_type") != "client_credentials" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		fmt.Fprintf(w, `{"access_token":"t%d","token_type":"bearer","expires_in":86400}`, signs.Load())
	})
	guard := func(f http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			reads.Add(1)
			if r.Header.Get("Authorization") != fmt.Sprintf("Bearer t%d", signs.Load()) || r.UserAgent() != agent.Load() {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			f(w, r)
		}
	}
	mux.HandleFunc("GET /r/boats/top", guard(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, listing, time.Now().Add(-50*time.Hour).Unix(), strings.Repeat("The harbour was quiet. ", 20))
	}))
	mux.HandleFunc("GET /comments/a1", guard(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, talk) }))
	mux.HandleFunc("GET /archive", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusBadGateway) })
	s := httptest.NewServer(mux)
	c, a, b, d, g := safehttp.Client, redditSignIn, redditAPI, archive, gap
	gap = 0
	safehttp.Client, redditSignIn, redditAPI, archive = s.Client(), s.URL+"/sign", s.URL, s.URL+"/archive?s=%s&a=%d&b=%d"
	t.Cleanup(func() {
		s.Close()
		safehttp.Client, redditSignIn, redditAPI, archive, gap = c, a, b, d, g
	})
	return signs, reads, agent
}

func TestRedditWithAKey(t *testing.T) {
	signs, _, agent := pretend(t)
	ctx := context.Background()
	file := filepath.Join(t.TempDir(), "reddit.key")
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO topics (id, name) VALUES ('boats', 'Boats'); INSERT INTO sources (id, kind, url, topic, every) VALUES (1, 'reddit', 'https://reddit.com/r/boats', 'boats', 21600)`); err != nil {
		t.Fatal(err)
	}
	f := &Fetcher{DB: db, Log: slog.New(slog.DiscardHandler), Reddit: &Reddit{File: file}}
	look := func() store.Source {
		t.Helper()
		l, err := db.Sources(ctx, `WHERE id = 1`)
		if err != nil || len(l) != 1 {
			t.Fatal(l, err)
		}
		return l[0]
	}

	// No key, and the archive is down: it says what is missing and waits.
	f.round(ctx)
	if s := look(); s.Fails != 1 || !strings.Contains(s.Error, "needs a key") || s.NextAt < time.Now().Unix()+3600 || signs.Load() != 0 {
		t.Fatalf("without a key: %+v, asked %d times", s, signs.Load())
	}

	// The key is put there while the hub runs. The waiting ends by itself.
	if err := os.WriteFile(file, []byte("id=the-id\nsecret=the-secret\nuser=somebody\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.round(ctx)
	if s := look(); s.Fails != 0 || s.Error != "" || s.LastOK == 0 || s.Title != "r/boats" {
		t.Fatalf("with a key: %+v", s)
	}
	if a := agent.Load(); a != "linux:nexus-reader:1.0 (by /u/somebody)" {
		t.Errorf("Reddit was told %q", a)
	}
	if signs.Load() != 1 {
		t.Errorf("signed in %d times for one round", signs.Load())
	}
	rows, err := db.Items(ctx, `ORDER BY likes DESC`)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("%d posts came in: %+v", len(rows), rows)
	}
	if g := rows[0]; g.Title != "Boats & bridges" || g.Img != "https://preview.redd.it/two.jpg?s=2" || g.W != 1200 || g.By != "r/boats" || g.At != "u/ann" || g.URL != "https://reddit.com/r/boats/comments/a1" {
		t.Errorf("the gallery: %+v", g)
	}
	if w := rows[1]; w.Img != "" || !strings.HasPrefix(w.Body, "The harbour was quiet.") || !strings.HasSuffix(w.Body, "\n\nThe end.") {
		t.Errorf("the story: %+v", w)
	}
	if p := rows[2]; p.Img != "https://external-preview.redd.it/b9.png?x=1&s=3" || p.H != 360 {
		t.Errorf("the one passed on: %+v", p)
	}
	if c, _ := db.Comments(ctx, rows[0].ID); len(c) != 1 || c[0].Who != "gil" || c[0].Text != "What a boat" || c[0].Up != 77 {
		t.Errorf("what people said: %+v", c)
	}
}

func TestRedditSignsInAgain(t *testing.T) {
	signs, _, _ := pretend(t)
	file := filepath.Join(t.TempDir(), "reddit.key")
	r, f := &Reddit{File: file}, &Fetcher{}
	f.Reddit = r
	src := &store.Source{URL: "https://reddit.com/r/boats"}
	if err := os.WriteFile(file, []byte("id=the-id\nsecret=wrong\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readReddit(context.Background(), f, src); err == nil || !strings.Contains(err.Error(), "didn't take the key") || strings.Contains(err.Error(), "wrong") {
		t.Fatalf("a wrong key: %v", err)
	}
	if err := os.WriteFile(file, []byte("id=the-id\nsecret=the-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readReddit(context.Background(), f, src); err != nil {
		t.Fatal(err)
	}
	// Reddit forgets the sign-in before its time is up.
	before := signs.Add(1)
	if _, err := readReddit(context.Background(), f, src); err == nil {
		t.Fatal("the old sign-in still worked")
	}
	if _, err := readReddit(context.Background(), f, src); err != nil || signs.Load() != before+1 {
		t.Fatalf("it didn't sign in again: %v, %d", err, signs.Load()-before)
	}
}
