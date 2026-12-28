package rank

import (
	"math"
	"slices"
	"strings"
)

// Songs knows how close any two songs are. Two songs are close when the same songs are played around
// both of them, and a little closer when somebody is on both. Their topic plays no part.
type Songs struct {
	near map[string]map[string]float64
	who  map[string]map[string]bool
}

const (
	stretch  = 1.7 // songs of one mood share about half of their neighbours at most
	together = 0.15
)

// NewSongs takes for every song the songs around it, nearest first, and who is on it.
func NewSongs(around map[string][]string, who map[string][]string) *Songs {
	in := map[string]int{}
	for _, l := range around {
		for _, o := range l {
			in[o]++
		}
	}
	s := &Songs{near: map[string]map[string]float64{}, who: map[string]map[string]bool{}}
	for id, l := range around {
		v, sum := map[string]float64{}, 0.0
		for place, o := range l {
			// A hit that is played after everything says little.
			w := math.Log(1+float64(len(around))/float64(in[o])) / math.Sqrt(1+float64(place)/8)
			v[o] = max(v[o], w)
		}
		for _, w := range v {
			sum += w * w
		}
		for o := range v {
			v[o] /= math.Sqrt(sum)
		}
		s.near[id] = v
	}
	for id, l := range who {
		s.who[id] = map[string]bool{}
		for _, n := range l {
			s.who[id][strings.ToLower(n)] = true
		}
	}
	return s
}

// Knows says whether anything is known about what's played around a song.
func (s *Songs) Knows(id string) bool { return len(s.near[id]) > 0 }

// Close says how alike two songs are, from 0 to 1.
func (s *Songs) Close(a, b string) float64 {
	if a == b {
		return 1
	}
	x, y := s.near[a], s.near[b]
	if len(y) < len(x) {
		x, y = y, x
	}
	c := 0.0
	for o, w := range x {
		c += w * y[o]
	}
	c *= stretch
	for n := range s.who[a] {
		if s.who[b][n] {
			c += together
			break
		}
	}
	return min(1, c)
}

// Vote is one song the owner said something about: above 0 for liked, below for skipped.
type Vote struct {
	ID string
	W  float64
}

// Pull says how much the votes want a song, from about -1 to 1, and which liked song is closest to it.
// The nearest votes count most, so fifty likes elsewhere don't drown the one that matters.
func (s *Songs) Pull(id string, votes []Vote) (pull float64, near string) {
	var up, down []float64
	best := 0.0
	for _, v := range votes {
		c := s.Close(id, v.ID) * v.W
		if c > 0 {
			up = append(up, c)
			if c > best {
				best, near = c, v.ID
			}
		} else if c < 0 {
			down = append(down, -c)
		}
	}
	return top(up) - top(down), near
}

func top(l []float64) float64 {
	slices.SortFunc(l, func(a, b float64) int { return int(math.Copysign(1, b-a)) })
	sum, w := 0.0, 0.7
	for _, x := range l[:min(len(l), 4)] {
		sum += x * w
		w *= 0.45
	}
	return sum
}

// Factor turns a pull into what a score is multiplied by.
func Factor(pull float64) float64 { return math.Exp(3 * max(-1, min(1, pull))) }
