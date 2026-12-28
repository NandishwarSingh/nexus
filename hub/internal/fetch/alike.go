package fetch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/safehttp"
)

// Tune is a song the way YouTube Music lists it.
type Tune struct {
	YT, Title, By string
	Views, Likes  int64
	Len           int
}

var (
	tunesAPI  = "https://music.youtube.com/youtubei/v1/next?prettyPrint=false"
	watchPage = "https://www.youtube.com/watch?v="
	published = regexp.MustCompile(`itemprop="datePublished" content="([^"]{10,35})"`)
	counted   = regexp.MustCompile(`^([\d.]+)([KMB]?) (views|plays|likes)$`)
)

type runs struct{ Runs []struct{ Text string } }

func (r runs) String() string {
	var b strings.Builder
	for _, x := range r.Runs {
		b.WriteString(x.Text)
	}
	return b.String()
}

type tuneRow struct {
	VideoID    string `json:"videoId"`
	Title      runs
	ByLine     runs `json:"longBylineText"`
	LengthText runs `json:"lengthText"`
}

// Alike gives the songs YouTube Music plays after one, nearest first. The first one is the song itself.
func (f *Fetcher) Alike(ctx context.Context, yt string) ([]Tune, error) {
	f.polite(ctx, tunesAPI)
	ask, err := json.Marshal(map[string]any{
		"context": map[string]any{"client": map[string]string{"clientName": "WEB_REMIX", "clientVersion": "1.20261201.01.00", "hl": "en", "gl": "IN"}},
		"videoId": yt, "playlistId": "RDAMVM" + yt, "isAudioOnly": true})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tunesAPI, bytes.NewReader(ask))
	if err != nil {
		return nil, err
	}
	b, _, err := safehttp.Do(req, 8<<20, map[string]string{"Content-Type": "application/json"})
	if err != nil {
		return nil, fmt.Errorf("songs like this: %w", err)
	}
	var r struct {
		Contents struct {
			Page struct {
				In struct {
					In struct {
						Tabs []struct {
							Tab struct {
								Content struct {
									Queue struct {
										Content struct {
											Panel struct {
												Contents []struct {
													Row  *tuneRow `json:"playlistPanelVideoRenderer"`
													Both struct {
														Primary struct {
															Row *tuneRow `json:"playlistPanelVideoRenderer"`
														} `json:"primaryRenderer"`
													} `json:"playlistPanelVideoWrapperRenderer"`
												}
											} `json:"playlistPanelRenderer"`
										}
									} `json:"musicQueueRenderer"`
								}
							} `json:"tabRenderer"`
						}
					} `json:"watchNextTabbedResultsRenderer"`
				} `json:"tabbedRenderer"`
			} `json:"singleColumnMusicWatchNextResultsRenderer"`
		}
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("songs like this: %w", err)
	}
	if len(r.Contents.Page.In.In.Tabs) == 0 {
		return nil, errors.New("songs like this: the answer looks different than it used to")
	}
	var out []Tune
	for _, c := range r.Contents.Page.In.In.Tabs[0].Tab.Content.Queue.Content.Panel.Contents {
		row := c.Row
		if row == nil {
			row = c.Both.Primary.Row
		}
		if row == nil || row.VideoID == "" {
			continue
		}
		out = append(out, row.tune())
	}
	return out, nil
}

func (r *tuneRow) tune() Tune {
	t := Tune{YT: r.VideoID, Title: r.Title.String()}
	for k, part := range strings.Split(r.ByLine.String(), " • ") {
		m := counted.FindStringSubmatch(part)
		switch {
		case k == 0:
			t.By = part
		case m == nil:
		case m[3] == "likes":
			t.Likes = many(m[1], m[2])
		default:
			t.Views = many(m[1], m[2])
		}
	}
	for _, p := range strings.Split(r.LengthText.String(), ":") {
		n, err := strconv.Atoi(p)
		if err != nil {
			t.Len = 0
			break
		}
		t.Len = t.Len*60 + n
	}
	return t
}

// many reads 1.4M.
func many(n, unit string) int64 {
	v, _ := strconv.ParseFloat(n, 64)
	return int64(v * map[string]float64{"": 1, "K": 1e3, "M": 1e6, "B": 1e9}[unit])
}

// Playable says when a video came out, and whether other pages may play it.
func (f *Fetcher) Playable(ctx context.Context, yt string) (date time.Time, ok bool, err error) {
	f.polite(ctx, watchPage)
	b, _, err := safehttp.Get(ctx, watchPage+yt, 8<<20, nil)
	if err != nil {
		return date, false, err
	}
	if m := published.FindSubmatch(b); m != nil {
		date, _ = time.Parse(time.RFC3339, string(m[1]))
		if date.IsZero() {
			date, _ = time.Parse(time.DateOnly, string(m[1][:10]))
		}
	}
	return date, bytes.Contains(b, []byte(`"playableInEmbed":true`)) && !date.IsZero(), nil
}
