// Package reader gets the words out of files: PDFs, Office files, text, web pages, scans and photos.
package reader

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"

	"github.com/NandishwarSingh/nexus/hub/internal/fetch"
)

// Section is one page, slide, sheet or stretch of lines, with the name it's quoted by.
type Section struct{ Label, Text string }

// States a file can end in.
const (
	Read   = "read"   // the words are in
	Names  = "names"  // found by its name only
	Failed = "failed" // broken, or it has its own password
)

type Result struct {
	State, Note string
	Sections    []Section
}

var textExt = map[string]bool{}

func init() {
	for _, x := range strings.Fields("txt md markdown csv tsv log json xml yaml yml toml ini tex bib c h cpp hpp cc rs go py js ts tsx jsx java kt swift v sv vhd zig sh sql css scss r m rb php lua ipynb srt vtt vcf ics eml") {
		textExt[x] = true
	}
}

var picture = map[string]bool{"jpg": true, "jpeg": true, "png": true, "webp": true, "tif": true, "tiff": true, "bmp": true, "gif": true, "heic": true, "heif": true, "avif": true}
var recording = map[string]bool{"mp3": true, "m4a": true, "aac": true, "ogg": true, "opus": true, "wav": true, "mp4": true, "mov": true, "mkv": true, "webm": true, "3gp": true, "avi": true, "m4v": true, "flac": true}

// File reads the file at path. tmp is a folder in memory for the pieces in between.
func File(ctx context.Context, path, ext, tmp string) Result {
	s, err := read(ctx, path, ext, tmp)
	var n nameOnly
	if errors.As(err, &n) {
		return Result{State: Names, Note: string(n)}
	}
	if err != nil {
		return Result{State: Failed, Note: err.Error()}
	}
	s = slices.DeleteFunc(s, func(x Section) bool { return strings.TrimSpace(x.Text) == "" })
	if len(s) == 0 {
		return Result{State: Names, Note: "No words found in it."}
	}
	return Result{State: Read, Sections: s}
}

type nameOnly string

func (n nameOnly) Error() string { return string(n) }

func read(ctx context.Context, path, ext, tmp string) ([]Section, error) {
	switch {
	case ext == "pdf":
		return pdf(ctx, path, tmp)
	case ext == "docx" || ext == "pptx" || ext == "xlsx":
		return office(path, ext)
	case ext == "doc" || ext == "ppt" || ext == "xls" || ext == "odt" || ext == "rtf" || ext == "pages" || ext == "key" || ext == "numbers":
		return nil, nameOnly("An older or unusual format. Save it as PDF to make it searchable.")
	case picture[ext]:
		return photo(ctx, path, ext, tmp)
	case recording[ext]:
		return nil, nameOnly("A recording. Found by its name and date.")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if ext == "html" || ext == "htm" {
		return parts(fetch.Plain(Decode(b))), nil
	}
	if textExt[ext] || looksLikeText(b) {
		return parts(Decode(b)), nil
	}
	return nil, nameOnly("Can't read inside this kind of file, so it's found by its name.")
}

func looksLikeText(b []byte) bool {
	b = b[:min(len(b), 4096)]
	return len(b) > 0 && !bytes.Contains(b, []byte{0}) && utf8.Valid(bytes.ToValidUTF8(b, nil)) && len(bytes.ToValidUTF8(b, nil)) > len(b)*95/100
}

// Decode reads text in the encodings Windows and phones still write.
func Decode(b []byte) string {
	if len(b) >= 2 && ((b[0] == 0xff && b[1] == 0xfe) || (b[0] == 0xfe && b[1] == 0xff)) {
		big := b[0] == 0xfe
		u := make([]uint16, 0, len(b)/2)
		for k := 2; k+1 < len(b); k += 2 {
			if big {
				u = append(u, uint16(b[k])<<8|uint16(b[k+1]))
			} else {
				u = append(u, uint16(b[k+1])<<8|uint16(b[k]))
			}
		}
		return string(utf16.Decode(u))
	}
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	if utf8.Valid(b) {
		return string(b)
	}
	s, _ := charmap.Windows1252.NewDecoder().Bytes(b)
	return string(s)
}

// parts cuts long text into stretches of lines, so a result can say where it was found.
func parts(text string) []Section {
	const size = 60
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if len(lines) <= size {
		return []Section{{"Text", text}}
	}
	var out []Section
	for k := 0; k < len(lines); k += size {
		out = append(out, Section{fmt.Sprintf("Lines %d to %d", k+1, min(k+size, len(lines))), strings.Join(lines[k:min(k+size, len(lines))], "\n")})
	}
	return out
}

func run(ctx context.Context, name string, args ...string) ([]byte, error) {
	c := exec.CommandContext(ctx, name, args...)
	var out, bad bytes.Buffer
	c.Stdout, c.Stderr = &out, &bad
	if err := c.Run(); err != nil {
		return nil, fmt.Errorf("%s: %s", name, strings.TrimSpace(fetch.Cut(bad.String()+" "+err.Error(), 200)))
	}
	return out.Bytes(), nil
}

const scanLimit = 200 // pages read as pictures in one file

func pdf(ctx context.Context, path, tmp string) ([]Section, error) {
	b, err := run(ctx, "pdftotext", "-enc", "UTF-8", path, "-")
	if err != nil {
		if strings.Contains(err.Error(), "ncorrect password") {
			return nil, errors.New("It has its own password.")
		}
		return nil, errors.New("The PDF is broken.")
	}
	var out []Section
	scans := 0
	pages := strings.Split(strings.TrimSuffix(string(b), "\f"), "\f")
	for k, p := range pages {
		p = strings.TrimSpace(p)
		// A page with next to no text is a scan: read it as a picture.
		if letters(p) < 12 && scans < scanLimit {
			scans++
			n := strconv.Itoa(k + 1)
			base := filepath.Join(tmp, "page")
			if _, err := run(ctx, "pdftoppm", "-r", "200", "-gray", "-png", "-singlefile", "-f", n, "-l", n, path, base); err == nil {
				if t, err := ocr(ctx, base+".png"); err == nil && letters(t) > letters(p) {
					p = t
				}
				os.Remove(base + ".png")
			}
		}
		out = append(out, Section{fmt.Sprintf("Page %d", k+1), p})
	}
	return out, ctx.Err()
}

func letters(s string) (n int) {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			n++
		}
	}
	return
}

func ocr(ctx context.Context, path string) (string, error) {
	b, err := run(ctx, "tesseract", path, "-", "-l", "eng+hin", "--psm", "3")
	return strings.TrimSpace(string(b)), err
}

func photo(ctx context.Context, path, ext, tmp string) ([]Section, error) {
	at := path
	if ext != "png" && ext != "jpg" && ext != "jpeg" && ext != "tif" && ext != "tiff" && ext != "bmp" {
		at = filepath.Join(tmp, "photo.png")
		if _, err := run(ctx, "ffmpeg", "-v", "error", "-y", "-i", path, "-frames:v", "1", at); err != nil {
			return nil, nameOnly("A picture this machine can't open. Found by its name.")
		}
		defer os.Remove(at)
	}
	t, err := ocr(ctx, at)
	if err != nil || letters(t) < 8 {
		return nil, nameOnly("A picture without words in it.")
	}
	return []Section{{"Words in the picture", t}}, nil
}

/* ---------------------------------------------------------------- office -- */

const partLimit = 64 << 20 // one piece of an Office file, unpacked

func office(path, kind string) ([]Section, error) {
	z, err := zip.OpenReader(path)
	if err != nil {
		return nil, errors.New("The file is broken.")
	}
	defer z.Close()
	open := func(name string) (*xml.Decoder, func(), error) {
		for _, f := range z.File {
			if f.Name == name {
				r, err := f.Open()
				if err != nil {
					return nil, nil, err
				}
				return xml.NewDecoder(io.LimitReader(r, partLimit)), func() { r.Close() }, nil
			}
		}
		return nil, nil, os.ErrNotExist
	}
	numbered := func(prefix string) []string {
		var out []string
		for _, f := range z.File {
			if strings.HasPrefix(f.Name, prefix) && strings.HasSuffix(f.Name, ".xml") && !strings.Contains(f.Name[len(prefix):], "/") {
				out = append(out, f.Name)
			}
		}
		slices.SortFunc(out, func(a, b string) int {
			n := func(s string) int { v, _ := strconv.Atoi(strings.TrimSuffix(s[len(prefix):], ".xml")); return v }
			return n(a) - n(b)
		})
		return out
	}
	switch kind {
	case "docx":
		d, done, err := open("word/document.xml")
		if err != nil {
			return nil, errors.New("The file is broken.")
		}
		defer done()
		return parts(paragraphs(d)), nil
	case "pptx":
		var out []Section
		for k, n := range numbered("ppt/slides/slide") {
			if d, done, err := open(n); err == nil {
				out = append(out, Section{fmt.Sprintf("Slide %d", k+1), paragraphs(d)})
				done()
			}
		}
		return out, nil
	}
	var shared []string
	if d, done, err := open("xl/sharedStrings.xml"); err == nil {
		shared = sharedStrings(d)
		done()
	}
	var names []string
	if d, done, err := open("xl/workbook.xml"); err == nil {
		for {
			t, err := d.Token()
			if err != nil {
				break
			}
			if e, ok := t.(xml.StartElement); ok && e.Name.Local == "sheet" {
				names = append(names, attr(e, "name"))
			}
		}
		done()
	}
	var out []Section
	for k, n := range numbered("xl/worksheets/sheet") {
		d, done, err := open(n)
		if err != nil {
			continue
		}
		label := fmt.Sprintf("Sheet %d", k+1)
		if k < len(names) && names[k] != "" {
			label = "Sheet " + names[k]
		}
		out = append(out, Section{label, rows(d, shared)})
		done()
	}
	return out, nil
}

func attr(e xml.StartElement, name string) string {
	for _, a := range e.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

func paragraphs(d *xml.Decoder) string {
	var b strings.Builder
	in := false
	for {
		t, err := d.Token()
		if err != nil {
			return strings.TrimSpace(b.String())
		}
		switch e := t.(type) {
		case xml.StartElement:
			in = e.Name.Local == "t"
			if e.Name.Local == "tab" {
				b.WriteByte(' ')
			}
		case xml.EndElement:
			in = false
			if e.Name.Local == "p" {
				b.WriteByte('\n')
			}
		case xml.CharData:
			if in {
				b.Write(e)
			}
		}
	}
}

func sharedStrings(d *xml.Decoder) (out []string) {
	var b strings.Builder
	in := false
	for {
		t, err := d.Token()
		if err != nil {
			return
		}
		switch e := t.(type) {
		case xml.StartElement:
			in = e.Name.Local == "t"
		case xml.EndElement:
			in = false
			if e.Name.Local == "si" {
				out = append(out, b.String())
				b.Reset()
			}
		case xml.CharData:
			if in {
				b.Write(e)
			}
		}
	}
}

func rows(d *xml.Decoder, shared []string) string {
	var b strings.Builder
	var cells []string
	kind, in := "", false
	for {
		t, err := d.Token()
		if err != nil {
			return strings.TrimSpace(b.String())
		}
		switch e := t.(type) {
		case xml.StartElement:
			if e.Name.Local == "c" {
				kind = attr(e, "t")
				cells = append(cells, "")
			}
			in = e.Name.Local == "v" || e.Name.Local == "t"
		case xml.EndElement:
			in = false
			if e.Name.Local == "row" {
				b.WriteString(strings.Join(cells, " | ") + "\n")
				cells = cells[:0]
			}
		case xml.CharData:
			if !in || len(cells) == 0 {
				continue
			}
			v := string(e)
			if kind == "s" {
				if n, err := strconv.Atoi(v); err == nil && n < len(shared) {
					v = shared[n]
				}
			}
			cells[len(cells)-1] += v
		}
	}
}
