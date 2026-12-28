package fetch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/NandishwarSingh/nexus/hub/internal/safehttp"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

// serveFind starts a local server for one place and points its address there.
func serveFind(t *testing.T, h http.HandlerFunc, addr ...*string) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(h)
	c, g := safehttp.Client, gap
	saved := make([]string, len(addr))
	for i, a := range addr {
		saved[i] = *a
		*a = s.URL
	}
	safehttp.Client, gap = s.Client(), 0
	t.Cleanup(func() {
		s.Close()
		safehttp.Client, gap = c, g
		for i, a := range addr {
			*a = saved[i]
		}
	})
	return s
}

func tfJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func tfReply(t *testing.T, body string, addr ...*string) {
	t.Helper()
	serveFind(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, body)
	}, addr...)
}

func tfYouTube(videos ...map[string]any) string {
	var contents []map[string]any
	for _, v := range videos {
		contents = append(contents, map[string]any{"videoRenderer": v})
	}
	return tfJSON(map[string]any{
		"contents": map[string]any{
			"twoColumnSearchResultsRenderer": map[string]any{
				"primaryContents": map[string]any{
					"sectionListRenderer": map[string]any{
						"contents": []map[string]any{
							{"itemSectionRenderer": map[string]any{"contents": contents}},
						},
					},
				},
			},
		},
	})
}

func tfVideo(id, title, length, views, published, owner, snippet string) map[string]any {
	v := map[string]any{
		"videoId":                  id,
		"title":                    map[string]any{"runs": []map[string]any{{"text": title}}},
		"viewCountText":            map[string]any{"simpleText": views},
		"publishedTimeText":        map[string]any{"simpleText": published},
		"ownerText":                map[string]any{"runs": []map[string]any{{"text": owner}}},
		"detailedMetadataSnippets": []map[string]any{{"snippetText": map[string]any{"runs": []map[string]any{{"text": snippet}}}}},
	}
	if length != "" {
		v["lengthText"] = map[string]any{"simpleText": length}
	}
	return v
}

func tfSongs(items ...map[string]any) string {
	var contents []map[string]any
	for _, it := range items {
		contents = append(contents, map[string]any{"musicResponsiveListItemRenderer": it})
	}
	return tfJSON(map[string]any{
		"contents": map[string]any{
			"tabbedSearchResultsRenderer": map[string]any{
				"tabs": []map[string]any{{
					"tabRenderer": map[string]any{
						"content": map[string]any{
							"sectionListRenderer": map[string]any{
								"contents": []map[string]any{{
									"musicShelfRenderer": map[string]any{"contents": contents},
								}},
							},
						},
					},
				}},
			},
		},
	})
}

func tfSong(id, title, by, album, length, plays string) map[string]any {
	cols := []map[string]any{{
		"musicResponsiveListItemFlexColumnRenderer": map[string]any{"text": map[string]any{"runs": []map[string]any{{"text": title}}}},
	}}
	if by != "" {
		runs := []map[string]any{{"text": by}}
		if album != "" {
			runs = append(runs, map[string]any{"text": " • "}, map[string]any{"text": album})
		}
		if length != "" {
			runs = append(runs, map[string]any{"text": " • "}, map[string]any{"text": length})
		}
		cols = append(cols, map[string]any{
			"musicResponsiveListItemFlexColumnRenderer": map[string]any{"text": map[string]any{"runs": runs}},
		})
	}
	if plays != "" {
		cols = append(cols, map[string]any{
			"musicResponsiveListItemFlexColumnRenderer": map[string]any{"text": map[string]any{"runs": []map[string]any{{"text": plays}}}},
		})
	}
	return map[string]any{"flexColumns": cols, "playlistItemData": map[string]any{"videoId": id}}
}

func tfPodcastResults(items ...map[string]any) string {
	return tfJSON(map[string]any{"results": items})
}

func tfHN(hits ...map[string]any) string {
	return tfJSON(map[string]any{"hits": hits})
}

func tfGitHub(items ...map[string]any) string {
	return tfJSON(map[string]any{"items": items})
}

func tfGHItem(owner, name, desc, lang string, stars int64, set ...func(map[string]any)) map[string]any {
	r := map[string]any{
		"full_name": owner + "/" + name, "description": desc, "html_url": "https://github.com/" + owner + "/" + name,
		"stargazers_count": stars, "language": lang, "pushed_at": "2026-12-20T10:00:00Z",
		"owner": map[string]any{"login": owner, "avatar_url": "https://example.com/a.jpg"},
	}
	for _, f := range set {
		f(r)
	}
	return r
}

func tfWikipedia(pages map[string]any) string {
	return tfJSON(map[string]any{"query": map[string]any{"pages": pages}})
}

func tfWikiPage(title string, index int, extract, fullurl, thumb string, w, h int) map[string]any {
	p := map[string]any{"title": title, "index": index, "extract": extract, "fullurl": fullurl}
	if thumb != "" {
		p["thumbnail"] = map[string]any{"source": thumb, "width": w, "height": h}
	}
	return p
}

const tfAtomHead = `<?xml version="1.0" encoding="UTF-8"?><feed xmlns="http://www.w3.org/2005/Atom"><title>arXiv Search</title>`

func tfAtom(entries ...string) string {
	return tfAtomHead + strings.Join(entries, "") + "</feed>"
}

func tfEntry(id, title, summary, published string, authors ...string) string {
	var as strings.Builder
	for _, a := range authors {
		fmt.Fprintf(&as, "<author><name>%s</name></author>", a)
	}
	return fmt.Sprintf(`<entry><id>%s</id><title>%s</title><summary>%s</summary><published>%s</published><updated>%s</updated>%s</entry>`,
		id, title, summary, published, published, as.String())
}

func tfArchive(docs ...map[string]any) string {
	return tfJSON(map[string]any{"response": map[string]any{"docs": docs}})
}

func tfCommons(pages map[string]any) string {
	return tfJSON(map[string]any{"query": map[string]any{"pages": pages}})
}

func tfCommonsPage(title string, index int, thumb, page, mime string, w, h int, when, licence, artist, about string) map[string]any {
	return map[string]any{
		"title": title, "index": index,
		"imageinfo": []map[string]any{{
			"thumburl": thumb, "descriptionurl": page, "mime": mime, "width": w, "height": h, "timestamp": when,
			"extmetadata": map[string]any{
				"LicenseShortName": map[string]any{"value": licence},
				"Artist":           map[string]any{"value": artist},
				"ImageDescription": map[string]any{"value": about},
			},
		}},
	}
}

func TestFindPlacesAndErrors(t *testing.T) {
	want := []Place{{"youtube", "YouTube"}, {"songs", "Songs"}, {"podcasts", "Podcasts"}, {"hackernews", "Hacker News"},
		{"github", "GitHub"}, {"wikipedia", "Wikipedia"}, {"papers", "Papers"}, {"archive", "Internet Archive"}, {"pictures", "Pictures"}}
	if !reflect.DeepEqual(Places, want) {
		t.Errorf("Places is %+v", Places)
	}
	f := &Fetcher{}
	if _, err := f.Find(context.Background(), "nowhere", "x"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("unknown place said %v, want os.ErrNotExist", err)
	}
	for _, q := range []string{"", "   ", strings.Repeat("a", 201)} {
		if _, err := f.Find(context.Background(), "youtube", q); err == nil {
			t.Errorf("query %q should fail", q)
		}
	}
}

func TestFindYouTube(t *testing.T) {
	serveFind(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Query().Get("prettyPrint") != "false" {
			t.Errorf("asked %s %s", r.Method, r.URL)
		}
		var in struct {
			Context struct {
				Client struct {
					ClientName    string `json:"clientName"`
					ClientVersion string `json:"clientVersion"`
					HL            string `json:"hl"`
					GL            string `json:"gl"`
				} `json:"client"`
			} `json:"context"`
			Query  string `json:"query"`
			Params string `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			t.Errorf("body: %v", err)
		}
		if in.Query != "go" || in.Params != "EgIQAQ==" || in.Context.Client.ClientName != "WEB" ||
			in.Context.Client.ClientVersion != "2.20261201.00.00" || in.Context.Client.HL != "en" || in.Context.Client.GL != "IN" {
			t.Errorf("asked %+v", in)
		}
		_, _ = io.WriteString(w, tfYouTube(tfVideo("c3e6V3pCiEE", "A title", "9:57", "501,167 views", "5 years ago", "Some channel", "first words")))
	}, &youtubeFind)
	before := time.Now().AddDate(-5, 0, 0).Unix()
	got, err := (&Fetcher{}).Find(context.Background(), "youtube", "go")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d results", len(got))
	}
	it := got[0]
	if it.Kind != "video" || it.Title != "A title" || it.By != "Some channel" || it.Site != "YouTube" ||
		it.URL != "https://youtube.com/watch?v=c3e6V3pCiEE" || it.YT != "c3e6V3pCiEE" ||
		it.Img != "https://i.ytimg.com/vi/c3e6V3pCiEE/hqdefault.jpg" || it.W != 480 || it.H != 360 ||
		it.Len != 597 || it.Views != 501167 || it.Lede != "first words" || it.Feed != "" {
		t.Errorf("the result: %+v", it)
	}
	after := time.Now().AddDate(-5, 0, 0).Unix()
	if it.Date < before-2 || it.Date > after+2 {
		t.Errorf("date %d, want around %d", it.Date, before)
	}
}

func TestFindYouTubeStreamedAndMissing(t *testing.T) {
	serveFind(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, tfYouTube(
			tfVideo("a", "Streamed", "1:02:03", "10 views", "Streamed 2 days ago", "C", "S"),
			tfVideo("b", "Live now", "", "5 watching", "", "C", ""),
		))
	}, &youtubeFind)
	got, err := (&Fetcher{}).Find(context.Background(), "youtube", "go")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %+v", got)
	}
	it := got[0]
	if it.Title != "Streamed" || it.Len != 3723 || it.Views != 10 {
		t.Errorf("the result: %+v", it)
	}
	want := time.Now().AddDate(0, 0, -2).Unix()
	if it.Date < want-10 || it.Date > want+10 {
		t.Errorf("date %d, want near %d", it.Date, want)
	}
}

func TestFindSongs(t *testing.T) {
	serveFind(t, func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Context struct {
				Client struct {
					ClientName    string `json:"clientName"`
					ClientVersion string `json:"clientVersion"`
					HL            string `json:"hl"`
					GL            string `json:"gl"`
				} `json:"client"`
			} `json:"context"`
			Query  string `json:"query"`
			Params string `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			t.Errorf("body: %v", err)
		}
		if in.Query != "softly" || in.Params != "EgWKAQIIAWoKEAkQBRAKEAMQBA==" || in.Context.Client.ClientName != "WEB_REMIX" ||
			in.Context.Client.ClientVersion != "1.20261201.01.00" || r.URL.Query().Get("prettyPrint") != "false" {
			t.Errorf("asked %+v at %s", in, r.URL)
		}
		_, _ = io.WriteString(w, tfSongs(tfSong("3DCOBHgEipM", "Softly", "Ann Example", "An Album", "2:36", "666M plays")))
	}, &songsFind)
	got, err := (&Fetcher{}).Find(context.Background(), "songs", "softly")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d results", len(got))
	}
	it := got[0]
	if it.Kind != "song" || it.Title != "Softly" || it.By != "Ann Example" || it.Site != "YouTube" ||
		it.URL != "https://youtube.com/watch?v=3DCOBHgEipM" || it.YT != "3DCOBHgEipM" ||
		it.Img != "https://i.ytimg.com/vi/3DCOBHgEipM/hqdefault.jpg" || it.W != 480 || it.H != 360 ||
		it.Len != 156 || it.Views != 666000000 || it.Lede != "An Album" || it.Date != 0 {
		t.Errorf("the result: %+v", it)
	}
}

func TestFindSongsMissingFields(t *testing.T) {
	serveFind(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, tfSongs(tfSong("id", "Only a title", "", "", "", "")))
	}, &songsFind)
	got, err := (&Fetcher{}).Find(context.Background(), "songs", "x")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %+v", got)
	}
	it := got[0]
	if it.Title != "Only a title" || it.By != "" || it.Lede != "" || it.Len != 0 || it.Views != 0 || it.Date != 0 {
		t.Errorf("the result: %+v", it)
	}
}

func TestFindPodcasts(t *testing.T) {
	desc := strings.Repeat("word ", 80)
	seen := make(chan url.Values, 4)
	serveFind(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		seen <- q
		if q.Get("entity") == "podcast" {
			_, _ = io.WriteString(w, tfPodcastResults(map[string]any{
				"collectionName": "A Show", "artistName": "Ann", "feedUrl": "https://feeds.example.com/show",
				"trackViewUrl": "https://podcasts.apple.com/show", "artworkUrl600": "https://example.com/art.jpg",
				"primaryGenreName": "Technology",
			}))
			return
		}
		_, _ = io.WriteString(w, tfPodcastResults(map[string]any{
			"collectionName": "A Show", "trackName": "An Episode", "feedUrl": "https://feeds.example.com/show",
			"trackViewUrl": "https://podcasts.apple.com/episode", "artworkUrl600": "https://example.com/art.jpg",
			"releaseDate": "2026-12-20T10:00:00Z", "episodeUrl": "https://example.com/episode.mp3",
			"trackTimeMillis": 3600000, "description": desc,
		}))
	}, &podcastsFind)
	got, err := (&Fetcher{}).Find(context.Background(), "podcasts", "show")
	if err != nil {
		t.Fatal(err)
	}
	var entities []string
	for i := 0; i < 2; i++ {
		q := <-seen
		if q.Get("term") != "show" || q.Get("media") != "podcast" || q.Get("country") != "IN" || q.Get("limit") != "6" {
			t.Errorf("the request: %v", q)
		}
		entities = append(entities, q.Get("entity"))
	}
	if len(entities) != 2 || !(entities[0] == "podcast" || entities[1] == "podcast") || !(entities[0] == "podcastEpisode" || entities[1] == "podcastEpisode") {
		t.Errorf("entities asked: %v", entities)
	}
	if len(got) != 2 {
		t.Fatalf("got %d results: %+v", len(got), got)
	}
	show, episode := got[0], got[1]
	if show.Kind != "show" || show.Title != "A Show" || show.By != "Ann" || show.Site != "Podcasts" ||
		show.URL != "https://podcasts.apple.com/show" || show.Feed != "https://feeds.example.com/show" ||
		show.Lede != "Technology" || show.Img != "https://example.com/art.jpg" || show.W != 600 || show.H != 600 || show.Date != 0 {
		t.Errorf("the show: %+v", show)
	}
	at := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC).Unix()
	if episode.Kind != "podcast" || episode.Title != "An Episode" || episode.By != "A Show" || episode.Site != "Podcasts" ||
		episode.URL != "https://podcasts.apple.com/episode" || episode.Feed != "https://feeds.example.com/show" ||
		episode.Src != "https://example.com/episode.mp3" || episode.Len != 3600 || episode.Date != at ||
		episode.Lede != Cut(Plain(desc), 300) || episode.Img != "https://example.com/art.jpg" || episode.W != 600 || episode.H != 600 {
		t.Errorf("the episode: %+v", episode)
	}
}

func TestFindPodcastsMissingFields(t *testing.T) {
	serveFind(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("entity") == "podcast" {
			_, _ = io.WriteString(w, tfPodcastResults(map[string]any{
				"collectionName": "Bare Show", "trackViewUrl": "https://podcasts.apple.com/bare",
			}))
			return
		}
		_, _ = io.WriteString(w, tfPodcastResults(map[string]any{
			"trackName": "Bare Episode", "trackViewUrl": "https://podcasts.apple.com/bare-episode",
		}))
	}, &podcastsFind)
	got, err := (&Fetcher{}).Find(context.Background(), "podcasts", "bare")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
	if got[0].By != "" || got[0].Feed != "" || got[0].Lede != "" || got[0].Img != "" || got[0].Date != 0 {
		t.Errorf("the show: %+v", got[0])
	}
	if got[1].By != "" || got[1].Feed != "" || got[1].Lede != "" || got[1].Src != "" || got[1].Len != 0 || got[1].Date != 0 || got[1].Img != "" {
		t.Errorf("the episode: %+v", got[1])
	}
}

func TestFindPodcastsOneRequestFails(t *testing.T) {
	for _, fail := range []string{"podcast", "podcastEpisode"} {
		t.Run(fail+" fails", func(t *testing.T) {
			serveFind(t, func(w http.ResponseWriter, r *http.Request) {
				entity := r.URL.Query().Get("entity")
				if entity == fail {
					w.WriteHeader(http.StatusServiceUnavailable)
					_, _ = io.WriteString(w, "unavailable")
					return
				}
				if entity == "podcast" {
					_, _ = io.WriteString(w, tfPodcastResults(map[string]any{
						"collectionName": "Still Here", "trackViewUrl": "https://podcasts.apple.com/still",
					}))
					return
				}
				_, _ = io.WriteString(w, tfPodcastResults(map[string]any{
					"trackName": "Still Here Episode", "trackViewUrl": "https://podcasts.apple.com/still-ep",
				}))
			}, &podcastsFind)
			got, err := (&Fetcher{}).Find(context.Background(), "podcasts", "still")
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 1 {
				t.Fatalf("got %+v", got)
			}
			if fail == "podcast" && got[0].Kind != "podcast" {
				t.Errorf("kept the wrong result: %+v", got[0])
			}
			if fail == "podcastEpisode" && got[0].Kind != "show" {
				t.Errorf("kept the wrong result: %+v", got[0])
			}
		})
	}
}

func TestFindHackerNews(t *testing.T) {
	serveFind(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("tags") != "story" || q.Get("hitsPerPage") != "12" || q.Get("numericFilters") != "points>20" || q.Get("query") != "go" {
			t.Errorf("the request: %v", q)
		}
		_, _ = io.WriteString(w, tfHN(
			map[string]any{"objectID": "1", "title": "T", "url": "https://www.example.com/a", "author": "a",
				"points": 100, "num_comments": 40, "created_at_i": 1700000000},
			map[string]any{"objectID": "42", "title": "Ask HN", "points": 25, "num_comments": 3, "created_at_i": 1700000001},
		))
	}, &hackerNewsFind)
	got, err := (&Fetcher{}).Find(context.Background(), "hackernews", "go")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
	first := got[0]
	if first.Kind != "article" || first.Title != "T" || first.By != "example.com" || first.Site != "example.com" ||
		first.URL != "https://www.example.com/a" || first.Date != 1700000000 || first.Likes != 100 ||
		first.Lede != "100 points and 40 comments on Hacker News" {
		t.Errorf("the story: %+v", first)
	}
	second := got[1]
	if second.Site != "Hacker News" || second.By != "Hacker News" || second.URL != "https://news.ycombinator.com/item?id=42" ||
		second.Lede != "25 points and 3 comments on Hacker News" || second.Date != 1700000001 {
		t.Errorf("the discussion: %+v", second)
	}
}

func TestFindGitHub(t *testing.T) {
	serveFind(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("per_page") != "12" || q.Get("q") != "go" || r.Header.Get("Accept") != "application/vnd.github+json" {
			t.Errorf("the request: %s %v", r.Header.Get("Accept"), q)
		}
		_, _ = io.WriteString(w, tfGitHub(tfGHItem("a", "b", "D", "Go", 5)))
	}, &githubFind)
	got, err := (&Fetcher{}).Find(context.Background(), "github", "go")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %+v", got)
	}
	it := got[0]
	at := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC).Unix()
	if it.Kind != "article" || it.Title != "a/b: D" || it.By != "a" || it.Site != "GitHub" ||
		it.URL != "https://github.com/a/b" || it.Likes != 5 || it.Lede != "5 stars, Go" || it.Date != at || it.Img != "" {
		t.Errorf("the result: %+v", it)
	}
}

func TestFindGitHubTitleIsCut(t *testing.T) {
	long := strings.Repeat("word ", 60)
	serveFind(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, tfGitHub(tfGHItem("a", "b", long, "", 5)))
	}, &githubFind)
	got, err := (&Fetcher{}).Find(context.Background(), "github", "go")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %+v", got)
	}
	want := Cut("a/b: "+strings.TrimSpace(long), 160)
	if got[0].Title != want || got[0].Lede != "5 stars" {
		t.Errorf("title %q lede %q, want %q and 5 stars", got[0].Title, got[0].Lede, want)
	}
}

func TestFindGitHubMissingFields(t *testing.T) {
	serveFind(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, tfGitHub(map[string]any{"full_name": "a/b", "html_url": "https://github.com/a/b"}))
	}, &githubFind)
	got, err := (&Fetcher{}).Find(context.Background(), "github", "go")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %+v", got)
	}
	it := got[0]
	if it.Title != "a/b" || it.By != "" || it.Lede != "0 stars" || it.Date != 0 || it.Img != "" || it.Likes != 0 {
		t.Errorf("the result: %+v", it)
	}
}

func TestFindWikipedia(t *testing.T) {
	serveFind(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		want := url.Values{
			"action": {"query"}, "format": {"json"}, "generator": {"search"}, "gsrsearch": {"cats"}, "gsrlimit": {"8"},
			"prop": {"extracts|pageimages|info"}, "exintro": {"1"}, "explaintext": {"1"}, "exsentences": {"2"},
			"exlimit": {"8"}, "piprop": {"thumbnail"}, "pithumbsize": {"640"}, "inprop": {"url"},
		}
		for k, v := range want {
			if q.Get(k) != v[0] {
				t.Errorf("%s is %q, want %q", k, q.Get(k), v[0])
			}
		}
		_, _ = io.WriteString(w, tfWikipedia(map[string]any{
			"1": tfWikiPage("Second", 2, "An extract.", "https://en.wikipedia.org/wiki/Second", "https://upload.example/2.jpg", 640, 480),
			"2": tfWikiPage("First", 1, "Another extract.", "https://en.wikipedia.org/wiki/First", "https://upload.example/1.jpg", 320, 240),
		}))
	}, &wikipediaFind)
	got, err := (&Fetcher{}).Find(context.Background(), "wikipedia", "cats")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
	first := got[0]
	if first.Title != "First" || first.Kind != "article" || first.By != "Wikipedia" || first.Site != "Wikipedia" ||
		first.URL != "https://en.wikipedia.org/wiki/First" || first.Lede != "Another extract." ||
		first.Img != "https://upload.example/1.jpg" || first.W != 320 || first.H != 240 {
		t.Errorf("the first result: %+v", first)
	}
	if got[1].Title != "Second" || got[1].W != 640 || got[1].H != 480 {
		t.Errorf("the second result: %+v", got[1])
	}
}

func TestFindWikipediaNoQuery(t *testing.T) {
	tfReply(t, `{}`, &wikipediaFind)
	got, err := (&Fetcher{}).Find(context.Background(), "wikipedia", "nothing")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Errorf("got %+v", got)
	}
}

func TestFindWikipediaMissingFields(t *testing.T) {
	serveFind(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, tfWikipedia(map[string]any{
			"1": map[string]any{"title": "Bare", "fullurl": "https://en.wikipedia.org/wiki/Bare"},
		}))
	}, &wikipediaFind)
	got, err := (&Fetcher{}).Find(context.Background(), "wikipedia", "bare")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Lede != "" || got[0].Img != "" || got[0].W != 0 || got[0].H != 0 {
		t.Errorf("got %+v", got)
	}
}

func TestFindPapers(t *testing.T) {
	published := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	serveFind(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("max_results") != "10" || q.Get("sortBy") != "relevance" || q.Get("search_query") != `all:quantum` {
			t.Errorf("the request: %v", q)
		}
		_, _ = io.WriteString(w, tfAtom(tfEntry(
			"http://arxiv.org/abs/2612.01234v2", "A TITLE\nOVER TWO LINES", "The abstract.", "2026-12-20T10:00:00Z",
			"Ann Example", "Bob Example",
		)))
	}, &papersFind)
	got, err := (&Fetcher{}).Find(context.Background(), "papers", "quantum")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %+v", got)
	}
	it := got[0]
	if it.Kind != "article" || it.Title != "A TITLE OVER TWO LINES" || it.By != "Ann Example and 1 more" ||
		it.Site != "arXiv" || it.URL != "https://arxiv.org/abs/2612.01234" || it.Date != published.Unix() ||
		it.Lede != "The abstract." {
		t.Errorf("the result: %+v", it)
	}
}

func TestFindPapersLongLedeIsCut(t *testing.T) {
	long := strings.Repeat("word ", 60) + "end."
	serveFind(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, tfAtom(tfEntry(
			"http://arxiv.org/abs/2612.01234v1", "A paper", long, "2026-12-20T10:00:00Z", "Ann Example",
		)))
	}, &papersFind)
	got, err := (&Fetcher{}).Find(context.Background(), "papers", "x")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %+v", got)
	}
	if want := Cut(Plain(long), 300); got[0].Lede != want || !strings.HasSuffix(got[0].Lede, "...") {
		t.Errorf("lede %q, want %q", got[0].Lede, want)
	}
}

func TestFindPapersMissingFields(t *testing.T) {
	serveFind(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, tfAtom(tfEntry("http://arxiv.org/abs/2612.01234v1", "Bare paper", "", "")))
	}, &papersFind)
	got, err := (&Fetcher{}).Find(context.Background(), "papers", "bare")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].By != "" || got[0].Lede != "" || got[0].Date != 0 {
		t.Errorf("got %+v", got)
	}
}

func TestFindArchive(t *testing.T) {
	serveFind(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("q") != "(rock) AND mediatype:(movies OR audio OR texts OR software)" ||
			q.Get("rows") != "12" || q.Get("output") != "json" {
			t.Errorf("the request: %v", q)
		}
		fields := q["fl[]"]
		wantFields := []string{"identifier", "title", "creator", "description", "mediatype", "year", "downloads"}
		if !reflect.DeepEqual(fields, wantFields) {
			t.Errorf("fl[] %v, want %v", fields, wantFields)
		}
		if sort := q["sort[]"]; len(sort) != 1 || sort[0] != "downloads desc" {
			t.Errorf("sort[] %v", sort)
		}
		_, _ = io.WriteString(w, tfArchive(map[string]any{
			"identifier": "x_y", "title": "T", "creator": "C", "description": "D",
			"mediatype": "movies", "year": "1924", "downloads": 5,
		}))
	}, &archiveFind)
	got, err := (&Fetcher{}).Find(context.Background(), "archive", "rock")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %+v", got)
	}
	it := got[0]
	if it.Kind != "article" || it.Title != "T" || it.By != "C" || it.Site != "Internet Archive" ||
		it.URL != "https://archive.org/details/x_y" || it.Img != "https://archive.org/services/img/x_y" ||
		it.Likes != 5 || it.Lede != "Film, 1924. D" || it.Date != 0 {
		t.Errorf("the result: %+v", it)
	}
}

func TestFindArchiveListsAndTypes(t *testing.T) {
	cases := []struct {
		name  string
		doc   map[string]any
		by    string
		lede  string
		title string
	}{
		{"lists and number year", map[string]any{
			"identifier": "x", "title": []string{"A", "Title"}, "creator": []string{"Ann", "Bob"},
			"description": []string{"One.", "Two."}, "mediatype": "audio", "year": 1924, "downloads": 7,
		}, "Ann, Bob", "Sound, 1924. One., Two.", "A, Title"},
		{"no creator or year", map[string]any{
			"identifier": "y", "title": "Bare", "mediatype": "texts",
		}, "Internet Archive", "Text", "Bare"},
		{"software", map[string]any{
			"identifier": "z", "title": "Tool", "mediatype": "software",
		}, "Internet Archive", "Program", "Tool"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			serveFind(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, tfArchive(c.doc))
			}, &archiveFind)
			got, err := (&Fetcher{}).Find(context.Background(), "archive", "x")
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 1 {
				t.Fatalf("got %+v", got)
			}
			if got[0].By != c.by || got[0].Lede != c.lede || got[0].Title != c.title {
				t.Errorf("got by %q lede %q title %q", got[0].By, got[0].Lede, got[0].Title)
			}
		})
	}
}

func TestFindArchiveEmptyDescriptionAndYear(t *testing.T) {
	serveFind(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, tfArchive(map[string]any{
			"identifier": "x", "title": "T", "mediatype": "movies", "year": "1924",
		}))
	}, &archiveFind)
	got, err := (&Fetcher{}).Find(context.Background(), "archive", "x")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].By != "Internet Archive" || got[0].Lede != "Film, 1924" {
		t.Errorf("got %+v", got)
	}
}

func TestFindPictures(t *testing.T) {
	at := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	serveFind(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		want := url.Values{
			"action": {"query"}, "format": {"json"}, "generator": {"search"},
			"gsrsearch": {"filetype:bitmap sunset"}, "gsrnamespace": {"6"}, "gsrlimit": {"12"},
			"prop": {"imageinfo"}, "iiprop": {"url|size|mime|extmetadata|timestamp"}, "iiurlwidth": {"1280"},
		}
		for k, v := range want {
			if q.Get(k) != v[0] {
				t.Errorf("%s is %q, want %q", k, q.Get(k), v[0])
			}
		}
		_, _ = io.WriteString(w, tfCommons(map[string]any{
			"1": tfCommonsPage("File:Second.jpg", 2, "https://upload.example/2.jpg", "https://commons.wikimedia.org/wiki/File:Second.jpg", "image/jpeg", 1280, 720, "2026-12-20T10:00:00Z", "CC BY-SA 4.0", "Bob", "Second picture."),
			"2": tfCommonsPage("File:Sunset.jpg", 1, "https://upload.example/1.jpg", "https://commons.wikimedia.org/wiki/File:Sunset.jpg", "image/jpeg", 1600, 900, "2026-12-20T10:00:00Z", "CC BY-SA 4.0", "Ann Example", "A sunset over the sea."),
		}))
	}, &commonsAPI)
	got, err := (&Fetcher{}).Find(context.Background(), "pictures", "sunset")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
	it := got[0]
	if it.Kind != "picture" || it.Title != "Sunset" || it.By != "Ann Example" || it.Site != "Wikimedia Commons" ||
		it.URL != "https://commons.wikimedia.org/wiki/File:Sunset.jpg" || it.Date != at.Unix() ||
		it.Body != "A sunset over the sea." || it.Lede != "A sunset over the sea." ||
		it.Img != "https://upload.example/1.jpg" || it.W != 1600 || it.H != 900 ||
		it.Credit != "Ann Example, CC BY-SA 4.0, from Wikimedia Commons" {
		t.Errorf("the result: %+v", it)
	}
	if got[1].Title != "Second" || got[1].W != 1280 || got[1].H != 720 {
		t.Errorf("the second result: %+v", got[1])
	}
}

func TestFindPicturesMissingFields(t *testing.T) {
	serveFind(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, tfCommons(map[string]any{
			"1": tfCommonsPage("File:Bare.jpg", 1, "", "https://commons.wikimedia.org/wiki/File:Bare.jpg", "image/jpeg", 1000, 500, "2026-12-20T10:00:00Z", "CC0", "", ""),
		}))
	}, &commonsAPI)
	got, err := (&Fetcher{}).Find(context.Background(), "pictures", "bare")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %+v", got)
	}
	it := got[0]
	if it.Title != "Bare" || it.By != "Unknown" || it.Lede != "" || it.Body != "" || it.Img != "" ||
		it.Credit != "Unknown, CC0, from Wikimedia Commons" {
		t.Errorf("the result: %+v", it)
	}
}

func TestFindReadCommonsStillWorks(t *testing.T) {
	serveFind(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("generator") != "categorymembers" || r.URL.Query().Get("gcmtitle") != "Category:Cats" {
			t.Errorf("the request: %v", r.URL.Query())
		}
		_, _ = io.WriteString(w, tfCommons(map[string]any{
			"1": tfCommonsPage("File:Cat.jpg", 1, "https://upload.example/cat.jpg", "https://commons.wikimedia.org/wiki/File:Cat.jpg", "image/jpeg", 1200, 800, "2026-12-20T10:00:00Z", "CC BY-SA 4.0", "Ann", "A cat."),
		}))
	}, &commonsAPI)
	items, err := readCommons(context.Background(), &Fetcher{}, &store.Source{URL: "commons:Cats"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Title != "Cat" || items[0].Credit != "Ann, CC BY-SA 4.0, from Wikimedia Commons" {
		t.Errorf("got %+v", items)
	}
}

type tfCase struct {
	id     string
	addr   *string
	empty  string
	broken string
}

func tfCases() []tfCase {
	return []tfCase{
		{"youtube", &youtubeFind, `{}`, `{`},
		{"songs", &songsFind, `{}`, `not json`},
		{"podcasts", &podcastsFind, `{"results":[]}`, `{`},
		{"hackernews", &hackerNewsFind, `{"hits":[]}`, `{`},
		{"github", &githubFind, `{"items":[]}`, `{`},
		{"wikipedia", &wikipediaFind, `{}`, `{`},
		{"papers", &papersFind, tfAtom(), `<feed`},
		{"archive", &archiveFind, `{"response":{"docs":[]}}`, `{`},
		{"pictures", &commonsAPI, `{"query":{"pages":{}}}`, `{`},
	}
}

func TestFindEmptyAnswers(t *testing.T) {
	for _, c := range tfCases() {
		t.Run(c.id, func(t *testing.T) {
			tfReply(t, c.empty, c.addr)
			got, err := (&Fetcher{}).Find(context.Background(), c.id, "go")
			if err != nil {
				t.Fatal(err)
			}
			if got == nil || len(got) != 0 {
				t.Errorf("got %#v, want an empty list", got)
			}
		})
	}
}

func TestFindBrokenAnswers(t *testing.T) {
	for _, c := range tfCases() {
		t.Run(c.id, func(t *testing.T) {
			tfReply(t, c.broken, c.addr)
			if _, err := (&Fetcher{}).Find(context.Background(), c.id, "go"); err == nil {
				t.Error("broken answer should fail")
			}
		})
	}
}

func TestFind503(t *testing.T) {
	for _, c := range tfCases() {
		t.Run(c.id, func(t *testing.T) {
			serveFind(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = io.WriteString(w, "unavailable")
			}, c.addr)
			if _, err := (&Fetcher{}).Find(context.Background(), c.id, "go"); err == nil || !strings.Contains(err.Error(), "503") {
				t.Errorf("it said %v, want 503", err)
			}
		})
	}
}

func TestFindSlowServerCancelled(t *testing.T) {
	for _, c := range tfCases() {
		t.Run(c.id, func(t *testing.T) {
			serveFind(t, func(w http.ResponseWriter, r *http.Request) {
				select {
				case <-r.Context().Done():
				case <-time.After(200 * time.Millisecond):
				}
			}, c.addr)
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
			defer cancel()
			start := time.Now()
			if _, err := (&Fetcher{}).Find(ctx, c.id, "go"); err == nil {
				t.Error("a cancelled search should fail")
			}
			if time.Since(start) > time.Second {
				t.Errorf("took %v", time.Since(start))
			}
		})
	}
}

func tfArchiveSanitize(q string) string {
	var b strings.Builder
	for _, r := range q {
		if unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsDigit(r) || r == ' ' {
			b.WriteRune(r)
		} else {
			b.WriteRune(' ')
		}
	}
	return b.String()
}

func TestFindQueryArrivesIntact(t *testing.T) {
	q := `"rock & roll" हिंदी`
	padded := "  " + q + "  "
	ctx := context.Background()
	f := &Fetcher{}

	t.Run("youtube", func(t *testing.T) {
		serveFind(t, func(w http.ResponseWriter, r *http.Request) {
			var in struct {
				Query string `json:"query"`
			}
			_ = json.NewDecoder(r.Body).Decode(&in)
			if in.Query != q {
				t.Errorf("query is %q, want %q", in.Query, q)
			}
			_, _ = io.WriteString(w, `{}`)
		}, &youtubeFind)
		if _, err := f.Find(ctx, "youtube", padded); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("songs", func(t *testing.T) {
		serveFind(t, func(w http.ResponseWriter, r *http.Request) {
			var in struct {
				Query string `json:"query"`
			}
			_ = json.NewDecoder(r.Body).Decode(&in)
			if in.Query != q {
				t.Errorf("query is %q, want %q", in.Query, q)
			}
			_, _ = io.WriteString(w, `{}`)
		}, &songsFind)
		if _, err := f.Find(ctx, "songs", padded); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("podcasts", func(t *testing.T) {
		seen := make(chan string, 4)
		serveFind(t, func(w http.ResponseWriter, r *http.Request) {
			seen <- r.URL.Query().Get("term")
			_, _ = io.WriteString(w, `{"results":[]}`)
		}, &podcastsFind)
		if _, err := f.Find(ctx, "podcasts", padded); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 2; i++ {
			if got := <-seen; got != q {
				t.Errorf("term is %q, want %q", got, q)
			}
		}
	})

	t.Run("hackernews", func(t *testing.T) {
		serveFind(t, func(w http.ResponseWriter, r *http.Request) {
			if got := r.URL.Query().Get("query"); got != q {
				t.Errorf("query is %q, want %q", got, q)
			}
			_, _ = io.WriteString(w, `{"hits":[]}`)
		}, &hackerNewsFind)
		if _, err := f.Find(ctx, "hackernews", padded); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("github", func(t *testing.T) {
		serveFind(t, func(w http.ResponseWriter, r *http.Request) {
			if got := r.URL.Query().Get("q"); got != q {
				t.Errorf("q is %q, want %q", got, q)
			}
			_, _ = io.WriteString(w, `{"items":[]}`)
		}, &githubFind)
		if _, err := f.Find(ctx, "github", padded); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("wikipedia", func(t *testing.T) {
		serveFind(t, func(w http.ResponseWriter, r *http.Request) {
			if got := r.URL.Query().Get("gsrsearch"); got != q {
				t.Errorf("gsrsearch is %q, want %q", got, q)
			}
			_, _ = io.WriteString(w, `{}`)
		}, &wikipediaFind)
		if _, err := f.Find(ctx, "wikipedia", padded); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("papers", func(t *testing.T) {
		serveFind(t, func(w http.ResponseWriter, r *http.Request) {
			got := r.URL.Query().Get("search_query")
			if !strings.HasPrefix(got, "all:") || strings.ContainsAny(got, "\"&#+()") {
				t.Errorf("search_query is %q, want only words", got)
			}
			_, _ = io.WriteString(w, tfAtom())
		}, &papersFind)
		if _, err := f.Find(ctx, "papers", padded); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("archive", func(t *testing.T) {
		serveFind(t, func(w http.ResponseWriter, r *http.Request) {
			want := "(" + tfArchiveSanitize(q) + ") AND mediatype:(movies OR audio OR texts OR software)"
			got := r.URL.Query().Get("q")
			if got != want {
				t.Errorf("q is %q, want %q", got, want)
			}
			if !strings.Contains(got, "हिंदी") {
				t.Errorf("Hindi was lost: %q", got)
			}
			_, _ = io.WriteString(w, `{"response":{"docs":[]}}`)
		}, &archiveFind)
		if _, err := f.Find(ctx, "archive", padded); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("pictures", func(t *testing.T) {
		serveFind(t, func(w http.ResponseWriter, r *http.Request) {
			if got := r.URL.Query().Get("gsrsearch"); got != "filetype:bitmap "+q {
				t.Errorf("gsrsearch is %q", got)
			}
			_, _ = io.WriteString(w, `{"query":{"pages":{}}}`)
		}, &commonsAPI)
		if _, err := f.Find(ctx, "pictures", padded); err != nil {
			t.Fatal(err)
		}
	})
}

func TestFindMoreThanTwelve(t *testing.T) {
	yt := make([]map[string]any, 0, 15)
	so := make([]map[string]any, 0, 15)
	hn := make([]map[string]any, 0, 15)
	gh := make([]map[string]any, 0, 15)
	wk := map[string]any{}
	var entries []string
	var docs []map[string]any
	com := map[string]any{}
	for i := 1; i <= 15; i++ {
		yt = append(yt, tfVideo(fmt.Sprintf("v%d", i), fmt.Sprintf("V%d", i), "1:00", "1 view", "1 day ago", "c", "s"))
		so = append(so, tfSong(fmt.Sprintf("s%d", i), fmt.Sprintf("S%d", i), "a", "", "1:00", "1 play"))
		hn = append(hn, map[string]any{"objectID": fmt.Sprint(i), "title": fmt.Sprintf("H%d", i), "url": "https://example.com/x"})
		gh = append(gh, tfGHItem("a", fmt.Sprintf("r%d", i), "", "", int64(i)))
		wk[fmt.Sprint(i)] = tfWikiPage(fmt.Sprintf("W%d", i), i, "E", "https://en.wikipedia.org/wiki/W", "", 0, 0)
		entries = append(entries, tfEntry(fmt.Sprintf("http://arxiv.org/abs/2612.%05d", i), fmt.Sprintf("P%d", i), "", ""))
		docs = append(docs, map[string]any{"identifier": fmt.Sprint(i), "title": fmt.Sprintf("A%d", i)})
		com[fmt.Sprint(i)] = tfCommonsPage(fmt.Sprintf("File:X%d.jpg", i), i, "", "https://commons.wikimedia.org/wiki/File:X", "image/jpeg", 1000, 500, "2026-12-20T10:00:00Z", "CC0", "A", "")
	}
	podcastShows := func() []map[string]any {
		var out []map[string]any
		for i := 1; i <= 10; i++ {
			out = append(out, map[string]any{"collectionName": fmt.Sprintf("S%d", i), "trackViewUrl": "https://podcasts.apple.com/x"})
		}
		return out
	}
	podcastEpisodes := func() []map[string]any {
		var out []map[string]any
		for i := 1; i <= 10; i++ {
			out = append(out, map[string]any{"trackName": fmt.Sprintf("E%d", i), "trackViewUrl": "https://podcasts.apple.com/x"})
		}
		return out
	}
	cases := []struct {
		id       string
		addr     *string
		response func(*http.Request) string
		first    string
		last     string
	}{
		{"youtube", &youtubeFind, func(*http.Request) string { return tfYouTube(yt...) }, "V1", "V12"},
		{"songs", &songsFind, func(*http.Request) string { return tfSongs(so...) }, "S1", "S12"},
		{"podcasts", &podcastsFind, func(r *http.Request) string {
			if r.URL.Query().Get("entity") == "podcast" {
				return tfPodcastResults(podcastShows()...)
			}
			return tfPodcastResults(podcastEpisodes()...)
		}, "S1", "E2"},
		{"hackernews", &hackerNewsFind, func(*http.Request) string { return tfHN(hn...) }, "H1", "H12"},
		{"github", &githubFind, func(*http.Request) string { return tfGitHub(gh...) }, "a/r1", "a/r12"},
		{"wikipedia", &wikipediaFind, func(*http.Request) string { return tfWikipedia(wk) }, "W1", "W12"},
		{"papers", &papersFind, func(*http.Request) string { return tfAtom(entries...) }, "P1", "P12"},
		{"archive", &archiveFind, func(*http.Request) string { return tfArchive(docs...) }, "A1", "A12"},
		{"pictures", &commonsAPI, func(*http.Request) string { return tfCommons(com) }, "X1", "X12"},
	}
	for _, c := range cases {
		t.Run(c.id, func(t *testing.T) {
			serveFind(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, c.response(r))
			}, c.addr)
			got, err := (&Fetcher{}).Find(context.Background(), c.id, "go")
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 12 {
				t.Fatalf("got %d results", len(got))
			}
			if got[0].Title != c.first || got[11].Title != c.last {
				t.Errorf("titles run %q to %q, want %q to %q", got[0].Title, got[11].Title, c.first, c.last)
			}
		})
	}
}

func TestFindLeavesOutInsecureAddresses(t *testing.T) {
	cases := []struct {
		id   string
		addr *string
		body func() string
	}{
		{"podcasts", &podcastsFind, func() string {
			return tfPodcastResults(map[string]any{"collectionName": "Show", "trackViewUrl": "http://podcasts.apple.com/show"})
		}},
		{"hackernews", &hackerNewsFind, func() string {
			return tfHN(map[string]any{"objectID": "1", "title": "T", "url": "http://example.com/a"})
		}},
		{"github", &githubFind, func() string {
			return tfGitHub(tfGHItem("a", "b", "D", "Go", 5, func(m map[string]any) { m["html_url"] = "http://github.com/a/b" }))
		}},
		{"wikipedia", &wikipediaFind, func() string {
			return tfWikipedia(map[string]any{"1": tfWikiPage("T", 1, "E", "http://en.wikipedia.org/wiki/T", "", 0, 0)})
		}},
		{"pictures", &commonsAPI, func() string {
			return tfCommons(map[string]any{"1": tfCommonsPage("File:T.jpg", 1, "", "http://commons.wikimedia.org/wiki/File:T.jpg", "image/jpeg", 1000, 500, "2026-12-20T10:00:00Z", "CC0", "A", "D")})
		}},
	}
	for _, c := range cases {
		t.Run(c.id, func(t *testing.T) {
			body := c.body()
			serveFind(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, body)
			}, c.addr)
			got, err := (&Fetcher{}).Find(context.Background(), c.id, "x")
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 0 {
				t.Errorf("kept %+v", got)
			}
		})
	}
}

func TestFindLeavesOutEmptyTitles(t *testing.T) {
	cases := []struct {
		id   string
		addr *string
		body func() string
	}{
		{"youtube", &youtubeFind, func() string {
			return tfYouTube(tfVideo("v", "", "1:00", "1 view", "1 day ago", "c", "s"))
		}},
		{"songs", &songsFind, func() string { return tfSongs(tfSong("s", "", "a", "", "1:00", "1 play")) }},
		{"podcasts", &podcastsFind, func() string {
			return tfPodcastResults(map[string]any{"collectionName": "", "trackViewUrl": "https://podcasts.apple.com/x"})
		}},
		{"hackernews", &hackerNewsFind, func() string {
			return tfHN(map[string]any{"objectID": "1", "title": "", "url": "https://example.com/a"})
		}},
		{"github", &githubFind, func() string {
			return tfGitHub(tfGHItem("a", "b", "", "", 5, func(m map[string]any) { m["full_name"] = "" }))
		}},
		{"wikipedia", &wikipediaFind, func() string {
			return tfWikipedia(map[string]any{"1": tfWikiPage("", 1, "E", "https://en.wikipedia.org/wiki/T", "", 0, 0)})
		}},
		{"papers", &papersFind, func() string {
			return tfAtom(tfEntry("http://arxiv.org/abs/2612.01234v1", "", "E", "2026-12-20T10:00:00Z"))
		}},
		{"archive", &archiveFind, func() string {
			return tfArchive(map[string]any{"identifier": "x", "title": ""})
		}},
		{"pictures", &commonsAPI, func() string {
			return tfCommons(map[string]any{"1": tfCommonsPage("File:", 1, "", "https://commons.wikimedia.org/wiki/File:", "image/jpeg", 1000, 500, "2026-12-20T10:00:00Z", "CC0", "A", "D")})
		}},
	}
	for _, c := range cases {
		t.Run(c.id, func(t *testing.T) {
			body := c.body()
			serveFind(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, body)
			}, c.addr)
			got, err := (&Fetcher{}).Find(context.Background(), c.id, "x")
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 0 {
				t.Errorf("kept %+v", got)
			}
		})
	}
}
