package store

import (
	"regexp"
	"strings"
	"sync"
)

var patterns sync.Map

func pattern(s string) (*regexp.Regexp, error) {
	if p, ok := patterns.Load(s); ok {
		return p.(*regexp.Regexp), nil
	}
	p, err := regexp.Compile("(?i)" + s)
	if err == nil {
		patterns.Store(s, p)
	}
	return p, err
}

// Fits says whether a title belongs to its source's topic: it names what the source
// must name and nothing it never should. Both are patterns, and an empty one asks nothing.
// A pattern that can't be read lets nothing through.
func Fits(title, must, never string) bool {
	if must != "" {
		if p, err := pattern(must); err != nil || !p.MatchString(title) {
			return false
		}
	}
	if never != "" {
		if p, err := pattern(never); err != nil || p.MatchString(title) {
			return false
		}
	}
	return true
}

func words(title string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(title), func(r rune) bool { return !isWord(r) }) {
		if len([]rune(w)) > 3 {
			m[w] = true
		}
	}
	return m
}

// SameStory says whether two headlines tell the same thing: at least three words in
// common, and half of the shorter one.
func SameStory(a, b string) bool {
	x, y := words(a), words(b)
	if len(x) > len(y) {
		x, y = y, x
	}
	n := 0
	for w := range x {
		if y[w] {
			n++
		}
	}
	return n >= 3 && 2*n >= len(x)
}
