package store

import (
	"cmp"
	"context"
	"database/sql"
	"math"
	"regexp"
	"slices"
	"time"
)

// The door decides what comes into the feed. Everything a source brings is judged by what
// it is, not by where it comes from, and what is turned away is kept as a line with the reason.

const (
	out  = 0
	in   = 1
	wait = 2
)

// What nobody opens a feed for, whatever the topic is.
var rubbish = []struct {
	is  *regexp.Regexp
	why string
	// mild is no fault of a short: a title and a few tags are all it has to be found by.
	mild bool
}{
	{regexp.MustCompile(`(?i)\b(\d+ ?% off|promo code|coupon|discount|giveaway|sponsored|paid (?:content|partnership|promotion)|black friday|flash sale|(?:best|early|holiday|new year) deals?|deals? of the (?:day|week)|price drop|buy now|affiliate|webinar|sale ends|now shipping|now available|pre-?orders?|year-end sale|blu-ray only|now in paperback|new merch|buy (?:the|my|our) .{0,40}\bbook)\b|\b(?:thank(?:s| you)(?: to)?|powered by) @|#(?:ad|\w*partner|sponsored)\b`), "It's an advert", false},
	{regexp.MustCompile(`(?i)\b(teaser|first look|coming soon|releasing (?:on|tomorrow|today|this|\d)|out now|out tomorrow|pre-?save|stream now|save the date|tickets? (?:on sale|live|out|now)|tour (?:dates|announce\w*|vlog)|see you (?:there|this|in|at)|new video out|in (?:theat(?:er|re)s|cinemas) (?:now|on|from|this|(?:jan|febr)uary|march|april|may|june|july|august|(?:septem|octo|novem|decem)ber)|promo\b)`), "It only announces something", false},
	{regexp.MustCompile(`(?i)\b(reacts? to|reaction|reacting|roast(?:s|ed|ing)?|trailer (?:review|breakdown)|movie explained|ending explained)\b`), "It's someone reacting to something else", true},
	{regexp.MustCompile(`(?i)\b(net worth|dating|girlfriend|boyfriend|baby bump|spotted with|affair|break-?up rumou?rs?|rumou?rs?|horoscope|zodiac|wardrobe malfunction|flaunts|stuns in|viral (?:video|clip|moment|post)|goes viral|netizens|trolled|slams|box office (?:collection|day)|bigg boss)\b`), "It's gossip", false},
	{regexp.MustCompile(`(?i)(\byou won'?t believe\b|\bhere'?s (?:why|what|how|everything)\b|\beverything (?:we|you) (?:know|need)\b|\bthis is why\b|\bwhat happened next\b|\bshocking\b|\bmust[- ](?:have|watch|see|buy)\b|\b(?:top|best) \d+\b|^\d+ (?:best|top|things|reasons|ways|tips|times|must)\b|\bbest .{3,60} (?:in|of|for) 20\d\d\b)`), "It's written to be clicked, not read", true},
	{regexp.MustCompile(`(?i)(#\w+[^#]*){3,}`), "It's mostly hashtags", true},
}

// What fills a community and is only of use to whoever wrote it. The first few are let through when far
// more people liked the post than is usual there: a question a thousand people like is a joke, or a good one.
var chatter = []struct {
	is   *regexp.Regexp
	why  string
	hard bool
}{
	{regexp.MustCompile(`(?i)(^\W*(?:help|urgent|(?:please|pls|plz) (?:help|suggest|tell|advi[sc]e|recommend|guide|someone|anyone)|need(?:ed)? (?:a|an|some|help|advice|suggestions?|urgent\w*)|looking for|suggest|recommend (?:me|a|some)|(?:where|how|what|which|when|who) (?:do|can|should|would|could) (?:i|we)|(?:should|can|could|may|do|did|will) i|can (?:some|any)(?:one|body)|(?:does|is|has|have|did) any(?:one|body)|any(?:one|body) (?:here|know|has|have|got|up|else|from|using|tried|interested)|(?:is|are) (?:it|this|there|they) (?:worth|possible|normal|safe|a way|any way))\b|\b(?:please help|help me|need (?:help|advice|suggestions?|guidance|recommendations?)|any (?:suggestions?|advice|recommendations?|tips)|suggest me|dm me|what do you (?:guys |all )?think|eli5)\b)`), "It asks the others for help", false},
	{regexp.MustCompile(`(?i)\b(?:rant|venting|upvot(?:e|es|ed)|downvot(?:e|es|ed)|karma|unpopular opinion|hot take|am i the only|does any(?:one|body) else|i'?m (?:so )?(?:done|tired|lonely|depressed)|roast (?:me|my)|rate my)\b`), "It's someone letting off steam", false},
	{regexp.MustCompile(`(?i)\b(?:mother ?fuck\w*|(?:son of a? ?)?bitch\w*|bastards?|assholes?|sluts?|whores?|retard\w*|chutiy\w*|madarch\w*|b(?:eh|h)ench\w*|bhosd\w*|death threat|threat call)\b`), "It's nasty about someone", true},
	{regexp.MustCompile(`(?i)\b(?:(?:daily|weekly|monthly) (?:\w+ )?(?:discussion|thread|questions?|chat)|mega ?thread|mod(?:erator)? (?:post|applications?)|sub(?:reddit)? (?:rules|update)|survey|questionnaire|google form|wts|wtb|for sale|join (?:our|my|the) (?:discord|server|group|whatsapp|telegram))\b`), "It's a notice for the community", true},
}

var letters = regexp.MustCompile(`\p{L}`)

// known is how many things a source needs before they can be compared with each other.
const known = 5

// Usual is what a source's things normally get, so each is compared with its own neighbours:
// a small channel isn't held against a big one.
type Usual struct {
	views, likes float64 // in the middle of the list
	rate         float64 // likes per view
	age          float64 // days
}

func middle(l []float64) float64 {
	if len(l) < known {
		return 0
	}
	slices.Sort(l)
	return l[len(l)/2]
}

func usual(l []Item, s Source, now time.Time) Usual {
	var views, likes, rate, age []float64
	for _, i := range l {
		a := now.Sub(time.Unix(i.Date, 0)).Hours() / 24
		if i.Kept || a < 2 || i.Views+i.Likes == 0 || !Fits(i.Title, s.Must, s.Never) {
			continue
		}
		age = append(age, a)
		likes = append(likes, float64(i.Likes))
		if i.Views > 0 {
			views = append(views, float64(i.Views))
			rate = append(rate, float64(i.Likes)/float64(i.Views))
		}
	}
	return Usual{middle(views), middle(likes), middle(rate), middle(age)}
}

func only(l []Item, short bool) (out []Item) {
	for _, i := range l {
		if (i.Kind == "short") == short {
			out = append(out, i)
		}
	}
	return out
}

// expected is what a thing this old should have by now, when mid is normal at a source's middle age.
// Most of what a thing ever gets it gets early, so it grows much slower than time.
func (u Usual) expected(mid, days float64) float64 {
	if u.age == 0 {
		return mid
	}
	return mid * math.Pow(min(days/u.age, 1), 0.4)
}

const (
	enoughViews = 1500 // fewer than this after three days, and nobody was much interested
	enoughLikes = 25
	poor        = 0.3 // a thing below this part of what's usual did badly

	// A community is only worth following while people are still talking.
	freshLikes = 20
	freshDays  = 2
)

// stale is said of a post nobody is talking about any more. It did nothing wrong, so it isn't listed as refused.
const stale = "It isn't new any more"

// judge says whether an item comes in, and why not. Every rule it breaks is a reason by itself.
func judge(i Item, s Source, u Usual, opinion string, asks bool, now time.Time) (int, string) {
	if !Fits(i.Title, s.Must, s.Never) {
		return out, "It isn't about this topic"
	}
	for _, r := range rubbish {
		if r.is.MatchString(i.Title) && !(r.mild && i.Kind == "short") {
			return out, r.why
		}
	}
	if s.Chosen() {
		if i.Views < enoughViews {
			return out, "Few people watched it"
		}
		if opinion != "" && opinion != "yes" {
			return out, opinion
		}
		return in, ""
	}
	if i.Net == "Reddit" {
		if len(letters.FindAllString(i.Title, 3)) < 3 {
			return out, "It doesn't say what it is"
		}
		loved := u.likes > 0 && float64(i.Likes) >= 2*u.likes
		for _, r := range chatter {
			if (r.hard || !loved) && r.is.MatchString(i.Title) {
				return out, r.why
			}
		}
	}
	days, soon := now.Sub(time.Unix(i.Date, 0)).Hours()/24, 3.0
	if i.Net == "Reddit" {
		if days > freshDays {
			return out, stale
		}
		soon = 1
	}
	late := func(why string) (int, string) {
		if days < soon {
			return wait, "Too new to tell"
		}
		return out, why
	}
	if (i.Views > 0 || i.YT != "") && i.Net != "Reddit" {
		v, l := float64(i.Views), float64(i.Likes)
		if v < max(enoughViews, poor*u.expected(u.views, days)) {
			return late("Few people watched it")
		}
		// What more people watch than usual always has fewer likes for each view, so there the likes say nothing.
		if l < enoughLikes || v < 2*u.expected(u.views, days) && l/v < 0.45*u.rate {
			return late("The people who watched it didn't like it much")
		}
	} else if i.Net == "Reddit" && i.Likes < freshLikes || i.Likes > 0 && float64(i.Likes) < poor*u.expected(u.likes, days) {
		return late("Few people liked it")
	}
	if i.Kind == "article" && i.ReadState == "short" && i.Likes == 0 {
		return out, "There's almost nothing to read"
	}
	if opinion != "" && opinion != "yes" {
		return out, opinion
	}
	if opinion == "" && asks && now.Sub(time.Unix(i.Added, 0)) < 12*time.Hour {
		return wait, "Not read yet"
	}
	return in, ""
}

// Judge goes over everything one source brought, or everything there is when source is 0.
// It is asked again whenever something is known that wasn't: new numbers, the text, an opinion.
func (d *DB) Judge(ctx context.Context, source int64) error {
	sources, err := d.Sources(ctx, `WHERE ? = 0 OR id = ?`, source, source)
	if err != nil {
		return err
	}
	topics, err := d.Topics(ctx)
	if err != nil {
		return err
	}
	from, weight := map[int64]Source{}, map[string]float64{}
	for _, s := range sources {
		from[s.ID] = s
	}
	for _, t := range topics {
		weight[t.ID] = t.Weight
	}
	type entry struct {
		Item
		fit              int
		refused, opinion string
		let, mine        bool
	}
	rows, err := d.QueryContext(ctx, `SELECT id, source, topic, kind, title, date, added, views, likes, yt, net, kept, read_state, fit, refused, opinion, let, mine FROM items WHERE ? = 0 OR source = ?`, source, source)
	if err != nil {
		return err
	}
	defer rows.Close()
	by := map[int64][]entry{}
	for rows.Next() {
		var e entry
		if err := rows.Scan(&e.ID, &e.Source, &e.Topic, &e.Kind, &e.Title, &e.Date, &e.Added, &e.Views, &e.Likes, &e.YT, &e.Net, &e.Kept, &e.ReadState, &e.fit, &e.refused, &e.opinion, &e.let, &e.mine); err != nil {
			return err
		}
		by[e.Source.Int64] = append(by[e.Source.Int64], e)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	now := time.Now()
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for id, l := range by {
		s, sent := from[id]
		items := make([]Item, len(l))
		for k, e := range l {
			items[k] = e.Item
		}
		// A short is watched in another way than a video, so each is measured against its own.
		u := usual(only(items, false), s, now)
		short := usual(only(items, true), s, now)
		for _, e := range l {
			fit, why := in, ""
			switch {
			case e.let || e.mine:
				// The owner has the last word.
			case weight[e.Topic] <= 0, !e.Kept && (!sent || s.Off):
				fit, why = out, "You don't follow this any more"
			case e.Kept:
				// Picked by hand.
			default:
				than := u
				if e.Kind == "short" {
					than = short
				}
				fit, why = judge(e.Item, s, than, e.opinion, d.Asks.Load(), now)
			}
			if fit == e.fit && why == e.refused {
				continue
			}
			if _, err := tx.ExecContext(ctx, `UPDATE items SET fit = ?, refused = ? WHERE id = ?`, fit, why, e.ID); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// Refused is one line of what was turned away.
type Refused struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	By    string `json:"by"`
	URL   string `json:"url"`
	Topic string `json:"topic"`
	Why   string `json:"why"`
	Added int64  `json:"-"`
}

// TurnedAway lists what the door refused in the last two weeks, newest first, and how much for each reason.
func (d *DB) TurnedAway(ctx context.Context, most int) (l []Refused, why map[string]int, in, waiting int, err error) {
	l, why = []Refused{}, map[string]int{}
	since := time.Now().AddDate(0, 0, -14).Unix()
	rows, err := d.QueryContext(ctx, `SELECT i.id, i.title, coalesce(nullif(i.by, ''), i.site), i.url, t.name, i.refused, i.added, i.fit FROM items i JOIN topics t ON t.id = i.topic
		WHERE i.added > ? AND i.source IS NOT NULL AND t.weight > 0 AND i.refused NOT IN ('You don''t follow this any more', ?) ORDER BY i.added DESC, i.title`, since, stale)
	if err != nil {
		return nil, nil, 0, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var r Refused
		var fit int
		if err := rows.Scan(&r.ID, &r.Title, &r.By, &r.URL, &r.Topic, &r.Why, &r.Added, &fit); err != nil {
			return nil, nil, 0, 0, err
		}
		switch fit {
		case 1:
			in++
		case wait:
			waiting++
		default:
			why[r.Why]++
			if len(l) < most {
				l = append(l, r)
			}
		}
	}
	return l, why, in, waiting, rows.Err()
}

// Let brings in something the door refused.
func (d *DB) Let(ctx context.Context, id string) error {
	r, err := d.ExecContext(ctx, `UPDATE items SET let = 1, fit = 1, refused = '' WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// Waiting counts what stands outside only because nobody has read it yet.
func (d *DB) Waiting(ctx context.Context) (n int) {
	_ = d.QueryRowContext(ctx, `SELECT count(*) FROM items WHERE fit = 2 AND refused = 'Not read yet'`).Scan(&n)
	return n
}

// Unread gives what nobody has an opinion on yet and nothing else speaks against.
func (d *DB) Unread(ctx context.Context, most int) ([]Item, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+itemCols+` FROM items WHERE opinion = '' AND kept = 0 AND let = 0 AND source IS NOT NULL AND kind <> 'radio' AND (fit = 1 OR fit = 2 AND refused = 'Not read yet') AND added > ? AND topic IN (SELECT id FROM topics WHERE slot <> 'news') AND source NOT IN (SELECT id FROM sources WHERE instr(url, '`+chosen+`') > 0) ORDER BY fit DESC, added DESC LIMIT ?`, time.Now().AddDate(0, 0, -14).Unix(), cmp.Or(most, 40))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var l []Item
	for rows.Next() {
		i, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		l = append(l, i)
	}
	return l, rows.Err()
}
