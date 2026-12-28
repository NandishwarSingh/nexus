package fetch

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

// Reddit turns programs away. With an Apify key its posts come through a reader there, a few times a day and with
// what people said. Without one they come from a public archive, on the days it is up.
var archive = "https://arctic-shift.photon-reddit.com/api/posts/search?limit=100&sort=desc&subreddit=%s&after=%d&before=%d"

const (
	redditReader = "dami_studio/reddit-scraper"
	redditMost   = 0.02 // dollars for one community at a time. It takes half of that
	redditPosts  = 15
	redditSaid   = 3
	redditFresh  = 24 * time.Hour // only what was posted since then
)

type redditRow struct {
	DataType, ID, Title, Body, Link, Domain, Author, Flair, PostID string
	Score                                                          int64
	ImageURLs                                                      []string
	VideoURL, ThumbnailURL                                         string
	IsNSFW, IsSpoiler, IsPinned, IsDeleted                         bool
	CreatedAt                                                      time.Time
}

// What a community itself files under these is of use to whoever wrote it.
var askers = regexp.MustCompile(`(?i)\b(help|questions?|doubts?|advice|support|admissions?|rant|vent|lost|buy|sell(?:ing)?|trade|merch|mod ?post|announcements?|megathread|recommend)\b`)

var tube = regexp.MustCompile(`^https://(?:(?:www|m)\.)?(?:youtube\.com/(?:watch\?(?:.*&)?v=|shorts/)|youtu\.be/)([\w-]{11})`)

// readReddit reads the best posts of a community from the last day. The source's address is https://reddit.com/r/name.
func readReddit(ctx context.Context, f *Fetcher, s *store.Source) ([]store.Item, error) {
	name := s.URL[strings.LastIndex(s.URL, "/")+1:]
	if s.Title == "" {
		s.Title = "r/" + name
	}
	if f.Apify == "" {
		return readArchive(ctx, f, name)
	}
	var rows []redditRow
	if err := f.apify(ctx, redditReader, map[string]any{
		"startUrls": []string{"https://www.reddit.com/r/" + name}, "sort": "top", "time": "day", "maxPostsPerSource": redditPosts, "excludePinned": true, "includeNsfw": false,
		"includeComments": true, "maxCommentsPerPost": redditSaid, "maxCommentDepth": 0, "commentSort": "top", "maxItems": redditPosts * (redditSaid + 1),
	}, redditMost, &rows); err != nil {
		return nil, err
	}
	said := map[string][]store.Comment{}
	for _, r := range rows {
		if t := strings.TrimSpace(r.Body); r.DataType == "comment" && !r.IsDeleted && r.Author != "AutoModerator" && t != "" && t != "[removed]" && t != "[deleted]" {
			said[r.PostID] = append(said[r.PostID], store.Comment{Who: r.Author, Text: Cut(t, 700), Up: int(r.Score)})
		}
	}
	var out []store.Item
	posts := 0
	for _, r := range rows {
		if r.DataType != "post" {
			continue
		}
		posts++
		if time.Since(r.CreatedAt) > redditFresh || r.IsNSFW || r.IsSpoiler || r.IsPinned || r.Author == "" || r.Body == "[removed]" || r.Body == "[deleted]" || askers.MatchString(r.Flair) {
			continue
		}
		it := redditItem(name, r.ID, r.Title, r.Author, r.Body, r.Score, r.CreatedAt)
		it.Comments = said[r.ID]
		it.Src = r.VideoURL
		if len(r.ImageURLs) > 0 {
			it.Img = r.ImageURLs[0]
		} else {
			it.Img = r.ThumbnailURL
		}
		if v := tube.FindStringSubmatch(r.Link); v != nil {
			it.Kind, it.YT, it.Img, it.W, it.H = "video", v[1], "https://i.ytimg.com/vi/"+v[1]+"/hq720.jpg", 1280, 720
		} else if u, err := url.Parse(r.Link); err == nil && u.Host != "" && it.Src == "" && len(r.ImageURLs) == 0 && it.Body == "" && !strings.HasSuffix("."+u.Host, ".reddit.com") && !strings.HasSuffix(u.Host, "redd.it") {
			// The post only points at a page somewhere else. That page is the thing to read.
			it.Kind, it.URL, it.Site = "article", r.Link, strings.TrimPrefix(u.Host, "www.")
		}
		if it.Kind == "post" && it.Img == "" && len(it.Body) < 200 {
			continue
		}
		out = append(out, it)
	}
	if posts == 0 {
		return nil, fmt.Errorf("nothing came from r/%s", name)
	}
	return out, nil
}

func redditItem(name, id, title, author, text string, score int64, at time.Time) store.Item {
	text = strings.TrimSpace(html.UnescapeString(text))
	return store.Item{Kind: "post", Net: "Reddit", Site: "Reddit", Who: "r/" + name, At: "u/" + author, By: "r/" + name, Title: strings.TrimSpace(html.UnescapeString(title)), Body: Cut(text, 5000), Lede: Cut(text, 340), URL: "https://reddit.com/r/" + name + "/comments/" + id, Date: at.Unix(), Likes: score}
}

func readArchive(ctx context.Context, f *Fetcher, name string) ([]store.Item, error) {
	var r struct {
		Data []struct {
			ID, Title, Author, Selftext, URL string
			Score                            int64
			Created                          float64 `json:"created_utc"`
			Over18                           bool    `json:"over_18"`
			Stickied, Spoiler                bool
			Removed                          string `json:"removed_by_category"`
		}
	}
	now := time.Now()
	if err := f.json(ctx, fmt.Sprintf(archive, url.QueryEscape(name), now.Add(-redditFresh).Unix(), now.Add(-6*time.Hour).Unix()), &r); err != nil {
		return nil, errors.New("Reddit needs an Apify key, and the archive that stands in for it doesn't answer")
	}
	var out []store.Item
	for _, p := range r.Data {
		if p.Over18 || p.Stickied || p.Spoiler || p.Removed != "" || p.Selftext == "[removed]" || p.Selftext == "[deleted]" || p.Author == "[deleted]" {
			continue
		}
		it := redditItem(name, p.ID, p.Title, p.Author, p.Selftext, p.Score, time.Unix(int64(p.Created), 0))
		if isPicture(p.URL) {
			it.Img = p.URL
		} else if len(it.Body) < 200 {
			continue
		}
		out = append(out, it)
	}
	slices.SortStableFunc(out, func(a, b store.Item) int { return cmp.Compare(b.Likes, a.Likes) })
	return out[:min(len(out), redditPosts)], nil
}

// readRadio keeps one card for a station. The source's address is the stream itself.
func readRadio(ctx context.Context, f *Fetcher, s *store.Source) ([]store.Item, error) {
	name, by, _ := strings.Cut(s.Title, " | ")
	return []store.Item{{Kind: "radio", Title: name, By: cmp.Or(by, "Live radio"), Site: name, URL: s.URL, Src: s.URL, Img: s.Img, Date: time.Now().Unix(), Kept: true}}, nil
}
