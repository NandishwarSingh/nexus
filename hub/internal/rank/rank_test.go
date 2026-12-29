package rank

import (
	"fmt"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)

func pool(like, surprise, fresh, own int) []Thing {
	kinds := []string{"video", "article", "post", "song", "podcast", "picture"}
	var out []Thing
	add := func(slot string, n, topics int, own bool) {
		for k := range n {
			out = append(out, Thing{ID: fmt.Sprintf("%s-%v-%d", slot, own, k), Slot: slot, Topic: fmt.Sprintf("%s-t%d", slot, k%topics), Source: fmt.Sprintf("s%d", k%17), Kind: kinds[k%len(kinds)], Date: now.Add(-time.Duration(k) * time.Hour), Own: own})
		}
	}
	add(Like, like, 7, false)
	add(Surprise, surprise, 5, false)
	add(New, fresh, 4, false)
	add(Like, own, 1, true)
	return out
}

func TestEveryTenHoldsFourFourTwo(t *testing.T) {
	got := Mix(pool(900, 900, 500, 60), Taste{}, 1000, now, 1)
	if len(got) != 1000 {
		t.Fatalf("%d cards", len(got))
	}
	seen := map[string]bool{}
	for b := 0; b < 1000; b += 10 {
		n, own := map[string]int{}, 0
		for _, x := range got[b : b+10] {
			n[x.Slot]++
			if x.Own {
				own++
			}
			if seen[x.ID] {
				t.Fatalf("%s came twice", x.ID)
			}
			seen[x.ID] = true
		}
		if n[Like] != 4 || n[Surprise] != 4 || n[New] != 2 {
			t.Fatalf("cards %d to %d: %v", b, b+9, n)
		}
		if own > 2 {
			t.Fatalf("cards %d to %d: %d of the owner's own", b, b+9, own)
		}
	}
}

func TestAnEmptyPoolIsNotFilledFromAnother(t *testing.T) {
	got := Mix(pool(200, 0, 100, 0), Taste{}, 100, now, 1)
	if len(got) != 60 {
		t.Fatalf("%d cards, want 60", len(got))
	}
	for _, x := range got {
		if x.Slot == Surprise {
			t.Fatal("a surprise out of nowhere")
		}
	}
}

func TestNeighbours(t *testing.T) {
	got := Mix(pool(300, 300, 200, 40), Taste{}, 200, now, 3)
	last := ""
	for k, x := range got {
		if k > 0 && x.Own && got[k-1].Own {
			t.Fatalf("two of the owner's own in a row at %d", k)
		}
		if x.Slot == New {
			if x.Topic == last {
				t.Fatalf("two new things in a row from %s", last)
			}
			last = x.Topic
		}
	}
}

func TestTasteChangesTheOrder(t *testing.T) {
	count := func(w float64) (n int) {
		for _, x := range Mix(pool(300, 300, 200, 0), Taste{Topic: map[string]float64{"like-t1": w}}, 50, now, 5) {
			if x.Topic == "like-t1" {
				n++
			}
		}
		return
	}
	if low, high := count(0.1), count(3); low >= high {
		t.Fatalf("skipped topic %d cards, liked topic %d", low, high)
	}
}

// What was asked for a lot comes a lot, what was asked for sometimes comes sometimes, on every visit.
func TestTopicsGetTheirShare(t *testing.T) {
	want := map[string]float64{"tv": 3, "films": 2, "linux": 2, "band": 1.5, "singer": 0.5}
	var p []Thing
	for topic, w := range want {
		for k := range 200 {
			p = append(p, Thing{ID: fmt.Sprintf("%s-%d", topic, k), Slot: Like, Topic: topic, Weight: w, Source: fmt.Sprintf("%s-s%d", topic, k%4), Kind: []string{"video", "song", "article"}[k%3], Date: now.Add(-time.Duration(k) * time.Hour)})
		}
	}
	n, all := map[string]int{}, 0
	for visit := range 300 {
		for _, x := range Mix(p, Taste{}, 20, now, uint64(visit)) {
			n[x.Topic]++
			all++
		}
	}
	for topic, w := range want {
		got, ask := float64(n[topic])/float64(all), w/9
		if got < ask*0.75 || got > ask*1.3 {
			t.Errorf("%s got %.0f%% of the places, asked for %.0f%%", topic, got*100, ask*100)
		}
	}
}

func TestOneSiteDoesNotFillTheFeed(t *testing.T) {
	now := time.Now()
	var tube, all []Thing
	for _, slot := range []string{Like, Surprise, New} {
		for k := range 40 {
			// The videos are newer and far more watched than anything else.
			tube = append(tube, Thing{ID: fmt.Sprint(slot, "v", k), Topic: fmt.Sprint(slot, k%3), Source: fmt.Sprint("channel", k), Kind: "video", Slot: slot, Place: "Videos", Date: now, Views: 1e6, Likes: 1e5})
			all = append(all, Thing{ID: fmt.Sprint(slot, "a", k), Topic: fmt.Sprint(slot, k%3), Source: fmt.Sprint("paper", k), Kind: "article", Slot: slot, Place: fmt.Sprint("site", k%9), Date: now.Add(-72 * time.Hour)})
		}
	}
	for seed := range uint64(20) {
		l := Mix(append(all, tube...), Taste{}, 30, now, seed)
		if len(l) != 30 {
			t.Fatalf("%d things, want 30", len(l))
		}
		for ten := range 3 {
			n := 0
			for _, x := range l[ten*10 : ten*10+10] {
				if x.Place == "Videos" {
					n++
				}
			}
			if n > onePlace {
				t.Fatalf("seed %d: %d of ten from one site", seed, n)
			}
		}
		if l := Mix(tube, Taste{}, 30, now, seed); len(l) != 30 {
			t.Fatalf("with one site only there are %d things, want 30", len(l))
		}
	}
}

func TestMakersWaitTheirTurnEvenInAnotherPlace(t *testing.T) {
	now := time.Now()
	var pool []Thing
	// One maker fills the surprises all by itself, twenty others share the rest.
	for k := range 30 {
		pool = append(pool, Thing{ID: fmt.Sprintf("s%d", k), Topic: "maps", Source: "Only", Kind: "short", Slot: Surprise, Date: now, Views: 9e8, Weight: 5, Apart: 8})
	}
	for m := range 20 {
		for k := range 5 {
			pool = append(pool, Thing{ID: fmt.Sprintf("m%dk%d", m, k), Topic: fmt.Sprintf("t%d", m%4), Source: fmt.Sprintf("Maker %d", m), Kind: "short", Slot: []string{Like, New}[m%2], Date: now, Views: 1000, Apart: 8})
		}
	}
	for seed := range uint64(20) {
		l := Mix(pool, Taste{}, 40, now, seed)
		if len(l) != 40 {
			t.Fatalf("%d of 40 places filled", len(l))
		}
		last := map[string]int{}
		for k, x := range l {
			if was, ok := last[x.Source]; ok && k-was <= 8 {
				t.Fatalf("seed %d: %s at %d and %d", seed, x.Source, was, k)
			}
			last[x.Source] = k
		}
	}
}
