package hub

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/rank"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

// Mixes are playlists the hub puts together by itself: around songs the owner likes when those are known,
// otherwise by topic. They change from day to day, and saving one keeps it as it is.

const (
	mixLong  = 15
	mixMost  = 6
	mixApart = 0.3 // two mixes around songs closer than this would be the same mix
)

// Mixes makes today's mixes.
func (h *Hub) Mixes(ctx context.Context) ([]Playlist, error) {
	now := time.Now()
	ts, err := h.topics(ctx)
	if err != nil {
		return nil, err
	}
	all, err := h.DB.Items(ctx, `WHERE kind = 'song' AND `+ready)
	if err != nil {
		return nil, err
	}
	m, _ := h.Marks(ctx)
	all = slices.DeleteFunc(all, func(i store.Item) bool {
		t := ts[i.Topic]
		return m.Votes[i.ID] == "down" || slices.Contains(m.Muted, i.Topic) || t.Slot == "" || t.Weight <= 0
	})
	st := h.songTaste(ctx, now)
	h.tunes.mu.Lock()
	near, _, err := h.closeness(ctx)
	h.tunes.mu.Unlock()
	if err != nil {
		return nil, err
	}
	// The same day gives the same mixes.
	r := newRand(uint64(now.YearDay() + now.Year()*400))
	taste := rank.Taste{Item: st.factors()}
	score := map[string]float64{}
	for _, i := range all {
		score[i.ID] = rank.Score(rank.Thing{ID: i.ID, Kind: "song", Date: time.Unix(i.Date, 0).AddDate(0, 6, 0), Views: i.Views, Likes: i.Likes}, taste, now, r)
	}
	var out []Playlist
	put := func(id, name, about string, l []store.Item) {
		p := Playlist{ID: "mix-" + id, Name: name, About: about, Changed: now.UTC().Format(time.RFC3339)}
		had, by := map[string]bool{}, map[string]int{}
		for _, i := range l {
			k := sameSong(i)
			v := h.view(i, ts, false)
			if len(p.Songs) == mixLong || had[k] || by[v.By] == 4 {
				continue
			}
			had[k] = true
			by[v.By]++
			p.Songs = append(p.Songs, v)
		}
		if len(p.Songs) >= 8 {
			p.N, p.Len, p.Pics = viewCounts(p.Songs)
			out = append(out, p)
		}
	}
	var liked []store.Item
	for _, i := range all {
		if m.Votes[i.ID] == "up" || slices.Contains(m.Saved, i.ID) {
			liked = append(liked, i)
		}
	}
	slices.SortFunc(liked, func(a, b store.Item) int {
		return cmp.Or(cmp.Compare(score[b.ID], score[a.ID]), strings.Compare(a.ID, b.ID))
	})
	var around []store.Item
	for _, i := range liked {
		if len(out) == mixMost-1 {
			break
		}
		if !near.Knows(i.ID) || slices.ContainsFunc(around, func(x store.Item) bool { return near.Close(x.ID, i.ID) > mixApart }) {
			continue
		}
		close := map[string]float64{}
		var l []store.Item
		for _, x := range all {
			if c := near.Close(i.ID, x.ID); c > 0.12 {
				close[x.ID] = c * cmp.Or(min(2, score[x.ID]), 1)
				l = append(l, x)
			}
		}
		// The song it's about opens it.
		if close[i.ID] == 0 {
			l = append(l, i)
		}
		close[i.ID] = 1e9
		slices.SortFunc(l, func(a, b store.Item) int {
			return cmp.Or(cmp.Compare(close[b.ID], close[a.ID]), strings.Compare(a.ID, b.ID))
		})
		title, _ := tidy(i)
		had := len(out)
		put(i.ID, "Songs like "+title, "", l)
		if len(out) > had {
			around = append(around, i)
		}
	}
	if len(liked) >= 8 {
		l := slices.Clone(liked)
		r.Shuffle(len(l), func(a, b int) { l[a], l[b] = l[b], l[a] })
		put("liked", "Songs you like", "", l)
	}
	if len(out) < 3 {
		by := map[string][]store.Item{}
		for _, i := range all {
			by[i.Topic] = append(by[i.Topic], i)
		}
		for _, t := range sortedTopics(ts) {
			l := by[t]
			slices.SortFunc(l, func(a, b store.Item) int {
				return cmp.Or(cmp.Compare(score[b.ID], score[a.ID]), strings.Compare(a.ID, b.ID))
			})
			if len(out) < mixMost {
				put(t, ts[t].Name, "", l)
			}
		}
	}
	return out, nil
}

func sortedTopics(ts names) []string {
	var l []string
	for id := range ts {
		l = append(l, id)
	}
	slices.SortFunc(l, func(a, b string) int { return cmp.Or(cmp.Compare(ts[b].Weight, ts[a].Weight), strings.Compare(a, b)) })
	return l
}

func (h *Hub) mixRoutes(on route2) {
	on("GET /api/mixes", func(w http.ResponseWriter, r *http.Request) error {
		l, err := kept(h, "mixes", func() ([]Playlist, error) { return h.Mixes(r.Context()) })
		if err != nil {
			return err
		}
		if l == nil {
			l = []Playlist{}
		}
		return reply(w, map[string]any{"mixes": l})
	})
}
