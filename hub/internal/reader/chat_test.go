package reader

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

func lines(m []Message) (out []string) {
	for _, x := range m {
		out = append(out, fmt.Sprintf("%s|%s|%s|%s", time.Unix(x.At, 0).UTC().Format("2006-01-02 15:04"), x.Who, x.Text, x.File+x.Gone))
	}
	return
}

func same(t *testing.T, raw string, want ...string) {
	t.Helper()
	if got := lines(Chat(raw)); !reflect.DeepEqual(got, want) {
		t.Errorf("\n got %q\nwant %q", got, want)
	}
}

func TestIPhoneExport(t *testing.T) {
	same(t, "[05/12/26, 9:04:10\u202fPM] Hostel: \u200eMessages and calls are end-to-end encrypted.\r\n[05/12/26, 9:05:10\u202fPM] Aman: kal ka plan?\n2 baje\n\u200e[13/12/26, 12:01:00\u202fAM] Riya: \u200e<attached: 00000012-PHOTO-2026-12-13-00-01-00.jpg>\n[13/12/26, 12:02:00\u202fPM] \u200eAman added Dev",
		"2026-12-05 21:05|Aman|kal ka plan?\n2 baje|", "2026-12-13 00:01|Riya||00000012-PHOTO-2026-12-13-00-01-00.jpg", "2026-12-13 12:02||Aman added Dev|")
}

func TestAndroidExport(t *testing.T) {
	same(t, "28/12/2026, 21:04 - Mum: Khana kha liya?\n28/12/2026, 21:05 - Me: haan: abhi\n28/12/2026, 21:06 - Mum: <Media omitted>\n28/12/2026, 21:07 - Me: IMG-20261228-WA0001.jpg (file attached)\n28/12/2026, 21:08 - Mum changed the group name to: x",
		"2026-12-28 21:04|Mum|Khana kha liya?|", "2026-12-28 21:05|Me|haan: abhi|", "2026-12-28 21:06|Mum||media", "2026-12-28 21:07|Me||IMG-20261228-WA0001.jpg", "2026-12-28 21:08||Mum changed the group name to: x|")
	same(t, "28/12/26, 12:04 am - A: x", "2026-12-28 00:04|A|x|")
}

func TestMonthFirstIsNoticed(t *testing.T) {
	same(t, "5/6/26, 10:00 AM - A: x\n5/28/26, 10:00 AM - A: y", "2026-05-06 10:00|A|x|", "2026-05-28 10:00|A|y|")
	same(t, "5/6/26, 10:00 AM - A: x", "2026-06-05 10:00|A|x|")
	same(t, "2026-12-05, 10:00 - A: x", "2026-12-05 10:00|A|x|")
}

func TestADateInsideAMessage(t *testing.T) {
	if n := len(Chat("[05/12/26, 9:05:10 PM] A: dates\n12/12/26, 10:30 - exam\nok")); n != 1 {
		t.Errorf("%d messages", n)
	}
	if n := len(Chat("hello\nworld")); n != 0 {
		t.Errorf("%d messages in a note", n)
	}
}

func TestANewerExportAddsOnlyWhatIsNew(t *testing.T) {
	old := Chat("1/12/26, 10:00 - A: hi\n1/12/26, 10:00 - A: hi\n1/12/26, 10:01 - B: yo")
	next := Chat("1/12/26, 10:00 - A: hi\n1/12/26, 10:00 - A: hi\n1/12/26, 10:01 - B: yo\n2/12/26, 09:00 - A: new")
	all, added := Merge(old, next)
	if added != 1 || len(all) != 4 || all[3].Text != "new" {
		t.Fatalf("added %d, now %q", added, lines(all))
	}
	if _, added := Merge(all, next); added != 0 {
		t.Fatalf("added %d the second time", added)
	}
}

func TestALongChat(t *testing.T) {
	var b strings.Builder
	for k := range 50000 {
		fmt.Fprintf(&b, "%s - P%d: message %d\n", time.Date(2025, 1, 1, 0, k, 0, 0, time.UTC).Format("02/01/2006, 15:04"), k%3, k)
	}
	at := time.Now()
	if n := len(Chat(b.String())); n != 50000 {
		t.Fatalf("%d messages", n)
	}
	if d := time.Since(at); d > 2*time.Second {
		t.Errorf("took %v", d)
	}
}
