// Package rank builds the feed: in every ten, four things from what the owner
// likes, four close surprises and two from somewhere new.
package rank

import (
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"time"
)

const (
	Like     = "like"
	Surprise = "surprise"
	New      = "new"
)

// Pattern is the order of the three kinds inside every ten.
var Pattern = [10]string{Like, Surprise, Like, New, Surprise, Like, Surprise, Like, New, Surprise}

// Thing is what the ranking knows about one item.
type Thing struct {
	ID, Topic, Source, Kind, Slot string
	Date                          time.Time
	Views, Likes                  int64
	// Own is one of the owner's films, episodes or songs.
	Own bool
}

// Taste is what's known about the owner. It is empty while the vault is locked.
type Taste struct {
	// Topic weights around 1: above for liked, below for skipped.
	Topic  map[string]float64
	Source map[string]float64
	Kind   map[string]float64
}

func weight(m map[string]float64, k string) float64 {
	if w, ok := m[k]; ok {
		return w
	}
	return 1
}

// Score says how good an item is within its slot. Newer is better, and it halves
// after a few days for news and posts, after weeks for films, songs and long reads.
func Score(t Thing, taste Taste, now time.Time, r *rand.Rand) float64 {
	half := map[string]float64{"post": 2, "article": 6, "podcast": 9, "video": 12, "song": 60, "film": 90, "episode": 90, "picture": 20, "comic": 20}[t.Kind]
	if half == 0 {
		half = 10
	}
	age := max(0, now.Sub(t.Date).Hours()/24)
	s := math.Pow(0.5, age/half)
	if t.Own {
		s = 0.7
	}
	s *= weight(taste.Topic, t.Topic) * weight(taste.Source, t.Source) * weight(taste.Kind, t.Kind)
	if n := max(t.Views/50, t.Likes); n > 0 {
		s *= 1 + math.Log10(1+float64(n))/16
	}
	// A little chance, so the same day doesn't look the same twice.
	return s * (0.75 + r.Float64()*0.5)
}

func group(kind string) string {
	switch kind {
	case "film", "episode", "video":
		return "watch"
	case "podcast", "radio":
		return "talk"
	}
	return kind
}

// Mix picks n things. A slot that runs dry leaves its place empty: fewer cards, never more of something else.
func Mix(pool []Thing, taste Taste, n int, now time.Time, seed uint64) []Thing {
	r := rand.New(rand.NewPCG(seed, 7))
	type scored struct {
		Thing
		s float64
	}
	by := map[string][]scored{}
	for _, t := range pool {
		by[t.Slot] = append(by[t.Slot], scored{t, Score(t, taste, now, r)})
	}
	for _, l := range by {
		slices.SortFunc(l, func(a, b scored) int {
			if a.s != b.s {
				if a.s > b.s {
					return -1
				}
				return 1
			}
			return strings.Compare(a.ID, b.ID)
		})
	}
	var out []Thing
	topics, sources, kinds := map[string]int{}, map[string]int{}, map[string]int{}
	lastNew := ""
	own := 0
	for k := range n {
		if k%10 == 0 {
			own = 0
			clear(topics)
			clear(sources)
			clear(kinds)
		}
		slot := Pattern[k%10]
		list := by[slot]
		best, at := -1.0, -1
		for i, t := range list[:min(len(list), 120)] {
			s := t.s
			if len(out) > 0 {
				p := out[len(out)-1]
				if t.Own && p.Own {
					continue
				}
				if p.Topic == t.Topic {
					s *= 0.25
				}
				if group(p.Kind) == group(t.Kind) {
					s *= 0.35
				}
			}
			if t.Own && own == 2 {
				continue
			}
			// Two new things in a row never come from the same field.
			if slot == New && t.Topic == lastNew && more(list, func(x scored) bool { return x.Topic != lastNew }) {
				continue
			}
			s *= math.Pow(0.55, float64(topics[t.Topic])) * math.Pow(0.5, float64(sources[t.Source])) * math.Pow(0.72, float64(kinds[group(t.Kind)]))
			// Own things get a fair chance at two of the four liked places.
			if t.Own && own < 2 && slot == Like {
				s *= 1.6
			}
			if s > best {
				best, at = s, i
			}
		}
		if at < 0 {
			continue
		}
		t := list[at].Thing
		by[slot] = slices.Delete(slices.Clone(list), at, at+1)
		out = append(out, t)
		topics[t.Topic]++
		sources[t.Source]++
		kinds[group(t.Kind)]++
		if t.Own {
			own++
		}
		if slot == New {
			lastNew = t.Topic
		}
	}
	return out
}

func more[T any](l []T, ok func(T) bool) bool { return slices.ContainsFunc(l, ok) }
