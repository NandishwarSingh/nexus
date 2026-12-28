package hub

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/rank"
)

// The page that scrolls shows one thing at a time over the whole screen: shorts of the channels
// that are followed, videos from Reddit, pictures, and short clips of the owner's own.

const (
	clip     = 180 // seconds an own video may have to count as a clip
	fewLeft  = 12  // with fewer new things than this, ones from before may come round again
	upAgain  = 30
	oldPrice = 0.25 // and they wait behind the new ones
)

// inReel picks what fills a screen by itself.
const inReel = `(kind = 'short' OR kind = 'post' AND src <> '' OR kind IN ('picture', 'comic') OR kind = 'post' AND net = 'Reddit' AND img <> '' AND yt = '')`

func (h *Hub) chooseReel(ctx context.Context, line *line) ([]rank.Thing, map[string]View, error) {
	ts, err := h.topics(ctx)
	if err != nil {
		return nil, nil, err
	}
	now := time.Now()
	m, skip, off := h.past(ctx, line, now)
	marks := h.marksNow(ctx)
	items, err := h.DB.Items(ctx, `WHERE (date > ? OR kept = 1 OR source IS NULL OR kind IN ('picture', 'comic')) AND `+inReel+` AND `+ready+` AND img_state = 'ok' ORDER BY date DESC LIMIT 3000`, now.Add(-120*24*time.Hour).Unix())
	if err != nil {
		return nil, nil, err
	}
	views := map[string]View{}
	var pool, before []rank.Thing
	for _, i := range items {
		t := ts[i.Topic]
		if off[i.Topic] || t.Slot == "news" || t.Slot == "" || t.Weight <= 0 {
			continue
		}
		thing, v := rank.Thing{ID: i.ID, Topic: i.Topic, Source: i.By, Kind: i.Kind, Slot: t.Slot, Date: counts(i, now), Views: i.Views, Likes: i.Likes, Weight: t.Weight}, h.view(i, ts, false)
		marks.onto(&v, &thing)
		switch {
		case !skip[i.ID]:
			pool = append(pool, thing)
		case m.Votes[i.ID] != "down" && !slices.Contains(line.ids, i.ID):
			thing.Weight *= oldPrice
			before = append(before, thing)
		default:
			continue
		}
		views[i.ID] = v
	}
	for _, v := range h.ownClips(ctx) {
		if !skip[v.ID] {
			pool = append(pool, rank.Thing{ID: v.ID, Topic: v.Topic, Source: "library", Kind: v.Kind, Slot: rank.Like, Date: now.Add(-24 * time.Hour), Own: true})
			views[v.ID] = v
		}
	}
	if len(pool) < fewLeft {
		// What was seen longest ago is the least fresh in mind.
		last := map[string]int{}
		for k, id := range m.Seen {
			last[id] = k + 1
		}
		slices.SortStableFunc(before, func(a, b rank.Thing) int { return last[b.ID] - last[a.ID] })
		pool = append(pool, before[:min(len(before), upAgain-len(pool))]...)
	}
	return pool, views, nil
}

// ownClips are the owner's own videos that are short enough.
func (h *Hub) ownClips(ctx context.Context) []View {
	if h.Guest {
		return nil
	}
	works, err := h.Lib.Works(ctx, false)
	if err != nil {
		return nil
	}
	topics := h.byLabel(ctx)
	var out []View
	for _, w := range works {
		if w.Quiet || w.Kind == "album" {
			continue
		}
		for k, p := range w.Parts {
			if p.State == "ready" && p.Len > 0 && p.Len <= clip {
				out = append(out, h.ownView(w, p, k, topics))
			}
		}
	}
	return out
}

func (h *Hub) reelRoutes(on route2) {
	on("GET /api/reel", func(w http.ResponseWriter, r *http.Request) error {
		name, items, err := h.page(r.Context(), r.URL.Query().Get("name"), true, num(r, "at", 0), min(max(num(r, "n", 10), 1), 30))
		if err != nil {
			return err
		}
		return reply(w, map[string]any{"name": name, "items": items})
	})
}
