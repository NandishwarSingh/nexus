package fetch

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/NandishwarSingh/nexus/hub/internal/safehttp"
)

func serveTunes(t *testing.T, f http.HandlerFunc) {
	t.Helper()
	s := httptest.NewServer(f)
	c, api, page, g := safehttp.Client, tunesAPI, watchPage, gap
	safehttp.Client, tunesAPI, watchPage, gap = s.Client(), s.URL, s.URL+"/watch?v=", 0
	t.Cleanup(func() {
		s.Close()
		safehttp.Client, tunesAPI, watchPage, gap = c, api, page, g
	})
}

func row(id, title, by, long string) string {
	return fmt.Sprintf(`{"playlistPanelVideoRenderer":{"videoId":%q,"title":{"runs":[{"text":%q}]},"longBylineText":{"runs":[{"text":%q}]},"lengthText":{"runs":[{"text":%q}]}}}`, id, title, by, long)
}

func queue(rows ...string) string {
	return `{"contents":{"singleColumnMusicWatchNextResultsRenderer":{"tabbedRenderer":{"watchNextTabbedResultsRenderer":{"tabs":[{"tabRenderer":{"content":{"musicQueueRenderer":{"content":{"playlistPanelRenderer":{"contents":[` + strings.Join(rows, ",") + `]}}}}}}]}}}}}`
}

func TestSongsAroundOne(t *testing.T) {
	var asked map[string]any
	serveTunes(t, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&asked)
		_, _ = io.WriteString(w, queue(
			row("aaaaaaaaaaa", "First Song", "Ann Example • 7.2M views • 57K likes", "3:52"),
			`{"playlistPanelVideoWrapperRenderer":{"primaryRenderer":`+row("bbbbbbbbbbb", "Second", "Bob & Cem • An Album • 2024", "1:02:03")+`}}`,
			row("ccccccccccc", "Third", "Dee • 1.1B plays", ""),
			`{"automixPreviewVideoRenderer":{}}`))
	})
	l, err := (&Fetcher{}).Alike(context.Background(), "aaaaaaaaaaa")
	if err != nil || len(l) != 3 {
		t.Fatal(err, l)
	}
	for k, want := range []Tune{
		{"aaaaaaaaaaa", "First Song", "Ann Example", 7_200_000, 57_000, 232},
		{"bbbbbbbbbbb", "Second", "Bob & Cem", 0, 0, 3723},
		{"ccccccccccc", "Third", "Dee", 1_100_000_000, 0, 0},
	} {
		if l[k] != want {
			t.Errorf("song %d is %+v, want %+v", k, l[k], want)
		}
	}
	if asked["videoId"] != "aaaaaaaaaaa" || asked["playlistId"] != "RDAMVMaaaaaaaaaaa" {
		t.Error("asked for", asked["videoId"], asked["playlistId"])
	}
}

func TestSongsAroundOneGoneWrong(t *testing.T) {
	for name, c := range map[string]struct {
		code int
		body string
		bad  bool
	}{
		"refused": {429, "", true}, "not JSON": {200, "<html>", true}, "another shape": {200, `{"contents":{}}`, true}, "no songs": {200, queue(), false},
	} {
		t.Run(name, func(t *testing.T) {
			serveTunes(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(c.code); _, _ = io.WriteString(w, c.body) })
			if l, err := (&Fetcher{}).Alike(context.Background(), "aaaaaaaaaaa"); (err != nil) != c.bad || len(l) > 0 {
				t.Fatal(l, err)
			}
		})
	}
}

func TestWhetherItPlaysHere(t *testing.T) {
	for name, c := range map[string]struct {
		body string
		ok   bool
	}{
		"plays":     {`<meta itemprop="datePublished" content="2024-05-06T07:08:09-07:00">"playableInEmbed":true`, true},
		"only here": {`<meta itemprop="datePublished" content="2024-05-06T07:08:09-07:00">"playableInEmbed":false`, false},
		"no date":   {`"playableInEmbed":true`, false},
	} {
		t.Run(name, func(t *testing.T) {
			serveTunes(t, func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, c.body) })
			date, ok, err := (&Fetcher{}).Playable(context.Background(), "aaaaaaaaaaa")
			if err != nil || ok != c.ok || ok && date.Year() != 2024 {
				t.Fatal(date, ok, err)
			}
		})
	}
}
