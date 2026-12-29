// Package rank builds the feed: in every ten, four things from what the owner
// likes, four close surprises and two from somewhere new.
package rank

import (
	"cmp"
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
	// Place is the site it's on. Empty means it doesn't count, as with songs.
	Place        string
	Date         time.Time
	Views, Likes int64
	// Own is one of the owner's films, episodes or songs.
	Own bool
	// Again is a song the owner likes, back for another time.
	Again bool
	// Aim is set when it helps with one of the owner's goals.
	Aim bool
	// Weight is how much of its topic was asked for, 0 counts as 1.
	Weight float64
	// Apart is how many others come before the same source may again, as long as there are others.
	Apart int
}

// Taste is what's known about the owner. It is empty while the vault is locked.
type Taste struct {
	// Topic weights around 1: above for liked, below for skipped.
	Topic  map[string]float64
	Source map[string]float64
	Kind   map[string]float64
	// Item is for things that are judged one by one and not by their topic.
	Item map[string]float64
	// Aims is how many of every ten places should go to something that helps with a goal.
	Aims int
	// Late is who made the last things that came before these, the latest at the end.
	Late []string
}

func weight(m map[string]float64, k string) float64 {
	if w, ok := m[k]; ok {
		return w
	}
	return 1
}

// Score says how good an item is within its topic. Newer is better, and it halves
// after a few days for news and posts, after weeks for films, songs and long reads.
func Score(t Thing, taste Taste, now time.Time, r *rand.Rand) float64 {
	half := map[string]float64{"post": 2, "article": 6, "podcast": 9, "video": 12, "short": 14, "song": 60, "film": 90, "episode": 90, "picture": 20, "comic": 20}[t.Kind]
	if half == 0 {
		half = 10
	}
	age := max(0, now.Sub(t.Date).Hours()/24)
	s := math.Pow(0.5, age/half)
	if t.Own {
		s = 0.7
	}
	s *= weight(taste.Source, t.Source) * weight(taste.Kind, t.Kind) * weight(taste.Item, t.ID)
	if n := max(t.Views/50, t.Likes); n > 0 {
		s *= 1 + math.Log10(1+float64(n))/16
	}
	// A little chance, so the same day doesn't look the same twice.
	return s * (0.75 + r.Float64()*0.5)
}

func group(kind string) string {
	switch kind {
	case "film", "episode", "video", "short":
		return "watch"
	case "podcast", "radio":
		return "talk"
	}
	return kind
}

// share is what part of a slot's places each topic should get: what was asked for, times what was learned since.
func share(by map[string][]scored, taste Taste) map[string]float64 {
	out, sum := map[string]float64{}, 0.0
	for topic, l := range by {
		w := 1.0
		for _, t := range l {
			if t.Weight > 0 {
				w = t.Weight
			}
		}
		out[topic] = w * weight(taste.Topic, topic)
		sum += out[topic]
	}
	for topic := range out {
		out[topic] /= sum
	}
	return out
}

type scored struct {
	Thing
	s float64
}

// aimed says whether a place is for a goal. They're spread evenly over the ten.
func aimed(k, share int) bool { return (k%10+1)*share/10 > k%10*share/10 }

// onePlace is how many of every ten may come from the same site while another has something that fits.
const onePlace = 3

// near is how many of a topic's best are looked at for one place.
const near = 40

// Few things help with a goal, so for those the whole topic is looked through. So it is when a maker has
// to wait, or the best forty would soon all be by the same few.
func depth(aim bool, l []scored) int {
	if aim || len(l) > 0 && l[0].Apart > 0 {
		return math.MaxInt
	}
	return near
}

type try struct {
	slot string
	aim  bool
	// again lets a maker come back before the others have had their turn.
	again bool
}

// Mix picks n things. A slot that runs dry leaves its place empty: fewer cards, never more of something else.
func Mix(pool []Thing, taste Taste, n int, now time.Time, seed uint64) []Thing {
	r := rand.New(rand.NewPCG(seed, 7))
	by := map[string]map[string][]scored{}
	var again []scored
	apart := slices.ContainsFunc(pool, func(t Thing) bool { return t.Apart > 0 })
	for _, t := range pool {
		if t.Again {
			again = append(again, scored{t, Score(t, taste, now, r)})
			continue
		}
		if by[t.Slot] == nil {
			by[t.Slot] = map[string][]scored{}
		}
		by[t.Slot][t.Topic] = append(by[t.Slot][t.Topic], scored{t, Score(t, taste, now, r)})
	}
	shares, behind, order := map[string]map[string]float64{}, map[string]map[string]float64{}, map[string][]string{}
	for slot, topics := range by {
		shares[slot], behind[slot] = share(topics, taste), map[string]float64{}
		for topic, l := range topics {
			slices.SortFunc(l, func(a, b scored) int {
				if a.s != b.s {
					if a.s > b.s {
						return -1
					}
					return 1
				}
				return strings.Compare(a.ID, b.ID)
			})
			order[slot] = append(order[slot], topic)
		}
		slices.Sort(order[slot])
		for _, topic := range order[slot] {
			// Everyone starts somewhere else, so what comes up only sometimes isn't always last.
			behind[slot][topic] = r.Float64() - 0.5
		}
	}
	var out []Thing
	sources, kinds, places := map[string]int{}, map[string]int{}, map[string]int{}
	lastNew, late := "", slices.Clone(taste.Late)
	own, back := 0, false
	slices.SortFunc(again, func(a, b scored) int { return cmp.Or(cmp.Compare(b.s, a.s), strings.Compare(a.ID, b.ID)) })
	pick := func(slot string, aim, again bool) (from string, at int) {
		best := -1.0
		at = -1
		for _, topic := range order[slot] {
			list := by[slot][topic]
			// Two new things in a row never come from the same field.
			if slot == New && topic == lastNew && slices.ContainsFunc(order[slot], func(x string) bool { return x != lastNew && len(by[slot][x]) > 0 }) {
				continue
			}
			// The further a topic is behind its share, the harder it pulls.
			pull := math.Exp(2 * (behind[slot][topic] + shares[slot][topic]))
			for i, t := range list[:min(len(list), depth(aim, list))] {
				if aim && !t.Aim {
					continue
				}
				if !again && t.Apart > 0 && slices.Contains(late[max(0, len(late)-t.Apart):], t.Source) {
					continue
				}
				s := t.s * pull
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
				s *= math.Pow(0.5, float64(sources[t.Source])) * math.Pow(0.72, float64(kinds[group(t.Kind)]))
				if t.Place != "" && places[t.Place] >= onePlace {
					s *= 0.02
				}
				// Own things get a fair chance at two of the four liked places.
				if t.Own && own < 2 && slot == Like {
					s *= 1.6
				}
				if s > best {
					best, from, at = s, topic, i
				}
			}
		}
		return from, at
	}
	for k := range n {
		if k%10 == 0 {
			own, back = 0, false
			clear(sources)
			clear(kinds)
			clear(places)
		}
		slot := Pattern[k%10]
		// One of the four liked places in every ten is for a song that was liked before.
		if slot == Like && k%10 > 0 && !back && len(again) > 0 && (len(out) == 0 || out[len(out)-1].Kind != "song") {
			t := again[0].Thing
			again, back = again[1:], true
			out, late = append(out, t), append(late, t.Source)
			sources[t.Source]++
			kinds[group(t.Kind)]++
			continue
		}
		from, at := "", -1
		// A place for a goal takes what helps from its own slot, then from any other, then whatever is there.
		tries := []try{{slot: slot, again: true}}
		if aimed(k, taste.Aims) {
			tries = []try{{slot, true, true}, {Like, true, true}, {Surprise, true, true}, {New, true, true}, {slot, false, true}}
		}
		// Where makers wait their turn, someone new from another kind of place comes before the same one again.
		if apart {
			tries = []try{{slot: slot}, {slot: Like}, {slot: New}, {slot: Surprise}, {slot: slot, again: true}}
		}
		for _, x := range tries {
			if from, at = pick(x.slot, x.aim, x.again); at >= 0 {
				slot = x.slot
				break
			}
		}
		if at < 0 {
			continue
		}
		t := by[slot][from][at].Thing
		by[slot][from] = slices.Delete(by[slot][from], at, at+1)
		for topic, x := range shares[slot] {
			behind[slot][topic] += x
		}
		behind[slot][from]--
		out, late = append(out, t), append(late, t.Source)
		sources[t.Source]++
		kinds[group(t.Kind)]++
		places[t.Place]++
		if t.Own {
			own++
		}
		if slot == New {
			lastNew = t.Topic
		}
	}
	return out
}
