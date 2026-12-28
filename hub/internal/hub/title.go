package hub

import (
	"regexp"
	"strings"

	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

var (
	extras = regexp.MustCompile(`(?i)\s*[\[(][^\])]*\b(official|audio|video|lyrics?|lyrical|visuali[sz]er|visuali[sz]ed|[48]k|hd|full song|new (?:hindi|haryanvi|punjabi) song|full video)\b[^\])]*[\])]\s*`)
	tail   = regexp.MustCompile(`(?i)\s*[-–|:,]\s*(official (?:music )?(?:video|audio)|lyric video|music video|audio|[48]k video|stand[- ]?up comedy|full song)\s*$`)
	tags   = regexp.MustCompile(`\s*#[\p{L}\d_]+`)
	hump   = regexp.MustCompile(`(\p{Ll})(\p{Lu})`)
	round  = regexp.MustCompile(`\s*[\[(][^\])]*[\])]`)
	edge   = " \t-–|:,·~\"“”"
	emoji  = regexp.MustCompile(`(?:[\x{1F000}-\x{1FAFF}\x{2600}-\x{27BF}\x{2B00}-\x{2BFF}\x{231A}\x{231B}\x{23E9}-\x{23FA}][\x{FE0F}\x{20E3}\x{200D}\x{E0020}-\x{E007F}]*)+|[\x{FE0F}\x{20E3}]+`)
	gaps   = regexp.MustCompile(` {2,}`)
)

// noEmojis gives a title or a name without the emojis in it, unless there is nothing else.
func noEmojis(s string) string {
	if !emoji.MatchString(s) {
		return s
	}
	if t := strings.TrimSpace(gaps.ReplaceAllString(emoji.ReplaceAllString(s, " "), " ")); t != "" {
		return t
	}
	return s
}

// tidy takes out what channels write into a title for the search and not for the reader:
// "(Official Video)", hashtags, and the channel's own name after a line.
func tidy(i store.Item) (title, by string) {
	i.Title, i.By = noEmojis(i.Title), noEmojis(i.By)
	if i.YT == "" || i.Kept {
		return i.Title, i.By
	}
	by = strings.TrimSpace(strings.TrimSuffix(i.By, " - Topic"))
	if v, ok := strings.CutSuffix(by, "VEVO"); ok {
		by = hump.ReplaceAllString(v, "$1 $2")
	}
	same := func(s string) bool { return strings.EqualFold(strings.Trim(s, edge), by) }
	t := extras.ReplaceAllString(tags.ReplaceAllString(i.Title, ""), " | ")
	for _, part := range strings.Split(t, "|") {
		part = strings.Trim(part, edge)
		if part == "" || same(part) {
			continue
		}
		t = part
		break
	}
	t = tail.ReplaceAllString(t, "")
	for _, sep := range []string{" - ", " – ", ": ", " | "} {
		if a, b, ok := strings.Cut(t, sep); ok && same(a) {
			t = b
		} else if ok && same(b) {
			t = a
		}
	}
	low := strings.ToLower(t)
	for _, end := range []string{" by " + by, " " + by} {
		if i.Kind == "song" && strings.HasSuffix(low, strings.ToLower(end)) {
			t = t[:len(t)-len(end)]
			break
		}
	}
	if t = strings.Trim(t, edge); t == "" || len(low) != len(strings.ToLower(low)) {
		return i.Title, by
	}
	return t, by
}

// sameSong is equal for the video, the lyric video and the live take of one song.
func sameSong(i store.Item) string {
	if i.Kind != "song" || i.YT == "" {
		return ""
	}
	t, by := tidy(i)
	return i.Topic + "|" + strings.ToLower(by+"|"+strings.Trim(round.ReplaceAllString(t, ""), edge))
}
