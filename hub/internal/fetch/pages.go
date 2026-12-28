package fetch

import (
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	readability "codeberg.org/readeck/go-readability/v2"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/NandishwarSingh/nexus/hub/internal/safehttp"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

// Pages keeps a copy of every picture and the clean text of every article, so the
// phone never talks to the sites themselves and everything still opens offline.
type Pages struct {
	*Fetcher
	Dir string // where pictures go
	// SeedDir holds the pictures of hand-picked things. An address that starts with "seed:" is a file in it.
	SeedDir string
}

func (p *Pages) image(ctx context.Context, u string) ([]byte, error) {
	if name, ok := strings.CutPrefix(u, "seed:"); ok {
		r, err := os.OpenRoot(p.SeedDir)
		if err != nil {
			return nil, err
		}
		defer r.Close()
		return r.ReadFile(strings.TrimPrefix(name, "/"))
	}
	if x, err := url.Parse(u); err != nil || x.Host == "" {
		return nil, fmt.Errorf("no address")
	}
	b, _, err := safehttp.Get(ctx, u, 25<<20, map[string]string{"Accept": "image/avif,image/webp,image/*,*/*;q=0.5"})
	return b, err
}

func (p *Pages) Run(ctx context.Context) {
	for {
		n := p.round(ctx)
		wait := 15 * time.Second
		if n > 0 {
			wait = 100 * time.Millisecond
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

func (p *Pages) round(ctx context.Context) int {
	if p.Online != nil && !p.Online(ctx) {
		return 0
	}
	texts, _ := p.DB.Items(ctx, `WHERE read_state = '' AND kind = 'article' ORDER BY date DESC LIMIT 12`)
	pics, _ := p.DB.Items(ctx, `WHERE img_state = '' AND img <> '' AND (kind <> 'article' OR read_state <> '') ORDER BY date DESC LIMIT 24`)
	jobs := make(chan func())
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			for f := range jobs {
				f()
			}
		})
	}
	for _, i := range texts {
		jobs <- func() { p.read(ctx, i) }
	}
	for _, i := range pics {
		jobs <- func() { p.picture(ctx, i) }
	}
	close(jobs)
	wg.Wait()
	return len(texts) + len(pics)
}

var ogImage = regexp.MustCompile(`(?i)<meta[^>]+(?:property|name)=["'](?:og:image|twitter:image)["'][^>]+content=["']([^"']+)["']|<meta[^>]+content=["']([^"']+)["'][^>]+(?:property|name)=["'](?:og:image|twitter:image)["']`)

// Page fetches one web page and gives its clean text, title and picture.
func (f *Fetcher) Page(ctx context.Context, raw string) (title, by, text, img string, err error) {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	f.polite(ctx, raw)
	b, res, err := safehttp.Get(ctx, raw, 8<<20, map[string]string{"Accept": "text/html,application/xhtml+xml"})
	if err != nil {
		return "", "", "", "", err
	}
	if t := res.Header.Get("Content-Type"); !strings.Contains(t, "html") {
		return "", "", "", "", fmt.Errorf("not a web page but %q", t)
	}
	at := res.Request.URL
	if m := ogImage.FindSubmatch(b); m != nil {
		if u, err := at.Parse(strings.ReplaceAll(string(m[1])+string(m[2]), "&amp;", "&")); err == nil {
			img = u.String()
		}
	}
	a, err := readability.FromReader(bytes.NewReader(b), at)
	if err != nil {
		return "", "", "", img, err
	}
	var html strings.Builder
	if err := a.RenderHTML(&html); err != nil {
		return a.Title(), a.Byline(), "", img, err
	}
	if img == "" {
		img = a.ImageURL()
	}
	return a.Title(), Cut(a.Byline(), 60), Plain(html.String()), img, nil
}

func (p *Pages) read(ctx context.Context, i store.Item) {
	_, by, text, img, err := p.Page(ctx, i.URL)
	if ctx.Err() != nil {
		return
	}
	state := "read"
	if err != nil || len(text) < 400 {
		state, text = "short", i.Body
	}
	// Pages put all kinds of things where the name of the writer should be.
	if by = strings.TrimPrefix(by, "Text by "); by == "" || i.By != i.Site || strings.ContainsAny(by, "0123456789|/@") {
		by = i.By
	}
	if img == "" || strings.Contains(i.Img, "ichef.bbci") {
		img = i.Img
	}
	lede := i.Lede
	if len(lede) < 80 && text != "" {
		lede = Cut(text, 340)
	}
	if _, err := p.DB.ExecContext(ctx, `UPDATE items SET read_state = ?, body = ?, by = ?, img = ?, lede = ? WHERE id = ?`, state, Cut(text, 60000), by, img, lede, i.ID); err != nil {
		p.Log.Warn("couldn't store an article", "err", err)
		return
	}
	// A page with next to nothing on it doesn't come in.
	if state == "short" && i.Source.Valid {
		if err := p.DB.Judge(ctx, i.Source.Int64); err != nil {
			p.Log.Warn("couldn't judge an article", "err", err)
		}
	}
}

// Shrink turns any picture into a JPEG at most width wide, and gives its size.
func Shrink(b []byte, width int, out string) (w, h int, err error) {
	src, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		// AVIF and other newer kinds go through ffmpeg.
		tmp := out + ".png"
		defer os.Remove(tmp)
		c := exec.Command("ffmpeg", "-v", "error", "-nostdin", "-y", "-i", "pipe:0", "-frames:v", "1", tmp)
		c.Stdin = bytes.NewReader(b)
		if c.Run() != nil {
			return 0, 0, err
		}
		f, e := os.Open(tmp)
		if e != nil {
			return 0, 0, e
		}
		src, _, err = image.Decode(f)
		f.Close()
		if err != nil {
			return 0, 0, err
		}
	}
	w, h = src.Bounds().Dx(), src.Bounds().Dy()
	if w < 2 || h < 2 {
		return 0, 0, fmt.Errorf("an empty picture")
	}
	nw, nh := w, h
	if w > width {
		nw, nh = width, max(1, h*width/w)
	}
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src)
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Over, nil)
	var j bytes.Buffer
	if err := jpeg.Encode(&j, dst, &jpeg.Options{Quality: 82}); err != nil {
		return 0, 0, err
	}
	return w, h, os.WriteFile(out, j.Bytes(), 0o600)
}

func (p *Pages) picture(ctx context.Context, i store.Item) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	state, w, h := "none", i.W, i.H
	get := func(u string) error {
		b, err := p.image(ctx, u)
		if err != nil {
			return err
		}
		w, h, err = Shrink(b, 1280, filepath.Join(p.Dir, i.ID+".jpg"))
		return err
	}
	err := get(i.Img)
	if err != nil && i.YT != "" {
		err = get("https://i.ytimg.com/vi/" + i.YT + "/hqdefault.jpg")
	}
	// A picture this small is a logo or a counting pixel.
	if err == nil && w >= 200 && h >= 100 {
		state = "ok"
	}
	if ctx.Err() != nil && state != "ok" {
		state = "none"
	}
	if i.Av != "" {
		if b, err := p.image(ctx, i.Av); err == nil {
			_, _, _ = Shrink(b, 96, filepath.Join(p.Dir, "av-"+store.ID(i.Av)+".jpg"))
		}
	}
	if _, err := p.DB.ExecContext(context.WithoutCancel(ctx), `UPDATE items SET img_state = ?, w = ?, h = ? WHERE id = ?`, state, w, h, i.ID); err != nil {
		p.Log.Warn("couldn't store a picture", "err", err)
	}
}
