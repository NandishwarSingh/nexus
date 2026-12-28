package fetch

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/safehttp"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

type githubAsk struct {
	query  url.Values
	accept string
}

// serveGitHub answers every request with one body and points the reader at itself.
func serveGitHub(t *testing.T, status int, body string) *githubAsk {
	t.Helper()
	a := &githubAsk{}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.query, a.accept = r.URL.Query(), r.Header.Get("Accept")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	c, api, g := safehttp.Client, githubAPI, gap
	safehttp.Client, githubAPI, gap = s.Client(), s.URL, 0
	t.Cleanup(func() {
		s.Close()
		safehttp.Client, githubAPI, gap = c, api, g
	})
	return a
}

func ghRepo(owner, name, desc, lang string, stars int, set ...func(map[string]any)) map[string]any {
	r := map[string]any{
		"name": name, "full_name": owner + "/" + name, "html_url": "https://github.com/" + owner + "/" + name,
		"description": desc, "language": lang, "fork": false, "archived": false,
		"stargazers_count": stars, "created_at": "2026-12-20T10:00:00Z",
		"owner": map[string]any{"login": owner},
	}
	for _, f := range set {
		f(r)
	}
	return r
}

func repoList(t *testing.T, repos ...map[string]any) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"items": repos})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestGitHubAsks(t *testing.T) {
	for _, c := range []struct {
		name, addr, q string
	}{
		{"all languages", "github:trending", "created:>=%s stars:>=150 fork:false archived:false"},
		{"one language", "github:trending/go", "created:>=%s stars:>=40 fork:false archived:false language:go"},
	} {
		t.Run(c.name, func(t *testing.T) {
			ask := serveGitHub(t, http.StatusOK, repoList(t, ghRepo("ann", "tool", "A tool.", "", 10)))
			if _, err := readGitHub(context.Background(), &Fetcher{}, &store.Source{URL: c.addr}); err != nil {
				t.Fatal(err)
			}
			day := time.Now().UTC().AddDate(0, 0, -10).Format(time.DateOnly)
			if got, want := ask.query.Get("q"), fmt.Sprintf(c.q, day); got != want {
				t.Errorf("q is %q, want %q", got, want)
			}
			if ask.query.Get("sort") != "stars" || ask.query.Get("order") != "desc" || ask.query.Get("per_page") != "40" {
				t.Errorf("the other fields: %v", ask.query)
			}
			if ask.accept != "application/vnd.github+json" {
				t.Errorf("accept is %q", ask.accept)
			}
		})
	}
}

func TestGitHubItem(t *testing.T) {
	at := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	serveGitHub(t, http.StatusOK, repoList(t, ghRepo("golang", "go", "The Go programming language.", "Go", 12345)))
	items, err := readGitHub(context.Background(), &Fetcher{}, &store.Source{URL: "github:trending"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("got %d items", len(items))
	}
	it := items[0]
	if it.Kind != "article" || it.Title != "go: The Go programming language" || it.By != "golang" || it.Site != "GitHub" ||
		it.URL != "https://github.com/golang/go" || it.Date != at.Unix() || it.Likes != 12345 ||
		it.Lede != "The Go programming language. Written in Go." || it.Img != "https://opengraph.githubassets.com/1/golang/go" {
		t.Errorf("the item: %+v", it)
	}
}

func TestGitHubLeavesOut(t *testing.T) {
	cases := []struct {
		name string
		repo map[string]any
		keep bool
	}{
		{"no description and no language", ghRepo("ann", "tool", "", "", 10), false},
		{"no description with a language", ghRepo("ann", "tool", "", "Go", 10), true},
		{"mostly non-Latin name", ghRepo("ann", "工具", "A tool", "Go", 10), false},
		{"mostly non-Latin description", ghRepo("ann", "tool", "这是一个很好用的工具", "", 10), false},
		{"half non-Latin letters is allowed", ghRepo("ann", "tool", "ab 工具", "", 10), true},
		{"more than half non-Latin letters", ghRepo("ann", "tool", "a 工具", "", 10), false},
		{"Latin letters with accents are allowed", ghRepo("ann", "café", "A tool", "", 10), true},
		{"a cheat sheet", ghRepo("ann", "git-cheat-sheet", "A cheat sheet for git", "", 10), true},
		{"a fork", ghRepo("ann", "tool", "A tool", "", 10, func(r map[string]any) { r["fork"] = true }), false},
		{"archived", ghRepo("ann", "tool", "A tool", "", 10, func(r map[string]any) { r["archived"] = true }), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			serveGitHub(t, http.StatusOK, repoList(t, c.repo))
			items, err := readGitHub(context.Background(), &Fetcher{}, &store.Source{URL: "github:trending"})
			if err != nil {
				t.Fatal(err)
			}
			if c.keep != (len(items) > 0) {
				t.Errorf("kept %v, want %v: %+v", len(items) > 0, c.keep, items)
			}
		})
	}
}

func TestGitHubBannedWords(t *testing.T) {
	terms := []struct{ name, text string }{
		{"airdrop", "Token airdrop helper"},
		{"crypto wallet", "Crypto Wallet tracker"},
		{"trading bot", "Automated trading bot"},
		{"sniper bot", "Sniper bot for markets"},
		{"cheat", "Cheat engine alternative"},
		{"aimbot", "Aimbot for games"},
		{"crack", "The crack of dawn"},
		{"cracked", "Cracked software"},
		{"keygen", "Keygen for apps"},
		{"free download", "Free download manager"},
		{"nsfw", "NSFW image board"},
		{"porn", "Porn filter"},
		{"casino", "Casino simulator"},
		{"roblox hack", "Roblox hack script"},
		{"valorant hack", "Hack for Valorant"},
		{"fortnite hack", "Fortnite HACK tool"},
		{"cs2 hack", "cs2 hack menu"},
		{"leaked", "Leaked database"},
	}
	for _, c := range terms {
		t.Run(c.name, func(t *testing.T) {
			for _, field := range []string{"name", "description"} {
				repo := ghRepo("ann", "tool", "A tool", "", 10)
				if field == "name" {
					repo["name"] = c.text
				} else {
					repo["description"] = c.text
				}
				serveGitHub(t, http.StatusOK, repoList(t, repo))
				items, err := readGitHub(context.Background(), &Fetcher{}, &store.Source{URL: "github:trending"})
				if err != nil {
					t.Fatal(err)
				}
				if len(items) != 0 {
					t.Errorf("%s with %q got through", field, c.text)
				}
			}
		})
	}
}

func TestGitHubCleansDescription(t *testing.T) {
	long := strings.Repeat("word ", 40)
	cases := []struct {
		name, desc, lang, title, lede string
	}{
		{"emoji and shortcodes", "Fast 🚀 tool :rocket: for Go ✨.", "Go", "repo: Fast tool for Go", "Fast tool for Go. Written in Go."},
		{"shortcodes only", ":tada: Launch :wave:", "", "repo: Launch", "Launch"},
		{"no full stop at the end", "A useful tool.", "", "repo: A useful tool", "A useful tool."},
		{"a long description is cut", long, "", "repo: " + Cut(strings.TrimSpace(long), 140), strings.TrimSpace(long)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			serveGitHub(t, http.StatusOK, repoList(t, ghRepo("ann", "repo", c.desc, c.lang, 10)))
			items, err := readGitHub(context.Background(), &Fetcher{}, &store.Source{URL: "github:trending"})
			if err != nil {
				t.Fatal(err)
			}
			if len(items) != 1 {
				t.Fatalf("got %d items", len(items))
			}
			if items[0].Title != c.title || items[0].Lede != c.lede {
				t.Errorf("title %q lede %q, want %q and %q", items[0].Title, items[0].Lede, c.title, c.lede)
			}
		})
	}
}

func TestGitHubOnePerOwner(t *testing.T) {
	serveGitHub(t, http.StatusOK, repoList(t,
		ghRepo("ann", "first", "First tool.", "", 100),
		ghRepo("bob", "other", "Other tool.", "", 90),
		ghRepo("ann", "best", "Best tool.", "", 200),
	))
	items, err := readGitHub(context.Background(), &Fetcher{}, &store.Source{URL: "github:trending"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("got %d items: %+v", len(items), items)
	}
	if items[0].URL != "https://github.com/ann/best" || items[0].Likes != 200 || items[1].URL != "https://github.com/bob/other" {
		t.Errorf("the items: %+v", items)
	}
}

func TestGitHubAtMostFifteen(t *testing.T) {
	var repos []map[string]any
	for i := 1; i <= 20; i++ {
		repos = append(repos, ghRepo(fmt.Sprintf("o%d", i), fmt.Sprintf("r%d", i), "A tool.", "", i*10))
	}
	serveGitHub(t, http.StatusOK, repoList(t, repos...))
	items, err := readGitHub(context.Background(), &Fetcher{}, &store.Source{URL: "github:trending"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 15 {
		t.Fatalf("got %d items", len(items))
	}
	if items[0].Likes != 200 || items[14].Likes != 60 {
		t.Errorf("the stars: %d down to %d", items[0].Likes, items[14].Likes)
	}
}

func TestGitHubErrors(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"empty items", http.StatusOK, `{"items":[]}`, "nothing came from GitHub"},
		{"empty object", http.StatusOK, `{}`, "nothing came from GitHub"},
		{"broken json", http.StatusOK, `{"items":[`, "GitHub"},
		{"a field of the wrong kind", http.StatusOK, `{"items":[{"stargazers_count":"many"}]}`, "GitHub"},
		{"status 403", http.StatusForbidden, `{"message":"forbidden"}`, "403"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			serveGitHub(t, c.status, c.body)
			if _, err := readGitHub(context.Background(), &Fetcher{}, &store.Source{URL: "github:trending"}); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("it said %v, want %q", err, c.want)
			}
		})
	}
}

func TestGitHubUsesContext(t *testing.T) {
	serveGitHub(t, http.StatusOK, repoList(t, ghRepo("ann", "tool", "A tool.", "", 10)))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := readGitHub(ctx, &Fetcher{}, &store.Source{URL: "github:trending"}); err == nil {
		t.Error("a cancelled context should fail")
	}
}
