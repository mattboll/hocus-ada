package memory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/fakeclaude"
	"github.com/mattboll/hocus-ada/internal/install"
	"github.com/mattboll/hocus-ada/internal/registry"
)

func write(t *testing.T, dir, rel, text string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	os.MkdirAll(filepath.Dir(p), 0o700)
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestDates(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "memory/notes/people/sam.md", `---
type: person
---
# Sam
- [anniversary] yearly 02-29 · said 2026-01-20
- [rent] monthly 31 · said 2026-02-01
- [trip] leaves 2027-01-10 · said 2026-11-02
- [trip] ~~leaves 2027-01-03~~ · replaced 2026-11-02
- [far] 2029-01-01 · said
- [bad] 2026-02-30
not a list line 2027-01-11
`)
	today := time.Date(2026, 11, 15, 10, 0, 0, 0, time.UTC)
	ds, err := Dates(dir, today)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, d := range ds {
		got = append(got, d.Day.Format("2006-01-02")+" "+strings.SplitN(d.Line, " · ", 3)[2])
	}
	want := []string{
		"2026-11-30 [rent] monthly 31 · said 2026-02-01", // a 30-day month: its last day
		"2027-01-10 [trip] leaves 2027-01-10 · said 2026-11-02",
		"2027-02-28 [anniversary] yearly 02-29 · said 2026-01-20", // a common year: the 28th
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if !strings.Contains(ds[0].Line, "[[people/sam]]") {
		t.Errorf("line: %s", ds[0].Line)
	}
	if err := WriteUpcoming(dir, today); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, UpcomingFile))
	if !strings.HasPrefix(string(b), "# Upcoming") || strings.Count(string(b), "\n- ") != 3 {
		t.Errorf("upcoming.md: %s", b)
	}
}

func TestPending(t *testing.T) {
	got := Pending("# Reminders\n\n- 2026-11-12 09:00 · call · sent 2026-11-12 09:00\n- 2026-11-13 09:00 · [bike] pump\n")
	if len(got) != 1 || !strings.Contains(got[0], "pump") {
		t.Errorf("%v", got)
	}
}

func TestTheViewHoldsHerFolderOnly(t *testing.T) {
	fakeclaude.Isolate(t)
	r, err := install.Install(filepath.Join(t.TempDir(), "assistant"))
	if err != nil {
		t.Fatal(err)
	}
	h := r.Paths.Home
	now := time.Date(2026, 11, 15, 10, 0, 0, 0, time.Local)
	write(t, h, YouFile, "# You\n- [rhythm] Works mornings · said 2026-11-01\n")
	write(t, h, MapFile, "# Map\n- [[people/sam]] partner\n")
	write(t, h, "memory/notes/people/sam.md", "# Sam\n- [show] 2026-11-20 · said\n")
	write(t, h, QuestionsFile, "# Questions\n- Which day is the team meeting?\n")
	write(t, h, RemindersFile, "# Reminders\n- 2026-11-12 09:00 · old · sent 2026-11-12 09:00\n- 2026-11-16 09:00 · [general] call the plumber\n")
	write(t, h, ToTellFile, "# To tell\n- 2026-11-16 08:00 · [general] the show is on Friday\n")
	for _, d := range []string{"2026-11-10", "2026-11-11", "2026-11-12", "2026-11-13"} {
		write(t, h, "memory/days/"+d+".md", "# "+d+"\nsummary of "+d+"\n")
	}
	write(t, h, "memory/skills/price-check.md", "description: check a price\nreads: web shop.example\nschedule: Mon 08:00\nform:\n  price: amount\n")
	write(t, h, "memory/skills/sort.md", "description: sort files\nreads: files ~/Downloads/*.pdf\nform:\n  kind: choice [a, b]\n")
	registry.Open(h).Record(registry.Entry{At: now.Add(-time.Hour), From: registry.Mission, Name: "price-check", Values: map[string]any{"price": "12.50 EUR"}})
	write(t, h, "settings/resources.json", `{"team-box": {"server": "mail", "id": "box-7", "read": "outside", "write": "click"}}`)
	write(t, h, "inbox/received.txt", "A RECEIVED DOCUMENT")
	os.MkdirAll(r.Paths.Outside, 0o700)
	write(t, r.Paths.Outside, "2026/11/2026-11-15.md", "A READER WROTE THIS")

	v := View(r.Paths, now)
	order := []string{
		"Works mornings", "partner", "2026-11-20 · [[people/sam]]",
		"price-check · Mon 08:00 · check a price · last: ", `{"price":"12.50 EUR"}`,
		"Skills refused", "- sort (memory/skills/sort.md)",
		"team-box · on mail · id box-7 · read as outside content",
		"team meeting", "call the plumber", "the show is on Friday",
		"summary of 2026-11-11", "summary of 2026-11-13",
	}
	at := 0
	for _, w := range order {
		i := strings.Index(v[at:], w)
		if i < 0 {
			t.Fatalf("the view lacks %q after position %d:\n%s", w, at, v)
		}
		at += i
	}
	for _, not := range []string{"summary of 2026-11-10", "· old ·", "sort files", "RECEIVED DOCUMENT", "READER WROTE"} {
		if strings.Contains(v, not) {
			t.Errorf("the view holds %q", not)
		}
	}
}
