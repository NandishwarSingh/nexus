package hub

import (
	"fmt"
	"testing"
)

func TestTheScrollPageNeverRunsDry(t *testing.T) {
	s := openBrain(t)
	for _, id := range []string{"old1", "old2", "bad"} {
		s.readyItem(t, id, "A boat in a storm, "+id, "boats", "short")
	}
	for id, what := range map[string]string{"old1": "seen", "old2": "seen", "bad": "down"} {
		s.say(t, `INSERT INTO marks (item, what, at, topic, slot) VALUES (?, ?, unixepoch() - 1000, 'boats', 'like')`, id, what)
	}
	l := brainFeed(t, s.web(), "/api/reel?n=30")
	if brainPlace(l, "old1") < 0 || brainPlace(l, "old2") < 0 {
		t.Fatalf("with nothing new it's empty: %+v", l)
	}
	if brainPlace(l, "bad") >= 0 {
		t.Fatal("something that was skipped came round again")
	}

	for k := range fewLeft {
		id := fmt.Sprintf("new%d", k)
		s.readyItem(t, id, fmt.Sprintf("Boat number %d comes home", k), "boats", "short")
	}
	l = brainFeed(t, s.web(), "/api/reel?n=30")
	if brainPlace(l, "old1") >= 0 || brainPlace(l, "old2") >= 0 {
		t.Fatal("things from before came round while there were enough new ones")
	}
	if len(l) != fewLeft {
		t.Fatalf("%d things, want %d", len(l), fewLeft)
	}
}
