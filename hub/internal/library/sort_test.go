package library

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

const gb, mb = int64(1e9), int64(1e6)

type f struct {
	path string
	size int64
}

func run(l ...f) Sorted {
	var e []Entry
	for _, x := range l {
		e = append(e, Entry{x.path, x.size})
	}
	return Sort(e)
}

func works(s Sorted) (out []string) {
	for _, w := range s.Works {
		out = append(out, fmt.Sprintf("%s|%s|%d|%d", w.Kind, w.Title, w.Year, len(w.Parts)))
	}
	return
}

func want(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("\n got %v\nwant %v", got, want)
	}
}

func TestFilmNames(t *testing.T) {
	for in, out := range map[string]string{
		"Night.Train.1978.Hindi.720p.BluRay.x264":                      "Night Train|1978|720p|Hindi",
		"Snake in the Eagle's Shadow (1978) [Hindi + Cantonese] 1080p": "Snake in the Eagle's Shadow|1978|1080p|Hindi+Cantonese",
		"2001.A.Space.Odyssey.1968.2160p":                              "2001 A Space Odyssey|1968|4K|",
		"Blade Runner 2049 (2017)":                                     "Blade Runner 2049|2017||",
		"1917":                                                         "1917|0||",
		"1917 (2019)":                                                  "1917|2019||",
		"Charlotte's Web 1973":                                         "Charlotte's Web|1973||",
		"Hindi Medium 2017 WEB-DL":                                     "Hindi Medium|2017||",
		"English Vinglish 720p":                                        "English Vinglish|0|720p|",
		"www.site.com - Andhadhun.2018.1080p":                          "Andhadhun|2018|1080p|",
		"Night Train Hindi Dubbed":                                     "Night Train|0||Hindi",
		"[Group] Dangal_2016_1080p_WEB-DL":                             "Dangal|2016|1080p|",
		"3 Idiots":                                                     "3 Idiots|0||",
	} {
		n := readName(in)
		want(t, fmt.Sprintf("%s|%d|%s|%s", n.title, n.year, n.quality, strings.Join(n.langs, "+")), out)
	}
}

func TestOneSeriesHoweverItsFilesAreNamed(t *testing.T) {
	r := run(
		f{"Series/The Long Night Shift/Season 1/The.Long.Night.Shift.S01E01.Pilot.720p.mkv", gb / 3}, f{"Series/The Long Night Shift/Season 1/TBBT S01E02.mkv", gb / 3},
		f{"Series/The Long Night Shift/Season 2/01 - The Broken Kettle.mkv", gb / 3}, f{"Series/The Long Night Shift/Season 2/2x02 The Second Key.mkv", gb / 3},
		f{"Series/The Long Night Shift/Season 2/2x02 The Second Key.en.srt", 9000})
	want(t, works(r), []string{"series|The Long Night Shift|0|4"})
	var got []string
	for _, p := range r.Works[0].Parts {
		got = append(got, fmt.Sprintf("%d.%d %s %d", p.Season, p.Episode, p.Title, len(p.Subs)))
	}
	want(t, got, []string{"1.1 Pilot 0", "1.2 Episode 2 0", "2.1 The Broken Kettle 0", "2.2 The Second Key 1"})
}

func TestSeriesSideBySide(t *testing.T) {
	want(t, works(run(f{"dl/Panchayat.S02E01.1080p.mkv", gb}, f{"dl/Panchayat.S02E02.1080p.mkv", gb}, f{"dl/Kota Factory S01E01.mkv", gb}, f{"dl/Kota Factory/Episode 3.mp4", gb})), []string{"series|Kota Factory|0|2", "series|Panchayat|0|2"})
}

func TestTheFolderNamesTheFilm(t *testing.T) {
	want(t, works(run(f{"Movies/Night Train (1978)/movie.mkv", gb})), []string{"film|Night Train|1978|1"})
	want(t, works(run(f{"Movies/Sholay (1975)/Sholay CD1.avi", gb}, f{"Movies/Sholay (1975)/Sholay CD2.avi", gb})), []string{"film|Sholay|1975|2"})
}

func TestAlbumsArtistsAndLooseSongs(t *testing.T) {
	r := run(f{"Music/The Example Band/Four/01 First Song.mp3", 9 * mb}, f{"Music/The Example Band/Four/06 - Sixth Song.mp3", 9 * mb}, f{"Music/Some Singer - Softly.mp3", 8 * mb}, f{"Music/Evening Song.mp3", 5 * mb})
	var got []string
	for _, w := range r.Works {
		for _, p := range w.Parts {
			got = append(got, w.Title+"/"+p.By+"/"+p.Title)
		}
	}
	want(t, got, []string{"Four/The Example Band/First Song", "Four/The Example Band/Sixth Song", "Loose songs//Evening Song", "Loose songs/Some Singer/Softly"})
}

func TestWhatLiesBesideAFilm(t *testing.T) {
	r := run(f{"F/The General (1926)/The.General.1926.mkv", gb}, f{"F/The General (1926)/The.General.1926.srt", 1e5}, f{"F/The General (1926)/Subs/hi.srt", 1e5}, f{"F/The General (1926)/poster.jpg", 2e5}, f{"F/The General (1926)/sample.mkv", 2e7}, f{"F/.DS_Store", 6e3})
	if len(r.Works) != 1 || len(r.Works[0].Parts[0].Subs) != 2 || r.Works[0].Cover == nil || len(r.Docs) != 0 || len(r.Left) != 2 {
		t.Fatalf("%+v", r)
	}
}

func TestOwnClipsAreNotFilms(t *testing.T) {
	r := run(f{"P/IMG_2041.MOV", 90 * mb}, f{"P/VID_20261212.mp4", 400 * mb}, f{"P/goa trip.mp4", 80 * mb}, f{"P/New Recording 4.m4a", mb}, f{"P/IMG_2042.HEIC", 2 * mb})
	if len(r.Works) != 0 || len(r.Docs) != 5 {
		t.Fatalf("%+v", r)
	}
}

func TestAChatKeepsItsPictures(t *testing.T) {
	r := run(f{"X/WhatsApp Chat - Hostel group/_chat.txt", 1e5}, f{"X/WhatsApp Chat - Hostel group/00000012-PHOTO-2026-12-01-10-00-00.jpg", 1e5}, f{"X/WhatsApp Chat - Hostel group/00000013-VIDEO-2026-12-01-10-00-00.mp4", 9e6}, f{"X/WhatsApp Chat with Mum.txt", 1e4}, f{"X/IMG-20261201-WA0003.jpg", 1e5}, f{"X/notes.txt", 100}, f{"X/WhatsApp Chat - Lab.zip", 1e6})
	var got []string
	for _, d := range r.Docs {
		got = append(got, fmt.Sprintf("%s|%s|%d", d.Kind, d.Title, len(d.Files)))
	}
	want(t, got, []string{"chat|Hostel group|2", "chat|Lab|0", "chat|Mum|1", "document|notes.txt|0"})
	if len(r.Works) != 0 {
		t.Fatal("a chat's video became a film")
	}
}
