package reader

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Message is one line of a chat. At is the time on the phone's own clock.
type Message struct {
	At   int64
	Who  string
	Text string
	File string // the name of a picture or voice note that came with it
	Gone string // what kind of thing was left out of the export
}

const stampRe = `(\d{1,4})[/.\-](\d{1,2})[/.\-](\d{1,4}),?\s+(\d{1,2})[:.](\d{2})(?:[:.](\d{2}))?\s*([ap]\.?\s?m\.?)?`

var (
	iphone   = regexp.MustCompile(`(?i)^\[` + stampRe + `\]\s?(.*)$`)
	android  = regexp.MustCompile(`(?i)^` + stampRe + `\s+[-–]\s+(.*)$`)
	invisble = strings.NewReplacer("\u200e", "", "\u200f", "", "\u202a", "", "\u202b", "", "\u202c", "", "\u202d", "", "\u202e", "", "\u2066", "", "\u2067", "", "\u2068", "", "\u2069", "", "\ufeff", "", "\u202f", " ", "\u00a0", " ")
	event    = regexp.MustCompile(`(?i)\b(changed (the|this|their|to)|created (this )?group|added|removed|joined using|left$|pinned a message|turned (on|off)|security code)\b`)
	attached = regexp.MustCompile(`(?i)<attached: ([^>]+)>`)
	fileNote = regexp.MustCompile(`(?i)^(\S.*?\.\w{2,5}) \(file attached\)`)
	omitted  = regexp.MustCompile(`(?i)^<?(media|image|video|audio|sticker|gif|document|contact card)( file)? omitted>?$`)
	edited   = regexp.MustCompile(`(?i)\s*<This message was edited>$`)
	locked   = regexp.MustCompile(`(?i)end-to-end encrypted`)
)

// Chat reads a chat exported from WhatsApp, from an iPhone or an Android phone.
func Chat(raw string) []Message {
	lines := strings.Split(strings.ReplaceAll(invisble.Replace(raw), "\r\n", "\n"), "\n")
	head := android
	for _, l := range lines[:min(len(lines), 50)] {
		if iphone.MatchString(l) {
			head = iphone
			break
		}
	}
	type row struct {
		d    []string
		body []string
	}
	var rows []row
	for _, l := range lines {
		if m := head.FindStringSubmatch(l); m != nil {
			rows = append(rows, row{m[1:8], []string{m[8]}})
		} else if n := len(rows); n > 0 {
			rows[n-1].body = append(rows[n-1].body, l)
		}
	}
	num := func(s string) int { n, _ := strconv.Atoi(s); return n }
	// 05/06 can be June or May. One date past the 12th in the file settles it. Without one, day first.
	yearFirst, high1, high2 := false, false, false
	for _, r := range rows {
		yearFirst = yearFirst || len(r.d[0]) == 4
		high1 = high1 || num(r.d[0]) > 12
		high2 = high2 || num(r.d[1]) > 12
	}
	out := make([]Message, 0, len(rows))
	for _, r := range rows {
		day, month, year := num(r.d[0]), num(r.d[1]), num(r.d[2])
		if yearFirst {
			year, day = day, year
		} else if high2 && !high1 {
			day, month = month, day
		}
		if year < 100 {
			year += 2000
		}
		h := num(r.d[3])
		if ap := strings.ToLower(r.d[6]); ap != "" {
			h %= 12
			if ap[0] == 'p' {
				h += 12
			}
		}
		body := strings.TrimRight(strings.Join(r.body, "\n"), " \n")
		if locked.MatchString(body) {
			continue
		}
		m := Message{At: time.Date(year, time.Month(month), day, h, num(r.d[4]), num(r.d[5]), 0, time.UTC).Unix(), Text: body}
		if who, text, ok := strings.Cut(body, ": "); ok && who != "" && len([]rune(who)) <= 60 && !strings.Contains(who, "\n") && !event.MatchString(who) {
			m.Who, m.Text = who, edited.ReplaceAllString(text, "")
			f := attached.FindStringSubmatch(m.Text)
			if f == nil {
				f = fileNote.FindStringSubmatch(m.Text)
			}
			if f != nil {
				m.File, m.Text = strings.TrimSpace(f[1]), strings.TrimSpace(strings.Replace(m.Text, f[0], "", 1))
			} else if g := omitted.FindStringSubmatch(m.Text); g != nil {
				m.Gone, m.Text = strings.ToLower(g[1]), ""
			}
		}
		out = append(out, m)
	}
	return out
}

// Merge joins an older and a newer export of the same chat, keeping each message once.
func Merge(old, next []Message) (all []Message, added int) {
	type k struct {
		at        int64
		who, text string
	}
	id := func(m Message) k { return k{m.At / 60, m.Who, cmp.Or(m.Text, m.File, m.Gone)} }
	have := map[k]int{}
	for _, m := range old {
		have[id(m)]++
	}
	all = slices.Clone(old)
	for _, m := range next {
		if have[id(m)] > 0 {
			have[id(m)]--
			continue
		}
		all = append(all, m)
		added++
	}
	slices.SortStableFunc(all, func(a, b Message) int { return cmp.Compare(a.At, b.At) })
	return all, added
}
