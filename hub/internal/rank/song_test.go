package rank

import (
	"fmt"
	"testing"
	"time"
)

// two moods of ten songs each; songs of one mood are played around each other.
func moods() *Songs {
	around := map[string][]string{}
	for _, mood := range []string{"slow", "fast"} {
		for k := range 10 {
			id := fmt.Sprint(mood, k)
			l := []string{id}
			for j := range 10 {
				if (k+j)%3 > 0 {
					l = append(l, fmt.Sprint(mood, j))
				}
			}
			around[id] = append(l, "a hit everyone plays")
		}
	}
	return NewSongs(around, map[string][]string{"slow0": {"Ann"}, "fast0": {"ANN"}})
}

func TestSongsOfOneMoodAreClose(t *testing.T) {
	s := moods()
	same, other := s.Close("slow1", "slow4"), s.Close("slow1", "fast4")
	if same < 0.5 || other > 0.1 {
		t.Fatalf("one mood %.2f, two moods %.2f", same, other)
	}
	if s.Close("slow0", "fast0") <= s.Close("slow0", "fast3") {
		t.Error("a shared singer brings two songs no closer")
	}
	if s.Close("slow1", "slow1") != 1 || s.Close("unknown", "slow1") != 0 {
		t.Error("itself or an unknown one is off")
	}
	if a, b := s.Close("slow1", "slow5"), s.Close("slow5", "slow1"); a-b > 1e-9 || b-a > 1e-9 {
		t.Errorf("closeness depends on the direction: %v and %v", a, b)
	}
}

func TestVotesPullSongsNotEverything(t *testing.T) {
	s := moods()
	pull, near := s.Pull("slow4", []Vote{{"slow1", 1}, {"fast1", -1.2}})
	if pull < 0.3 || near != "slow1" {
		t.Fatalf("liked mood: %.2f near %q", pull, near)
	}
	if pull, _ := s.Pull("fast4", []Vote{{"slow1", 1}, {"fast1", -1.2}}); pull > -0.3 {
		t.Fatalf("skipped mood: %.2f", pull)
	}
	if pull, near := s.Pull("slow4", nil); pull != 0 || near != "" || Factor(0) != 1 {
		t.Error("no votes should change nothing")
	}
	if Factor(5) > 21 || Factor(-5) < 0.04 {
		t.Error("a pull has no limit")
	}
}

func TestALikedSongComesBackOnceInTen(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	var pool []Thing
	for k := range 60 {
		slot := []string{Like, Surprise, New}[k%3]
		pool = append(pool, Thing{ID: fmt.Sprint("v", k), Topic: fmt.Sprint("t", k%9), Source: fmt.Sprint("s", k), Kind: "video", Slot: slot, Date: now, Weight: 1})
	}
	for k := range 8 {
		pool = append(pool, Thing{ID: fmt.Sprint("again", k), Topic: "songs", Source: "Ann", Kind: "song", Slot: Like, Date: now, Weight: 1, Again: true})
	}
	line := Mix(pool, Taste{}, 40, now, 7)
	for at := 0; at+10 <= 40; at += 10 {
		n := 0
		for _, t := range line[at : at+10] {
			if t.Again {
				n++
			}
		}
		if n != 1 {
			t.Errorf("%d liked songs came back in places %d to %d", n, at, at+9)
		}
	}
	if line[0].Again {
		t.Error("the first card is an old one")
	}
}
