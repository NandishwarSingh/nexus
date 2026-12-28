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
	"unicode"

	"github.com/NandishwarSingh/nexus/hub/internal/safehttp"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

// githubAPI is the search the reader asks, separate so tests can point it at a local server.
var githubAPI = "https://api.github.com/search/repositories"

var (
	shortcode = regexp.MustCompile(`(?i):[a-z0-9_+-]+:`)
	spaced    = regexp.MustCompile(`\s+([.,;:!?])`)
	// A cheat sheet is worth having, a cheat for a game isn't.
	sheet   = regexp.MustCompile(`(?i)cheat[\s_-]?sheets?`)
	blocked = regexp.MustCompile(`(?i)\b(airdrop|crypto[\s_-]+wallet|trading[\s_-]+bot|sniper[\s_-]+bot|cheat|aimbot|crack|cracked|keygen|free[\s_-]+download|nsfw|porn|casino|leaked)\b|\b(?:roblox|valorant|fortnite|cs2)\b.{0,40}\bhack\b|\bhack\b.{0,40}\b(?:roblox|valorant|fortnite|cs2)\b`)
)

// clean removes emoji and :shortcode: text, since they read badly as words.
func clean(s string) string {
	s = shortcode.ReplaceAllString(s, "")
	var b strings.Builder
	for _, r := range s {
		if r == '\uFE0F' || r == '\uFE0E' || r == '\u200D' || r == '\u20E3' || (r >= 0xE0020 && r <= 0xE007F) || unicode.Is(unicode.So, r) {
			continue
		}
		b.WriteRune(r)
	}
	return spaced.ReplaceAllString(strings.Join(strings.Fields(b.String()), " "), "$1")
}

// notLatin says a text is more than half letters from scripts other than Latin.
func notLatin(s string) bool {
	letters, latin := 0, 0
	for _, r := range s {
		if unicode.IsLetter(r) {
			letters++
			if unicode.Is(unicode.Latin, r) {
				latin++
			}
		}
	}
	return letters > 0 && latin*2 < letters
}

type githubRepo struct {
	Name, Description, Language string
	FullName                    string `json:"full_name"`
	HTMLURL                     string `json:"html_url"`
	Fork, Archived              bool
	Stargazers                  int64     `json:"stargazers_count"`
	CreatedAt                   time.Time `json:"created_at"`
	Owner                       struct{ Login string }
}

// readGitHub reads the repositories people starred most this week. The source's address is github:trending or github:trending/LANGUAGE.
func readGitHub(ctx context.Context, f *Fetcher, s *store.Source) ([]store.Item, error) {
	lang := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(s.URL, "github:trending"), "/"))
	n, most := 150, 15
	if lang != "" {
		n = 40
	}
	q := fmt.Sprintf("created:>=%s stars:>=%d fork:false archived:false", time.Now().UTC().AddDate(0, 0, -10).Format(time.DateOnly), n)
	if lang != "" {
		q += " language:" + lang
	}
	u := githubAPI + "?" + url.Values{"q": {q}, "sort": {"stars"}, "order": {"desc"}, "per_page": {"40"}}.Encode()
	f.polite(ctx, u)
	b, _, err := safehttp.Get(ctx, u, 8<<20, map[string]string{"Accept": "application/vnd.github+json"})
	if err != nil {
		return nil, fmt.Errorf("GitHub: %w", err)
	}
	var r struct {
		Items []githubRepo
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("GitHub: %w", err)
	}
	if len(r.Items) == 0 {
		return nil, errors.New("nothing came from GitHub")
	}
	var items []store.Item
	at := map[string]int{}
	for _, g := range r.Items {
		desc := clean(g.Description)
		if strings.TrimSpace(g.Description) == "" && g.Language == "" || g.Fork || g.Archived ||
			notLatin(g.Name) || notLatin(g.Description) || blocked.MatchString(sheet.ReplaceAllString(g.Name+" "+g.Description, "")) {
			continue
		}
		title := g.Name
		if desc != "" {
			title += ": " + Cut(strings.TrimSpace(strings.TrimSuffix(desc, ".")), 140)
		}
		lede := desc
		if g.Language != "" {
			lede = strings.TrimSpace(lede + " Written in " + g.Language + ".")
		}
		it := store.Item{Kind: "article", Title: title, By: g.Owner.Login, Site: "GitHub", URL: g.HTMLURL, Date: g.CreatedAt.Unix(), Likes: g.Stargazers, Lede: lede,
			Img: "https://opengraph.githubassets.com/1/" + g.FullName}
		if g.CreatedAt.IsZero() {
			it.Date = 0
		}
		if k, ok := at[g.Owner.Login]; ok {
			if it.Likes > items[k].Likes {
				items[k] = it
			}
			continue
		}
		at[g.Owner.Login] = len(items)
		items = append(items, it)
	}
	slices.SortStableFunc(items, func(a, b store.Item) int { return cmp.Compare(b.Likes, a.Likes) })
	return items[:min(len(items), most)], nil
}
