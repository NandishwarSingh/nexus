package hub

import (
	"testing"

	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

func TestTitlesAreForReaders(t *testing.T) {
	for _, c := range [][4]string{
		{"song", "Jane Doe - Blue Kites (Official Lyric Video)", "JaneDoeVEVO", "Blue Kites"},
		{"song", "Paper Boats (Music Video) Test Singer | A Producer | First Album", "Test Singer", "Paper Boats"},
		{"song", "LOUD TOWN (Music Video) TEST SINGER", "Test Singer", "LOUD TOWN"},
		{"song", "[New Hindi Song] Ann Example - Green Hills (Official Music Video)", "Ann Example", "Green Hills"},
		{"song", "The Example Band - Window (Official Lyric Visualiser) - An Album", "The Example Band", "Window"},
		{"song", "No Umbrellas - Lyric Video | Max Mustermann | Half Album", "Max Mustermann", "No Umbrellas"},
		{"song", "Say It Twice | Joe Bloggs | Some Series S2", "Joe Bloggs", "Say It Twice"},
		{"song", "OTTO - Quiet (Official Lyric Video)", "otto", "Quiet"},
		{"song", "John Roe - Slow Clocks (Live from A Morning Show / 2026)", "JohnRoeVEVO", "Slow Clocks (Live from A Morning Show / 2026)"},
		{"video", "Example Comic | Doing the Dishes | Stand Up Comedy", "Example Comic", "Doing the Dishes"},
		{"video", "The Boat Race Ends Here | A Boat Show", "A Boat Show", "The Boat Race Ends Here"},
		{"video", "A Boat Show", "A Boat Show", "A Boat Show"},
		{"video", "Linux on a Mac (but it's 1999)", "Someone Explains", "Linux on a Mac (but it's 1999)"},
		{"video", "Pop!_OS 26.04 is out: is the Cosmic desktop ready now?", "A Desktop Channel", "Pop!_OS 26.04 is out: is the Cosmic desktop ready now?"},
	} {
		if got, _ := tidy(store.Item{Kind: c[0], Title: c[1], By: c[2], YT: "x"}); got != c[3] {
			t.Errorf("%q became %q, want %q", c[1], got, c[3])
		}
	}
	a := store.Item{Kind: "song", YT: "1", Topic: "b", Title: "Jane Doe - Blue Kites (Live from a Barn)", By: "JaneDoeVEVO"}
	b := store.Item{Kind: "song", YT: "2", Topic: "b", Title: "Jane Doe - Blue Kites (Official Video)", By: "JaneDoeVEVO"}
	c := store.Item{Kind: "song", YT: "3", Topic: "b", Title: "Jane Doe - Slow Train (Official Video)", By: "JaneDoeVEVO"}
	if sameSong(a) != sameSong(b) || sameSong(b) == sameSong(c) {
		t.Errorf("%q %q %q", sameSong(a), sameSong(b), sameSong(c))
	}
}

func TestEmojisStayOut(t *testing.T) {
	for in, want := range map[string]string{
		"A Boat ✨ The Little One":                 "A Boat The Little One",
		"\U0001F4D5 Out in paperback":             "Out in paperback",
		"Sailors \U0001F468\u200D\U0001F680 home": "Sailors home",
		"क्\u200Dष and the sea":                   "क्\u200Dष and the sea",
		"⌘K in every app":                         "⌘K in every app",
		"\U0001F602\U0001F602":                    "\U0001F602\U0001F602",
	} {
		if got := noEmojis(in); got != want {
			t.Errorf("%q became %q, want %q", in, got, want)
		}
	}
}
