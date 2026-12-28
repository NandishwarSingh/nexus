// Package library looks after the owner's own files: films, series, songs, documents, chats and photos.
package library

import (
	"cmp"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Entry is one file of an upload, before anything is known about it but its name.
type Entry struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

type Part struct {
	Title   string  `json:"title"`
	By      string  `json:"by,omitempty"`
	Season  int     `json:"season,omitempty"`
	Episode int     `json:"episode,omitempty"`
	Track   int     `json:"track,omitempty"`
	File    Entry   `json:"file"`
	Subs    []Entry `json:"subs,omitempty"`
}

type Work struct {
	Kind    string   `json:"kind"` // film, series or album
	Title   string   `json:"title"`
	By      string   `json:"by,omitempty"`
	Year    int      `json:"year,omitempty"`
	Quality string   `json:"quality,omitempty"`
	Langs   []string `json:"langs,omitempty"`
	Parts   []Part   `json:"parts"`
	Cover   *Entry   `json:"cover,omitempty"`
	Size    int64    `json:"size"`
}

type Doc struct {
	Kind  string  `json:"kind"` // document, chat or media
	Title string  `json:"title"`
	File  Entry   `json:"file"`
	Files []Entry `json:"files,omitempty"`
	Size  int64   `json:"size"`
}

type Left struct {
	File Entry  `json:"file"`
	Why  string `json:"why"`
}

type Sorted struct {
	Works []Work `json:"works"`
	Docs  []Doc  `json:"docs"`
	Left  []Left `json:"left"`
}

func set(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

var (
	videoExt = set("mkv mp4 avi mov m4v webm ts m2ts wmv flv mpg mpeg 3gp ogv")
	audioExt = set("mp3 flac m4a aac ogg oga opus wav wma alac aiff aif")
	subsExt  = set("srt ass ssa vtt")
	imageExt = set("jpg jpeg png webp heic heif gif avif tif tiff bmp")

	system = regexp.MustCompile(`(?i)^(\.|~\$|thumbs\.db$|desktop\.ini$|ehthumbs)|\.(nfo|torrent|part|crdownload|sfv|url|lnk|sub|idx)$`)
	// Folder names that say nothing about what's in them.
	plain  = regexp.MustCompile(`(?i)^((my|all|new|old|hindi|punjabi|haryanvi|english|bollywood|hollywood|best|latest|sample) +)*(movies?|films?|series|web ?series|tv|tv ?shows?|shows|videos?|songs?|music|audio|mp3|media|downloads?|desktop|documents?|files|stuff|folder|new folder|untitled folder)( ?\d+)?$`)
	season = regexp.MustCompile(`(?i)^(?:season|series|s) *0*(\d{1,2})\b`)
	disc   = regexp.MustCompile(`(?i)^(cd|disc|disk) *\d+$`)

	strong = regexp.MustCompile(`(?i)\b(2160p|1440p|1080p|720p|576p|480p|360p|4k|uhd|hdr10?|blu ?ray|bdrip|brrip|webrip|web dl|web-dl|webdl|hdrip|dvdrip|dvdscr|hdtv|hdcam|camrip|x ?26[45]|h ?26[45]|hevc|xvid|divx|10bit|aac\d?|ac3|dts|ddp?5|e ?subs?|msubs?|yify|yts|rarbg|remux|remastered|repack|proper)\b`)
	weak   = regexp.MustCompile(`(?i)[ \-–(\[]*\b(hindi|english|punjabi|haryanvi|tamil|telugu|cantonese|mandarin|dubbed|dub|dual audio|multi audio|audio|org|full movie|full film|full hd|hd|uncut|extended|unrated)[)\]]?$`)
	langs  = []string{"Hindi", "English", "Punjabi", "Haryanvi", "Tamil", "Telugu", "Cantonese", "Mandarin", "Japanese", "Korean"}

	siteTag   = regexp.MustCompile(`(?i)^\s*(www\.\S+?\.\w{2,4}|\[[^\]]*\])\s*[-_ ]*`)
	dots      = regexp.MustCompile(`\.(\S)`)
	years     = regexp.MustCompile(`(^|[ (\[])((?:18|19|20)\d{2})($|[ )\]])`)
	qualityRe = regexp.MustCompile(`(?i)\b(2160p|4k|1080p|720p|480p)\b`)
	extRe     = regexp.MustCompile(`\.([A-Za-z0-9]{1,5})$`)

	sxe      = regexp.MustCompile(`(?i)\bs(\d{1,2}) ?-? ?e(\d{1,3})(?: ?-? ?e\d{1,3})?\b`)
	nxn      = regexp.MustCompile(`(?i)\b(\d{1,2})x(\d{2,3})\b`)
	longForm = regexp.MustCompile(`(?i)\bseason *(\d{1,2})[^A-Za-z0-9]+(?:episode|ep) *(\d{1,3})\b`)
	epOnly   = regexp.MustCompile(`(?i)\b(?:episode|ep|e) ?(\d{1,3})\b`)
	leading  = regexp.MustCompile(`^(\d{1,3})\b`)

	chatTxt  = regexp.MustCompile(`(?i)^(_chat|whatsapp chat (with|-) .+)\.txt$`)
	chatZip  = regexp.MustCompile(`(?i)^whatsapp chat\b.*\.zip$`)
	chatFile = regexp.MustCompile(`(?i)-WA\d+\.|^\d{6,8}-(PHOTO|VIDEO|AUDIO|GIF|STICKER)-|^(PTT|STK)-`)
	camera   = regexp.MustCompile(`(?i)^(IMG|VID|MVI|DSC|DCIM|PXL|GOPR|GX\d|DJI|RPReplay|Screen ?Recording|Screen ?Shot|Simulator|WhatsApp (Video|Image|Audio|Ptt))[ _\-\d]`)
	voice    = regexp.MustCompile(`(?i)^(new recording|recording|voice|memo|PTT-|AUD-)`)
	coverRe  = regexp.MustCompile(`(?i)^(poster|cover|folder|front|album|albumart.*|movie|fanart)$`)
	trailer  = regexp.MustCompile(`(?i)\b(sample|trailer)\b`)
	halves   = regexp.MustCompile(`(?i)[ ._-]*\b(cd|part|disc)[ ._-]?\d\b`)
	nameless = regexp.MustCompile(`(?i)^(movie|video|film|vts \d.*|title ?\d*|\d{1,3})$`)
	trackNo  = regexp.MustCompile(`^(\d{1,3})[ .\-_)]+(\S.*)$`)
	artistOf = regexp.MustCompile(`^(.{2,60}?) +[-–] +(.+)$`)
	albumTag = regexp.MustCompile(`(?i) *[(\[](\d{4}|mp3|flac|320 ?kbps)[)\]] *`)
	chatHead = regexp.MustCompile(`(?i)^whatsapp chat( with)?\s*-?\s*`)
	copyNo   = regexp.MustCompile(`\s*\(\d+\)$`)
)

func extOf(p string) string {
	if m := extRe.FindStringSubmatch(p); m != nil {
		return strings.ToLower(m[1])
	}
	return ""
}
func bare(name string) string { return extRe.ReplaceAllString(name, "") }

func key(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, strings.ReplaceAll(s, "&", "and"))
}

// spaced turns the dots and underscores between words into spaces, and drops site names in front.
func spaced(s string) string {
	s = siteTag.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, "_", " ")
	s = dots.ReplaceAllString(s, " $1")
	return strings.Join(strings.Fields(s), " ")
}
func trim(s string) string {
	return strings.TrimLeft(strings.TrimRight(s, " -–_.,([{"), " -–_.,)]}")
}

type name struct {
	title, quality string
	year           int
	langs          []string
	known          bool
}

// readName reads "Drunken.Master.1978.Hindi.720p.BluRay" as a title, a year, a quality and a language.
func readName(raw string) name {
	s := spaced(raw)
	end, year := len(s), 0
	for from := 0; ; {
		m := years.FindStringSubmatchIndex(s[from:])
		if m == nil {
			break
		}
		y, _ := strconv.Atoi(s[from+m[4] : from+m[5]])
		if y <= time.Now().Year()+1 && trim(s[:from+m[4]]) != "" {
			year, end = y, from+m[2]
		}
		from += m[5]
	}
	st := strong.FindStringIndex(s)
	if st != nil && st[0] > 0 {
		end = min(end, st[0])
	}
	title := trim(s[:end])
	if year == 0 {
		for range 4 {
			t := trim(weak.ReplaceAllString(title, ""))
			if t == "" || t == title {
				break
			}
			title = t
		}
	}
	n := name{title: title, year: year, known: year != 0 || st != nil}
	if title == "" {
		n.title = trim(s)
	}
	rest := ""
	if len(title) <= len(s) {
		rest = strings.ToLower(s[min(len(title), len(s)):])
	}
	for _, l := range langs {
		if regexp.MustCompile(`\b` + strings.ToLower(l) + `\b`).MatchString(rest) {
			n.langs = append(n.langs, l)
		}
	}
	if q := strings.ToLower(qualityRe.FindString(s)); q == "2160p" || q == "4k" {
		n.quality = "4K"
	} else {
		n.quality = q
	}
	return n
}

type episode struct {
	season, number int
	before, after  string
}

func readEpisode(base string, folders []string) *episode {
	s, in := spaced(base), 0
	for _, f := range folders {
		if m := season.FindStringSubmatch(spaced(f)); m != nil {
			in, _ = strconv.Atoi(m[1])
		}
	}
	for _, r := range []*regexp.Regexp{sxe, nxn, longForm} {
		if m := r.FindStringSubmatchIndex(s); m != nil {
			a, _ := strconv.Atoi(s[m[2]:m[3]])
			b, _ := strconv.Atoi(s[m[4]:m[5]])
			return &episode{a, b, s[:m[0]], s[m[1]:]}
		}
	}
	if m := epOnly.FindStringSubmatchIndex(s); m != nil {
		b, _ := strconv.Atoi(s[m[2]:m[3]])
		return &episode{max(in, 1), b, s[:m[0]], s[m[1]:]}
	}
	if m := leading.FindStringIndex(s); m != nil && in > 0 {
		b, _ := strconv.Atoi(s[:m[1]])
		return &episode{in, b, "", s[m[1]:]}
	}
	return nil
}

func chatName(p string) string {
	from := bare(path.Base(p))
	if strings.EqualFold(from, "_chat") {
		from = path.Base(path.Dir(p))
	}
	if n := trim(copyNo.ReplaceAllString(chatHead.ReplaceAllString(from, ""), "")); n != "" && n != "." {
		return n
	}
	return "Chat"
}

func folders(p string) []string {
	d := path.Dir(strings.Trim(p, "/"))
	if d == "." || d == "/" {
		return nil
	}
	return strings.Split(d, "/")
}

// Sort works out what an upload holds from the names in it. It never looks inside the files.
func Sort(entries []Entry) Sorted {
	works := map[string]*Work{}
	var order []string
	byDir := map[string]*Work{}
	out := Sorted{Works: []Work{}, Docs: []Doc{}, Left: []Left{}}

	put := func(k, dir string, make func() Work, p Part) *Work {
		w := works[k]
		if w == nil {
			n := make()
			w = &n
			works[k] = w
			order = append(order, k)
		}
		w.Parts = append(w.Parts, p)
		w.Size += p.File.Size
		if byDir[dir] == nil {
			byDir[dir] = w
		}
		return w
	}
	doc := func(kind, title string, e Entry, files []Entry) {
		d := Doc{Kind: kind, Title: title, File: e, Files: files, Size: e.Size}
		for _, f := range files {
			d.Size += f.Size
		}
		out.Docs = append(out.Docs, d)
	}

	// A chat takes its own pictures and voice notes with it, or they'd turn up as films and photos.
	taken := map[string]bool{}
	for _, e := range entries {
		b := path.Base(e.Path)
		if chatZip.MatchString(b) {
			doc("chat", chatName(e.Path), e, nil)
			taken[e.Path] = true
		}
		if !chatTxt.MatchString(b) {
			continue
		}
		taken[e.Path] = true
		all, dir := strings.HasPrefix(strings.ToLower(b), "_chat"), path.Dir(e.Path)
		var own []Entry
		for _, x := range entries {
			n := path.Base(x.Path)
			if !taken[x.Path] && path.Dir(x.Path) == dir && !system.MatchString(n) && (all || chatFile.MatchString(n)) {
				own = append(own, x)
				taken[x.Path] = true
			}
		}
		doc("chat", chatName(e.Path), e, own)
	}

	var later []Entry
	for _, e := range entries {
		if taken[e.Path] {
			continue
		}
		file, dirs, dir := path.Base(e.Path), folders(e.Path), path.Dir(e.Path)
		hidden := slices.ContainsFunc(dirs, func(f string) bool {
			return strings.HasPrefix(f, ".") || f == "node_modules" || f == "__MACOSX"
		})
		if hidden || system.MatchString(file) {
			out.Left = append(out.Left, Left{e, "System file"})
			continue
		}
		base := bare(file)
		switch x := extOf(file); {
		case videoExt[x]:
			if trailer.MatchString(spaced(base)) && e.Size < 300e6 {
				out.Left = append(out.Left, Left{e, "Trailer or sample"})
				continue
			}
			if camera.MatchString(file) {
				doc("media", file, e, nil)
				continue
			}
			if ep := readEpisode(base, dirs); ep != nil {
				var up []string
				hasSeason := false
				for _, f := range dirs {
					if season.MatchString(spaced(f)) {
						hasSeason = true
					} else if !plain.MatchString(spaced(f)) {
						up = append(up, f)
					}
				}
				show := readName(ep.before)
				if len(up) > 0 && (hasSeason || trim(ep.before) == "") {
					show = readName(up[len(up)-1])
				}
				if show.title == "" {
					show.title = "Unnamed series"
				}
				n := trim(strings.TrimPrefix(readName("x "+trim(ep.after)).title, "x"))
				if n == "" {
					n = "Episode " + strconv.Itoa(ep.number)
				}
				all := readName(base)
				w := put("s:"+key(show.title), dir, func() Work {
					return Work{Kind: "series", Title: show.title, Year: show.year, Quality: all.quality, Langs: all.langs}
				}, Part{Title: n, Season: ep.season, Episode: ep.number, File: e})
				for k, f := range dirs {
					if d := strings.Join(dirs[:k+1], "/"); !plain.MatchString(spaced(f)) && byDir[d] == nil {
						byDir[d] = w
					}
				}
				continue
			}
			f := readName(halves.ReplaceAllString(base, ""))
			if len(dirs) > 0 && !plain.MatchString(spaced(dirs[len(dirs)-1])) {
				if near := readName(dirs[len(dirs)-1]); (near.year != 0 && f.year == 0) || nameless.MatchString(f.title) {
					near.quality = cmp.Or(near.quality, f.quality)
					if len(near.langs) == 0 {
						near.langs = f.langs
					}
					near.known = true
					f = near
				}
			}
			if !f.known && e.Size < 200e6 {
				doc("media", file, e, nil)
				continue
			}
			put("f:"+key(f.title)+":"+strconv.Itoa(f.year), dir, func() Work {
				return Work{Kind: "film", Title: f.title, Year: f.year, Quality: f.quality, Langs: f.langs}
			}, Part{Title: f.title, File: e})
		case audioExt[x]:
			if voice.MatchString(file) || camera.MatchString(file) {
				doc("media", file, e, nil)
				continue
			}
			up := slices.DeleteFunc(slices.Clone(dirs), func(f string) bool { return disc.MatchString(spaced(f)) })
			album, artist := "", ""
			if n := len(up); n > 0 && !plain.MatchString(spaced(up[n-1])) {
				album = trim(albumTag.ReplaceAllString(strings.ReplaceAll(up[n-1], "_", " "), " "))
				if n > 1 && !plain.MatchString(spaced(up[n-2])) {
					artist = trim(up[n-2])
				}
			}
			t := spaced(base)
			if strings.Contains(base, " ") {
				t = strings.ReplaceAll(base, "_", " ")
			}
			p := Part{File: e, By: artist}
			if m := trackNo.FindStringSubmatch(t); m != nil {
				p.Track, _ = strconv.Atoi(m[1])
				t = m[2]
			}
			if m := artistOf.FindStringSubmatch(t); m != nil {
				p.By, t = trim(m[1]), m[2]
			}
			p.Title = trim(t)
			k, title := "a:", "Loose songs"
			if album != "" {
				k, title = "a:"+key(artist)+":"+key(album), album
			}
			put(k, dir, func() Work { return Work{Kind: "album", Title: title, By: artist} }, p)
		default:
			later = append(later, e)
		}
	}

	// Pictures and subtitles belong to whatever they lie next to, or one folder up.
	near := func(e Entry) *Work {
		d := path.Dir(e.Path)
		if w := byDir[d]; w != nil {
			return w
		}
		return byDir[path.Dir(d)]
	}
	for _, e := range later {
		file := path.Base(e.Path)
		base, x := bare(file), extOf(file)
		switch {
		case subsExt[x]:
			w := near(e)
			if w == nil {
				out.Left = append(out.Left, Left{e, "Subtitles without a film"})
				continue
			}
			p := closest(w, base)
			w.Parts[p].Subs = append(w.Parts[p].Subs, e)
			w.Size += e.Size
		case imageExt[x]:
			w := near(e)
			same := w != nil && slices.ContainsFunc(w.Parts, func(p Part) bool { return bare(path.Base(p.File.Path)) == base })
			if w != nil && (coverRe.MatchString(base) || same) {
				if w.Cover == nil {
					w.Cover = &e
				}
				w.Size += e.Size
			} else {
				doc("media", file, e, nil)
			}
		default:
			doc("document", file, e, nil)
		}
	}

	for _, k := range order {
		w := works[k]
		slices.SortStableFunc(w.Parts, func(a, b Part) int {
			ta, tb := cmp.Or(a.Track, 999), cmp.Or(b.Track, 999)
			return cmp.Or(a.Season-b.Season, a.Episode-b.Episode, ta-tb, strings.Compare(a.File.Path, b.File.Path))
		})
		out.Works = append(out.Works, *w)
	}
	rank := map[string]int{"film": 0, "series": 1, "album": 2}
	slices.SortStableFunc(out.Works, func(a, b Work) int {
		return cmp.Or(rank[a.Kind]-rank[b.Kind], strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)))
	})
	slices.SortStableFunc(out.Docs, func(a, b Doc) int { return strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)) })
	return out
}

// closest finds the film or episode a subtitle file was made for.
func closest(w *Work, base string) int {
	if ep := readEpisode(base, nil); ep != nil {
		for k, p := range w.Parts {
			if p.Season == ep.season && p.Episode == ep.number {
				return k
			}
		}
	}
	for k, p := range w.Parts {
		if strings.HasPrefix(base, bare(path.Base(p.File.Path))) {
			return k
		}
	}
	return 0
}
