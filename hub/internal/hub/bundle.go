package hub

import (
	"context"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

// An album comes in as eleven songs on one day, and a long project as twenty videos. In the feed
// one of them stands for all, and the card opens to the rest.

// Bundle is what the one that's shown stands for.
type Bundle struct {
	Name string `json:"name,omitempty"`
	N    int    `json:"n"`
	With int    `json:"with,omitempty"`
}

const (
	release = 14 * 24 * time.Hour // songs closer together than this belong to one release
	enough  = 3                   // two of a kind are no crowd
)

var (
	number = regexp.MustCompile(`[#\d]+`)
	guests = regexp.MustCompile(`(?i)(?:\b(?:ft|feat|featuring|with)\b\.?|\s[x×]\s)\s*([^|()\[\]\-–]+)`)
	pieces = regexp.MustCompile(`\s*[|()\[\]–]\s*|\s+-\s+`)
	plain  = regexp.MustCompile(`(?i)^(?:the )?(?:official|full|new|latest|punjabi|hindi|haryanvi|lyric|lyrics|lyrical|audio|video|music|song|songs|visuali[sz]er|hd|4k|\d{4}|\s)*$`)
)

// series is what the titles of one project start with: their first three words, without the numbers.
func series(title string) string {
	w := strings.Fields(strings.ToLower(number.ReplaceAllString(title, " ")))
	if len(w) < 4 {
		return ""
	}
	return strings.Join(w[:3], " ")
}

// clusters puts items of one maker together that belong together.
func clusters(items []store.Item) (out [][]store.Item) {
	type key struct{ by, topic, series string }
	groups := map[key][]store.Item{}
	var order []key
	for _, i := range items {
		k := key{by: i.By, topic: i.Topic}
		switch i.Kind {
		case "song":
		case "video":
			if k.series = series(i.Title); k.series == "" {
				continue
			}
		default:
			continue
		}
		if i.Kept || i.By == "" {
			continue
		}
		if groups[k] == nil {
			order = append(order, k)
		}
		groups[k] = append(groups[k], i)
	}
	for _, k := range order {
		l := groups[k]
		slices.SortFunc(l, func(a, b store.Item) int {
			if a.Date != b.Date {
				return int(max(-1, min(1, b.Date-a.Date)))
			}
			return strings.Compare(a.ID, b.ID)
		})
		from := 0
		for n := 1; n <= len(l); n++ {
			if n < len(l) && (k.series != "" || time.Duration(l[n-1].Date-l[n].Date)*time.Second <= release) {
				continue
			}
			if n-from >= enough {
				out = append(out, l[from:n])
			}
			from = n
		}
	}
	return out
}

// bundled says for every item in a crowd which one stands for it. When one of them was shown lately, none comes again.
func bundled(items []store.Item, skip map[string]bool) (lead map[string]string, bundles map[string]*Bundle) {
	lead, bundles = map[string]string{}, map[string]*Bundle{}
	for _, l := range clusters(items) {
		best := l[0]
		seen := false
		for _, i := range l {
			if i.Views > best.Views {
				best = i
			}
			seen = seen || skip[i.ID]
		}
		id := best.ID
		if seen {
			id = "-"
		}
		for _, i := range l {
			lead[i.ID] = id
		}
		bundles[best.ID] = sum(l)
	}
	return lead, bundles
}

// sum names a crowd: the piece most of its titles share, and how many others sing on it.
func sum(l []store.Item) *Bundle {
	b := &Bundle{N: len(l)}
	seen, as, with := map[string]int{}, map[string]string{}, map[string]bool{}
	by := strings.ToLower(l[0].By)
	for _, i := range l {
		mine := map[string]bool{}
		for _, p := range pieces.Split(i.Title, -1) {
			p = strings.TrimSpace(p)
			k := strings.ToLower(p)
			if len([]rune(p)) < 3 || mine[k] || plain.MatchString(p) || strings.Contains(by, k) || strings.Contains(k, by) || guests.MatchString(" "+p) {
				continue
			}
			mine[k] = true
			seen[k]++
			as[k] = p
		}
		for _, m := range guests.FindAllStringSubmatch(i.Title, -1) {
			for _, name := range strings.FieldsFunc(m[1], func(r rune) bool { return r == ',' || r == '&' }) {
				if name = strings.ToLower(strings.TrimSpace(name)); name != "" && !strings.Contains(by, name) {
					with[name] = true
				}
			}
		}
	}
	most := 0
	for k, n := range seen {
		if n*10 >= len(l)*6 && (n > most || n == most && len(k) > len(b.Name)) {
			most, b.Name = n, as[k]
		}
	}
	b.With = len(with)
	return b
}

// inside gives everything a bundle stands for, the most watched first.
func (h *Hub) inside(ctx context.Context, id string) ([]View, error) {
	i, err := h.DB.Item(ctx, id)
	if err != nil {
		return nil, os.ErrNotExist
	}
	l, err := h.DB.Items(ctx, `WHERE items.by = ? AND topic = ? AND kind = ? AND `+ready, i.By, i.Topic, i.Kind)
	if err != nil {
		return nil, err
	}
	ts, err := h.topics(ctx)
	if err != nil {
		return nil, err
	}
	for _, c := range clusters(l) {
		if !slices.ContainsFunc(c, func(x store.Item) bool { return x.ID == id }) {
			continue
		}
		slices.SortStableFunc(c, func(a, b store.Item) int { return int(max(-1, min(1, b.Views-a.Views))) })
		out := []View{}
		for _, x := range c {
			out = append(out, h.view(x, ts, false))
		}
		return out, nil
	}
	return []View{h.view(i, ts, false)}, nil
}

// freshSources are the ones that came in the last ten days, long after the first ones did.
func (h *Hub) freshSources(ctx context.Context, now time.Time) map[int64]bool {
	out := map[int64]bool{}
	rows, err := h.DB.QueryContext(ctx, `SELECT id FROM sources WHERE since > ? AND since > (SELECT coalesce(min(added), 0) FROM items) + 3600`, now.Add(-10*24*time.Hour).Unix())
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			out[id] = true
		}
	}
	return out
}

func (h *Hub) bundleRoutes(on route2) {
	on("GET /api/bundles/{id}", func(w http.ResponseWriter, r *http.Request) error {
		l, err := h.inside(r.Context(), r.PathValue("id"))
		if err != nil {
			return err
		}
		return reply(w, map[string]any{"items": l})
	})
}
