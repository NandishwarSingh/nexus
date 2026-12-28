package fetch

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/safehttp"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

// papersAPI is the daily list people vote on, separate so tests can point it at a local server.
var papersAPI = "https://huggingface.co/api/daily_papers?limit=60"

var paperID = regexp.MustCompile(`^\d+\.\d+$`)

type hfAuthor struct {
	Name   string
	Hidden bool
}

type hfPaper struct {
	Paper struct {
		ID          string
		Authors     []hfAuthor
		PublishedAt time.Time `json:"publishedAt"`
		Title       string
		Summary     string
		Upvotes     int64
		AiSummary   string `json:"ai_summary"`
		GithubRepo  string `json:"githubRepo"`
	} `json:"paper"`
	Thumbnail string
}

func paperAuthors(a []hfAuthor) string {
	var names []string
	for _, x := range a {
		if !x.Hidden && strings.TrimSpace(x.Name) != "" {
			names = append(names, strings.TrimSpace(x.Name))
		}
	}
	if len(names) == 0 {
		return ""
	}
	if len(names) > 1 {
		return fmt.Sprintf("%s and %d more", names[0], len(names)-1)
	}
	return names[0]
}

// twoSentences keeps the start of an abstract short enough for a lede.
func twoSentences(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	found := 0
	for i := 0; i < len(s); i++ {
		if s[i] != '.' && s[i] != '!' && s[i] != '?' {
			continue
		}
		if i+1 < len(s) && s[i+1] != ' ' {
			continue
		}
		found++
		if found == 2 {
			return strings.TrimSpace(s[:i+1])
		}
	}
	return s
}

// readPapers reads the research papers people voted for on Hugging Face. The source's address is papers:daily.
func readPapers(ctx context.Context, f *Fetcher, s *store.Source) ([]store.Item, error) {
	f.polite(ctx, papersAPI)
	b, _, err := safehttp.Get(ctx, papersAPI, 8<<20, map[string]string{"Accept": "application/json"})
	if err != nil {
		return nil, fmt.Errorf("papers: %w", err)
	}
	var list []hfPaper
	if err := json.Unmarshal(b, &list); err != nil {
		return nil, fmt.Errorf("papers: %w", err)
	}
	if len(list) == 0 {
		return nil, errors.New("no papers came")
	}
	var items []store.Item
	for _, e := range list {
		p := e.Paper
		title := strings.Join(strings.Fields(p.Title), " ")
		if p.Upvotes < 15 || !paperID.MatchString(p.ID) || title == "" || time.Since(p.PublishedAt) > 21*24*time.Hour {
			continue
		}
		summary := strings.Join(strings.Fields(p.Summary), " ")
		body := summary
		if p.GithubRepo != "" {
			if body != "" {
				body += "\n\n"
			}
			body += "Code: " + p.GithubRepo
		}
		lede := strings.TrimSpace(p.AiSummary)
		if lede == "" {
			lede = Cut(twoSentences(summary), 340)
		}
		it := store.Item{Kind: "article", Title: title, By: paperAuthors(p.Authors), Site: "arXiv", URL: "https://arxiv.org/abs/" + p.ID,
			Date: p.PublishedAt.Unix(), Likes: p.Upvotes, Lede: lede, Body: body}
		if u, err := url.Parse(e.Thumbnail); err == nil && u.Scheme == "https" && u.Host != "" {
			it.Img = e.Thumbnail
		}
		items = append(items, it)
	}
	slices.SortStableFunc(items, func(a, b store.Item) int { return cmp.Compare(b.Likes, a.Likes) })
	return items[:min(len(items), 10)], nil
}
