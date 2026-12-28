package fetch

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/mmcdole/gofeed"

	"github.com/NandishwarSingh/nexus/hub/internal/safehttp"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

// Found is one search result, with the feed to follow when it is a show.
type Found struct {
	store.Item
	Feed string
}

type Place struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

var Places = []Place{
	{"youtube", "YouTube"}, {"songs", "Songs"}, {"podcasts", "Podcasts"}, {"hackernews", "Hacker News"},
	{"github", "GitHub"}, {"wikipedia", "Wikipedia"}, {"papers", "Papers"}, {"archive", "Internet Archive"}, {"pictures", "Pictures"},
}

var (
	youtubeFind    = "https://www.youtube.com/youtubei/v1/search"
	songsFind      = "https://music.youtube.com/youtubei/v1/search"
	podcastsFind   = "https://itunes.apple.com/search"
	hackerNewsFind = "https://hn.algolia.com/api/v1/search"
	githubFind     = "https://api.github.com/search/repositories"
	wikipediaFind  = "https://en.wikipedia.org/w/api.php"
	papersFind     = "https://export.arxiv.org/api/query"
	archiveFind    = "https://archive.org/advancedsearch.php"
)

const (
	findTimeout = 9 * time.Second
	findMost    = 12
)

type finder func(ctx context.Context, q string) ([]Found, error)

var finders = map[string]finder{
	"youtube": findYouTube, "songs": findSongs, "podcasts": findPodcasts, "hackernews": findHackerNews,
	"github": findGitHub, "wikipedia": findWikipedia, "papers": findPapers, "archive": findArchive, "pictures": findPictures,
}

// Find asks one place for something, giving the results in the place's own order.
func (f *Fetcher) Find(ctx context.Context, place, q string) ([]Found, error) {
	find, ok := finders[place]
	if !ok {
		return nil, fmt.Errorf("no place called %q: %w", place, os.ErrNotExist)
	}
	q = strings.TrimSpace(q)
	if q == "" {
		return nil, errors.New("a search needs some words")
	}
	if utf8.RuneCountInString(q) > 200 {
		return nil, errors.New("that search is too long")
	}
	ctx, cancel := context.WithTimeout(ctx, findTimeout)
	defer cancel()
	found, err := find(ctx, q)
	if err != nil {
		return nil, err
	}
	return tidyFound(found), nil
}

// tidyFound keeps only results that can be shown and shortens titles to one line.
func tidyFound(found []Found) []Found {
	out := make([]Found, 0, min(len(found), findMost))
	for _, f := range found {
		f.Title = strings.Join(strings.Fields(f.Title), " ")
		u, err := url.Parse(f.URL)
		if f.Title == "" || err != nil || !strings.EqualFold(u.Scheme, "https") || u.Host == "" {
			continue
		}
		out = append(out, f)
		if len(out) == findMost {
			break
		}
	}
	return out
}

func findGetJSON(ctx context.Context, u string, accept string, v any) error {
	b, _, err := safehttp.Get(ctx, u, 8<<20, map[string]string{"Accept": accept})
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func findPostJSON(ctx context.Context, u string, body any, v any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, _, err := safehttp.Do(req, 8<<20, map[string]string{"Accept": "application/json"})
	if err != nil {
		return err
	}
	return json.Unmarshal(res, v)
}

type textRuns struct {
	SimpleText string `json:"simpleText"`
	Runs       []struct {
		Text string `json:"text"`
	} `json:"runs"`
}

func (t textRuns) text() string {
	if len(t.Runs) == 0 {
		return t.SimpleText
	}
	var b strings.Builder
	for _, r := range t.Runs {
		b.WriteString(r.Text)
	}
	return b.String()
}

var findAgo = regexp.MustCompile(`(\d+)\s+(second|minute|hour|day|week|month|year)s?\s+ago`)

// findWhen turns phrases like "5 years ago" or "Streamed 2 days ago" into a date.
func findWhen(s string) int64 {
	m := findAgo.FindStringSubmatch(strings.ToLower(s))
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	now := time.Now()
	var at time.Time
	switch m[2] {
	case "second":
		at = now.Add(-time.Duration(n) * time.Second)
	case "minute":
		at = now.Add(-time.Duration(n) * time.Minute)
	case "hour":
		at = now.Add(-time.Duration(n) * time.Hour)
	case "day":
		at = now.AddDate(0, 0, -n)
	case "week":
		at = now.AddDate(0, 0, -7*n)
	case "month":
		at = now.AddDate(0, -n, 0)
	case "year":
		at = now.AddDate(-n, 0, 0)
	}
	return at.Unix()
}

var findAmount = regexp.MustCompile(`(?i)(\d[\d,]*(?:\.\d+)?)\s*([kmb])?`)

// findCount reads counts like "501,167 views" or "666M plays".
func findCount(s string) int64 {
	m := findAmount.FindStringSubmatch(s)
	if m == nil {
		return 0
	}
	n, err := strconv.ParseFloat(strings.ReplaceAll(m[1], ",", ""), 64)
	if err != nil {
		return 0
	}
	switch strings.ToLower(m[2]) {
	case "k":
		n *= 1e3
	case "m":
		n *= 1e6
	case "b":
		n *= 1e9
	}
	return int64(n)
}

func wantYouTube(ctx context.Context, base, clientName, clientVersion, params, q string, v any) error {
	body := struct {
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
	}{Query: q, Params: params}
	body.Context.Client.ClientName = clientName
	body.Context.Client.ClientVersion = clientVersion
	body.Context.Client.HL = "en"
	body.Context.Client.GL = "IN"
	u := base + "?" + url.Values{"prettyPrint": {"false"}}.Encode()
	return findPostJSON(ctx, u, body, v)
}

type youtubeVideo struct {
	VideoID    string   `json:"videoId"`
	Title      textRuns `json:"title"`
	LengthText textRuns `json:"lengthText"`
	ViewCount  textRuns `json:"viewCountText"`
	Published  textRuns `json:"publishedTimeText"`
	Owner      textRuns `json:"ownerText"`
	Snippets   []struct {
		SnippetText textRuns `json:"snippetText"`
	} `json:"detailedMetadataSnippets"`
}

func findYouTube(ctx context.Context, q string) ([]Found, error) {
	var r struct {
		Contents struct {
			TwoColumnSearchResultsRenderer struct {
				PrimaryContents struct {
					SectionListRenderer struct {
						Contents []struct {
							ItemSectionRenderer struct {
								Contents []struct {
									VideoRenderer *youtubeVideo `json:"videoRenderer"`
								} `json:"contents"`
							} `json:"itemSectionRenderer"`
						} `json:"contents"`
					} `json:"sectionListRenderer"`
				} `json:"primaryContents"`
			} `json:"twoColumnSearchResultsRenderer"`
		} `json:"contents"`
	}
	if err := wantYouTube(ctx, youtubeFind, "WEB", "2.20261201.00.00", "EgIQAQ==", q, &r); err != nil {
		return nil, fmt.Errorf("YouTube: %w", err)
	}
	var out []Found
	for _, section := range r.Contents.TwoColumnSearchResultsRenderer.PrimaryContents.SectionListRenderer.Contents {
		for _, item := range section.ItemSectionRenderer.Contents {
			v := item.VideoRenderer
			if v == nil || v.VideoID == "" || v.LengthText.text() == "" {
				continue
			}
			lede := ""
			if len(v.Snippets) > 0 {
				lede = v.Snippets[0].SnippetText.text()
			}
			out = append(out, Found{Item: store.Item{
				Kind: "video", Title: v.Title.text(), By: v.Owner.text(), Site: "YouTube",
				URL: "https://youtube.com/watch?v=" + v.VideoID, YT: v.VideoID,
				Img: "https://i.ytimg.com/vi/" + v.VideoID + "/hqdefault.jpg", W: 480, H: 360,
				Len: seconds(v.LengthText.text()), Views: findCount(v.ViewCount.text()),
				Date: findWhen(v.Published.text()), Lede: lede,
			}})
		}
	}
	return out, nil
}

type songItem struct {
	FlexColumns []struct {
		Column struct {
			Text textRuns `json:"text"`
		} `json:"musicResponsiveListItemFlexColumnRenderer"`
	} `json:"flexColumns"`
	PlaylistItemData struct {
		VideoID string `json:"videoId"`
	} `json:"playlistItemData"`
}

var songLength = regexp.MustCompile(`^\d+(?::\d+){1,2}$`)

func findSongs(ctx context.Context, q string) ([]Found, error) {
	var r struct {
		Contents struct {
			TabbedSearchResultsRenderer struct {
				Tabs []struct {
					TabRenderer struct {
						Content struct {
							SectionListRenderer struct {
								Contents []struct {
									MusicShelfRenderer struct {
										Contents []struct {
											Item *songItem `json:"musicResponsiveListItemRenderer"`
										} `json:"contents"`
									} `json:"musicShelfRenderer"`
								} `json:"contents"`
							} `json:"sectionListRenderer"`
						} `json:"content"`
					} `json:"tabRenderer"`
				} `json:"tabs"`
			} `json:"tabbedSearchResultsRenderer"`
		} `json:"contents"`
	}
	if err := wantYouTube(ctx, songsFind, "WEB_REMIX", "1.20261201.01.00", "EgWKAQIIAWoKEAkQBRAKEAMQBA==", q, &r); err != nil {
		return nil, fmt.Errorf("Songs: %w", err)
	}
	tabs := r.Contents.TabbedSearchResultsRenderer.Tabs
	if len(tabs) == 0 {
		return nil, nil
	}
	var out []Found
	for _, section := range tabs[0].TabRenderer.Content.SectionListRenderer.Contents {
		for _, entry := range section.MusicShelfRenderer.Contents {
			m := entry.Item
			if m == nil || m.PlaylistItemData.VideoID == "" {
				continue
			}
			title, by, album, length := "", "", "", 0
			if len(m.FlexColumns) > 0 {
				title = m.FlexColumns[0].Column.Text.text()
			}
			if len(m.FlexColumns) > 1 {
				var parts []string
				for _, p := range strings.Split(m.FlexColumns[1].Column.Text.text(), "•") {
					if p = strings.TrimSpace(p); p != "" {
						parts = append(parts, p)
					}
				}
				if len(parts) > 0 {
					by = parts[0]
				}
				for _, p := range parts[min(1, len(parts)):] {
					if songLength.MatchString(p) {
						length = seconds(p)
					} else if album == "" {
						album = p
					}
				}
			}
			views := int64(0)
			if len(m.FlexColumns) > 2 {
				views = findCount(m.FlexColumns[2].Column.Text.text())
			}
			id := m.PlaylistItemData.VideoID
			out = append(out, Found{Item: store.Item{
				Kind: "song", Title: title, By: by, Site: "YouTube",
				URL: "https://youtube.com/watch?v=" + id, YT: id,
				Img: "https://i.ytimg.com/vi/" + id + "/hqdefault.jpg", W: 480, H: 360,
				Len: length, Views: views, Lede: album,
			}})
		}
	}
	return out, nil
}

type podcastItem struct {
	CollectionName  string `json:"collectionName"`
	TrackName       string `json:"trackName"`
	ArtistName      string `json:"artistName"`
	FeedURL         string `json:"feedUrl"`
	TrackViewURL    string `json:"trackViewUrl"`
	ArtworkURL      string `json:"artworkUrl600"`
	Genre           string `json:"primaryGenreName"`
	ReleaseDate     string `json:"releaseDate"`
	EpisodeURL      string `json:"episodeUrl"`
	TrackTimeMillis int64  `json:"trackTimeMillis"`
	Description     string `json:"description"`
}

func findPodcasts(ctx context.Context, q string) ([]Found, error) {
	entities := []string{"podcast", "podcastEpisode"}
	got := make([]struct {
		list []Found
		err  error
	}, len(entities))
	var wg sync.WaitGroup
	for i, entity := range entities {
		wg.Add(1)
		go func(i int, entity string) {
			defer wg.Done()
			u := podcastsFind + "?" + url.Values{
				"term": {q}, "media": {"podcast"}, "country": {"IN"}, "limit": {"6"}, "entity": {entity},
			}.Encode()
			var r struct {
				Results []podcastItem `json:"results"`
			}
			if err := findGetJSON(ctx, u, "application/json", &r); err != nil {
				got[i].err = err
				return
			}
			for _, p := range r.Results {
				it := store.Item{Site: "Podcasts", Img: p.ArtworkURL, W: 600, H: 600}
				if entity == "podcast" {
					it.Kind, it.Title, it.By, it.Lede = "show", p.CollectionName, p.ArtistName, p.Genre
					it.URL = p.TrackViewURL
				} else {
					it.Kind, it.Title, it.By = "podcast", p.TrackName, p.CollectionName
					it.Src, it.Len = p.EpisodeURL, int(p.TrackTimeMillis/1000)
					it.URL = p.TrackViewURL
					it.Lede = Cut(Plain(p.Description), 300)
					if at, err := time.Parse(time.RFC3339, p.ReleaseDate); err == nil {
						it.Date = at.Unix()
					}
				}
				got[i].list = append(got[i].list, Found{Item: it, Feed: p.FeedURL})
			}
		}(i, entity)
	}
	wg.Wait()
	if got[0].err != nil && got[1].err != nil {
		return nil, fmt.Errorf("Podcasts: %w", got[0].err)
	}
	var out []Found
	if got[0].err == nil {
		out = append(out, got[0].list...)
	}
	if got[1].err == nil {
		out = append(out, got[1].list...)
	}
	return out, nil
}

type hackerNewsHit struct {
	ObjectID string `json:"objectID"`
	Title    string `json:"title"`
	URL      string `json:"url"`
	Points   int64  `json:"points"`
	Comments int    `json:"num_comments"`
	At       int64  `json:"created_at_i"`
}

func findHackerNews(ctx context.Context, q string) ([]Found, error) {
	u := hackerNewsFind + "?" + url.Values{
		"tags": {"story"}, "hitsPerPage": {"12"}, "numericFilters": {"points>20"}, "query": {q},
	}.Encode()
	var r struct {
		Hits []hackerNewsHit `json:"hits"`
	}
	if err := findGetJSON(ctx, u, "application/json", &r); err != nil {
		return nil, fmt.Errorf("Hacker News: %w", err)
	}
	var out []Found
	for _, h := range r.Hits {
		link, site, by := "", "Hacker News", "Hacker News"
		if h.URL != "" {
			link, by = h.URL, h.URL
			if p, err := url.Parse(h.URL); err == nil {
				site = strings.TrimPrefix(p.Host, "www.")
				by = site
			}
		} else {
			if h.ObjectID == "" {
				continue
			}
			link = "https://news.ycombinator.com/item?" + url.Values{"id": {h.ObjectID}}.Encode()
		}
		out = append(out, Found{Item: store.Item{
			Kind: "article", Title: h.Title, By: by, Site: site, URL: link,
			Date: h.At, Likes: h.Points,
			Lede: fmt.Sprintf("%d points and %d comments on Hacker News", h.Points, h.Comments),
		}})
	}
	return out, nil
}

type githubItem struct {
	FullName    string `json:"full_name"`
	Description string `json:"description"`
	HTMLURL     string `json:"html_url"`
	Stars       int64  `json:"stargazers_count"`
	Language    string `json:"language"`
	PushedAt    string `json:"pushed_at"`
	Owner       struct {
		Login string `json:"login"`
	} `json:"owner"`
}

func findGitHub(ctx context.Context, q string) ([]Found, error) {
	u := githubFind + "?" + url.Values{"per_page": {"12"}, "q": {q}}.Encode()
	var r struct {
		Items []githubItem `json:"items"`
	}
	if err := findGetJSON(ctx, u, "application/vnd.github+json", &r); err != nil {
		return nil, fmt.Errorf("GitHub: %w", err)
	}
	var out []Found
	for _, g := range r.Items {
		title := g.FullName
		if desc := strings.Join(strings.Fields(g.Description), " "); desc != "" {
			if title != "" {
				title += ": " + desc
			} else {
				title = desc
			}
		}
		lede := fmt.Sprintf("%d stars", g.Stars)
		if g.Language != "" {
			lede += ", " + g.Language
		}
		date := int64(0)
		if at, err := time.Parse(time.RFC3339, g.PushedAt); err == nil {
			date = at.Unix()
		}
		out = append(out, Found{Item: store.Item{
			Kind: "article", Title: Cut(title, 160), By: g.Owner.Login, Site: "GitHub",
			URL: g.HTMLURL, Likes: g.Stars, Lede: lede, Date: date,
		}})
	}
	return out, nil
}

type wikiPage struct {
	Title     string `json:"title"`
	Index     int    `json:"index"`
	Extract   string `json:"extract"`
	FullURL   string `json:"fullurl"`
	Thumbnail *struct {
		Source string `json:"source"`
		Width  int    `json:"width"`
		Height int    `json:"height"`
	} `json:"thumbnail"`
}

func findWikipedia(ctx context.Context, q string) ([]Found, error) {
	u := wikipediaFind + "?" + url.Values{
		"action": {"query"}, "format": {"json"}, "generator": {"search"}, "gsrsearch": {q}, "gsrlimit": {"8"},
		"prop": {"extracts|pageimages|info"}, "exintro": {"1"}, "explaintext": {"1"}, "exsentences": {"2"},
		"exlimit": {"8"}, "piprop": {"thumbnail"}, "pithumbsize": {"640"}, "inprop": {"url"},
	}.Encode()
	var r struct {
		Query *struct {
			Pages map[string]wikiPage `json:"pages"`
		} `json:"query"`
	}
	if err := findGetJSON(ctx, u, "application/json", &r); err != nil {
		return nil, fmt.Errorf("Wikipedia: %w", err)
	}
	if r.Query == nil {
		return nil, nil
	}
	pages := make([]wikiPage, 0, len(r.Query.Pages))
	for _, p := range r.Query.Pages {
		pages = append(pages, p)
	}
	slices.SortStableFunc(pages, func(a, b wikiPage) int {
		if c := cmp.Compare(a.Index, b.Index); c != 0 {
			return c
		}
		return cmp.Compare(a.Title, b.Title)
	})
	var out []Found
	for _, p := range pages {
		it := store.Item{Kind: "article", Title: p.Title, By: "Wikipedia", Site: "Wikipedia", URL: p.FullURL, Lede: Plain(p.Extract)}
		if p.Thumbnail != nil {
			it.Img, it.W, it.H = p.Thumbnail.Source, p.Thumbnail.Width, p.Thumbnail.Height
		}
		out = append(out, Found{Item: it})
	}
	return out, nil
}

var arxivVersion = regexp.MustCompile(`v\d+$`)

func findArxivID(s string) string {
	if u, err := url.Parse(s); err == nil && u.Path != "" {
		if k := strings.Index(u.Path, "/abs/"); k >= 0 {
			s = u.Path[k+len("/abs/"):]
		}
	}
	s = arxivVersion.ReplaceAllString(strings.TrimSpace(s), "")
	return s
}

func findPapers(ctx context.Context, q string) ([]Found, error) {
	// Every word has to be in the paper, in any order.
	words := strings.FieldsFunc(q, func(c rune) bool { return !unicode.IsLetter(c) && !unicode.IsDigit(c) })
	if len(words) == 0 {
		return nil, nil
	}
	search := "all:" + strings.Join(words, " AND all:")
	u := papersFind + "?" + url.Values{
		"max_results": {"10"}, "sortBy": {"relevance"}, "search_query": {search},
	}.Encode()
	b, _, err := safehttp.Get(ctx, u, 8<<20, map[string]string{"Accept": "application/atom+xml, application/xml;q=0.9, */*;q=0.5"})
	if err != nil {
		return nil, fmt.Errorf("Papers: %w", err)
	}
	feed, err := gofeed.NewParser().Parse(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("Papers: %w", err)
	}
	var out []Found
	for _, i := range feed.Items {
		id := findArxivID(i.GUID)
		if id == "" {
			id = findArxivID(i.Link)
		}
		if id == "" {
			continue
		}
		var names []string
		for _, a := range i.Authors {
			if a != nil && strings.TrimSpace(a.Name) != "" {
				names = append(names, strings.TrimSpace(a.Name))
			}
		}
		by := ""
		if len(names) > 0 {
			by = names[0]
			if len(names) > 1 {
				by = fmt.Sprintf("%s and %d more", names[0], len(names)-1)
			}
		}
		summary := i.Description
		if summary == "" {
			summary = i.Content
		}
		out = append(out, Found{Item: store.Item{
			Kind: "article", Title: Plain(i.Title), By: by, Site: "arXiv",
			URL: "https://arxiv.org/abs/" + id, Date: when(i), Lede: Cut(Plain(summary), 300),
		}})
	}
	return out, nil
}

type archiveText string

func (t *archiveText) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		*t = ""
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		*t = archiveText(s)
		return nil
	}
	var list []string
	if err := json.Unmarshal(b, &list); err != nil {
		return err
	}
	*t = archiveText(strings.Join(list, ", "))
	return nil
}

type archiveYear string

func (y *archiveYear) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		*y = ""
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		*y = archiveYear(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	*y = archiveYear(n.String())
	return nil
}

type archiveDoc struct {
	Identifier  string      `json:"identifier"`
	Title       archiveText `json:"title"`
	Creator     archiveText `json:"creator"`
	Description archiveText `json:"description"`
	MediaType   string      `json:"mediatype"`
	Year        archiveYear `json:"year"`
	Downloads   int64       `json:"downloads"`
}

func findArchiveQuery(q string) string {
	var b strings.Builder
	for _, r := range q {
		if unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsDigit(r) || r == ' ' {
			b.WriteRune(r)
		} else {
			b.WriteRune(' ')
		}
	}
	return "(" + b.String() + ") AND mediatype:(movies OR audio OR texts OR software)"
}

func findArchive(ctx context.Context, q string) ([]Found, error) {
	v := url.Values{"q": {findArchiveQuery(q)}, "rows": {"12"}, "output": {"json"}}
	for _, field := range []string{"identifier", "title", "creator", "description", "mediatype", "year", "downloads"} {
		v.Add("fl[]", field)
	}
	v.Add("sort[]", "downloads desc")
	var r struct {
		Response struct {
			Docs []archiveDoc `json:"docs"`
		} `json:"response"`
	}
	if err := findGetJSON(ctx, archiveFind+"?"+v.Encode(), "application/json", &r); err != nil {
		return nil, fmt.Errorf("Internet Archive: %w", err)
	}
	media := map[string]string{"movies": "Film", "audio": "Sound", "texts": "Text", "software": "Program"}
	var out []Found
	for _, d := range r.Response.Docs {
		if d.Identifier == "" {
			continue
		}
		by := strings.TrimSpace(Plain(string(d.Creator)))
		if by == "" {
			by = "Internet Archive"
		}
		var parts []string
		if label := media[strings.ToLower(d.MediaType)]; label != "" {
			parts = append(parts, label)
		}
		if year := strings.TrimSpace(string(d.Year)); year != "" {
			parts = append(parts, year)
		}
		lede := strings.Join(parts, ", ")
		if desc := Cut(Plain(string(d.Description)), 260); desc != "" {
			if lede != "" {
				lede += ". "
			}
			lede += desc
		}
		out = append(out, Found{Item: store.Item{
			Kind: "article", Title: Plain(string(d.Title)), By: by, Site: "Internet Archive",
			URL: "https://archive.org/details/" + d.Identifier,
			Img: "https://archive.org/services/img/" + d.Identifier, Likes: d.Downloads, Lede: lede,
		}})
	}
	return out, nil
}

func findPictures(ctx context.Context, q string) ([]Found, error) {
	v := url.Values{
		"action": {"query"}, "format": {"json"}, "generator": {"search"},
		"gsrsearch": {"filetype:bitmap " + q}, "gsrnamespace": {"6"}, "gsrlimit": {"12"},
		"prop": {"imageinfo"}, "iiprop": {"url|size|mime|extmetadata|timestamp"}, "iiurlwidth": {"1280"},
	}
	var r struct {
		Query struct {
			Pages map[string]commonsPage `json:"pages"`
		} `json:"query"`
	}
	if err := findGetJSON(ctx, commonsAPI+"?"+v.Encode(), "application/json", &r); err != nil {
		return nil, fmt.Errorf("Pictures: %w", err)
	}
	items := commonsItems(r.Query.Pages)
	out := make([]Found, 0, len(items))
	for _, it := range items {
		out = append(out, Found{Item: it})
	}
	return out, nil
}
