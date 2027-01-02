package clock

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/event"
	"github.com/mattboll/hocus-ada/internal/fakeclaude"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/install"
	"github.com/mattboll/hocus-ada/internal/journal"
	"github.com/mattboll/hocus-ada/internal/thread"
)

type harness struct {
	k       *Clock
	now     time.Time
	posts   []door.Command
	notes   []string
	started []string
}

func setup(t *testing.T) *harness {
	t.Helper()
	fakeclaude.Isolate(t)
	r, err := install.Install(filepath.Join(t.TempDir(), "assistant"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := home.ReadConfig(r.Paths.Home)
	if err != nil {
		t.Fatal(err)
	}
	c.Language = "en"
	c.Doors = []string{"fake"}
	c.Schedule = map[string]string{}
	h := &harness{now: time.Date(2026, 11, 12, 9, 0, 0, 0, time.Local)}
	h.k = &Clock{Paths: r.Paths, Config: c, Now: func() time.Time { return h.now }}
	h.k.Post = func(c door.Command) error { h.posts = append(h.posts, c); return nil }
	h.k.Notify = func(title, text, th string) error { h.notes = append(h.notes, th+": "+text); return nil }
	h.k.Start = func(kind, name string) error {
		h.started = append(h.started, strings.TrimSpace(kind+" "+name))
		return nil
	}
	thread.Set(r.Paths.Home, "bike", "Bike", nil)
	return h
}

func (h *harness) write(t *testing.T, rel, text string) {
	t.Helper()
	p := filepath.Join(h.k.Paths.Home, rel)
	os.MkdirAll(filepath.Dir(p), 0o700)
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (h *harness) read(rel string) string {
	b, _ := os.ReadFile(filepath.Join(h.k.Paths.Home, rel))
	return string(b)
}

func yours(t *testing.T, p home.Paths) string {
	var sb strings.Builder
	journal.Print(&sb, journal.OpenYours(p).Dir(), time.Time{})
	return sb.String()
}

func TestDueRemindersAreShownOnce(t *testing.T) {
	h := setup(t)
	h.write(t, "memory/reminders.md", "# Reminders\n\n"+
		"- 2026-11-12 08:55 · [bike] **Pump the tyres** before the ride\n"+
		"- 2026-11-12 08:30 · call the plumber\n"+
		"- 2026-11-12 10:00 · [bike] not yet\n"+
		"- 2026-11-11 08:00 · old · sent 2026-11-11 08:00\n"+
		"- someday · not a date\n")
	h.write(t, "memory/to-tell.md", "# To tell\n\n- 2026-11-12 09:00 · [nowhere] the show is on Friday\n")
	if err := h.k.Tick(); err != nil {
		t.Fatal(err)
	}
	if len(h.posts) != 3 {
		t.Fatalf("posts: %+v", h.posts)
	}
	byText := map[string]door.Command{}
	for _, c := range h.posts {
		byText[c.Headline] = c
	}
	if c := byText["Pump the tyres"]; c.Thread != "bike" || c.Title != "Bike" || strings.Contains(c.Text, "(late)") {
		t.Errorf("a reminder in its thread: %+v", c)
	}
	if c := byText["call the plumber (late)"]; c.Thread != "general" {
		t.Errorf("a late reminder in the general thread: %+v", byText)
	}
	if c := byText["the show is on Friday"]; c.Thread != "general" {
		t.Errorf("an unknown thread goes to the general one: %+v", c)
	}
	r := h.read("memory/reminders.md")
	if strings.Count(r, "· sent 2026-11-12 09:00") != 2 || strings.Contains(r, "not yet · sent") || !strings.Contains(r, "- someday · not a date\n") {
		t.Errorf("reminders.md:\n%s", r)
	}
	j := yours(t, h.k.Paths)
	if !strings.Contains(j, "clock · bike\nShown: **Pump the tyres** before the ride") {
		t.Errorf("your journal:\n%s", j)
	}
	if !strings.Contains(h.read("memory/upcoming.md"), "# Upcoming") {
		t.Error("nothing ran after the write")
	}
	h.k.Tick()
	if len(h.posts) != 3 {
		t.Errorf("a second tick showed again: %d posts", len(h.posts))
	}
	// Without a door: a notification.
	h.k.Config.Doors = nil
	h.now = h.now.Add(2 * time.Hour)
	h.k.Tick()
	if len(h.notes) != 1 || h.notes[0] != "bike: not yet (late)" {
		t.Errorf("notifications: %v", h.notes)
	}
}

func TestAnExchangeHoldsTheReminders(t *testing.T) {
	h := setup(t)
	h.write(t, "memory/reminders.md", "- 2026-11-12 08:55 · now\n")
	unlock, err := lockExchange(h.k.Paths)
	if err != nil {
		t.Fatal(err)
	}
	h.k.Tick()
	if len(h.posts) != 0 {
		t.Error("a reminder was shown while an exchange held her folder")
	}
	unlock()
	h.k.Tick()
	if len(h.posts) != 1 {
		t.Error("the reminder was not shown at the next tick")
	}
}

func TestJobsStartWhenDue(t *testing.T) {
	h := setup(t)
	h.k.Config.Schedule = map[string]string{"dream": "*-*-* 03:00", "watch": "*-*-* 09:30", "imagine": ""}
	h.write(t, "memory/skills/price-check.md", "description: check a price\nreads: web shop.example\nschedule: *-*-* 09:10\nform:\n  price: amount\n")
	h.write(t, "settings/routines.json", `{"bills": {"text": "Check the bills.", "schedule": "*-*-* 09:12"}}`)
	h.k.Tick()
	if len(h.started) != 0 {
		t.Fatalf("a first tick started %v", h.started)
	}
	h.now = time.Date(2026, 11, 12, 9, 15, 0, 0, time.Local)
	h.k.Tick()
	h.k.Tick()
	if strings.Join(h.started, ",") != "mission price-check,routine bills" {
		t.Fatalf("started %v", h.started)
	}
	h.now = time.Date(2026, 11, 13, 3, 1, 0, 0, time.Local)
	h.k.Tick()
	if strings.Join(h.started[2:], ",") != "dream,watch" {
		t.Errorf("started %v", h.started)
	}
	// A changed schedule starts over from now; a mission whose skill is gone is forgotten.
	h.k.Config.Schedule["watch"] = "*-*-* 04:00"
	os.Remove(filepath.Join(h.k.Paths.Home, "memory/skills/price-check.md"))
	os.Remove(filepath.Join(h.k.Paths.Home, "settings/routines.json"))
	h.started = nil
	h.now = h.now.Add(2 * time.Hour)
	h.k.Tick()
	if len(h.started) != 0 {
		t.Errorf("started %v", h.started)
	}
	s, _ := LoadState(h.k.Paths)
	for key := range s.Next {
		if strings.Contains(key, "price-check") || strings.Contains(key, "09:30") {
			t.Errorf("the state keeps %s", key)
		}
	}
	h.now = h.now.AddDate(0, 0, 1)
	h.k.Tick()
	if strings.Join(h.started, ",") != "dream,watch" {
		t.Errorf("started %v", h.started)
	}
}

func TestTheDigestWaitsForQuiet(t *testing.T) {
	h := setup(t)
	y := journal.OpenYours(h.k.Paths)
	y.Append(h.now.Add(-30*time.Minute), "you · bike", "Sam's show is on Friday.")
	y.Append(h.now.Add(-10*time.Minute), "her · bike", "Noted.")
	h.k.Tick()
	if len(h.started) != 0 {
		t.Fatalf("the digest started %v before the quiet", h.started)
	}
	h.now = h.now.Add(15 * time.Minute)
	h.k.Tick()
	h.k.Tick()
	if strings.Join(h.started, ",") != "digest" {
		t.Errorf("started %v", h.started)
	}
	// Her own lines alone do not call for a digest.
	y.Append(h.now.Add(time.Minute), "her · bike", "One more thing.")
	h.now = h.now.Add(time.Hour)
	h.k.Tick()
	if len(h.started) != 1 {
		t.Errorf("started %v", h.started)
	}
}

// A project with a standing instruction is read on its forge every few minutes; one without is
// never read (#103).
func TestAProjectsForgeIsReadEveryFewMinutes(t *testing.T) {
	h := setup(t)
	work := t.TempDir()
	h.write(t, "settings/projects.json", `{"app": {"path": "`+work+`", "branch": "main", "domains": [], "allow": {}, "max_turns": 5, "minutes": 5, "budget": 1, "on": {"ci_failed": "Fix it."}},
	"quiet": {"path": "`+work+`", "branch": "main", "domains": [], "allow": {}, "max_turns": 5, "minutes": 5, "budget": 1}}`)
	h.k.Tick()
	h.now = h.now.Add(event.Every)
	h.k.Tick()
	if strings.Join(h.started, ",") != "events app" {
		t.Errorf("started %v", h.started)
	}
}

func TestADesignationIsLookedForEveryFewMinutes(t *testing.T) {
	h := setup(t)
	h.write(t, "settings/designations.json", `{"labelled": {"server": "mail", "tool": "search", "items": "a[]", "id": "id", "every": 5}}`)
	h.k.Tick()
	h.now = h.now.Add(4 * time.Minute)
	h.k.Tick()
	if len(h.started) != 0 {
		t.Fatalf("started %v", h.started)
	}
	h.now = h.now.Add(time.Minute)
	h.k.Tick()
	h.now = h.now.Add(5 * time.Minute)
	h.k.Tick()
	if strings.Join(h.started, ",") != "designate labelled,designate labelled" {
		t.Errorf("started %v", h.started)
	}
	// A designation is the person's gesture: over budget, it still runs; one that finds nothing
	// new writes nothing.
	os.MkdirAll(h.k.Paths.State, 0o700)
	os.WriteFile(filepath.Join(h.k.Paths.State, "costs.tsv"), []byte(h.now.Format(time.RFC3339)+"\tdream\t5.0000\t60\tbackground\n"), 0o600)
	h.k.Config.DailyBudgetUSD = 2
	ran := 0
	kinds := map[string]RunFunc{Designate: func(context.Context, string) (Report, error) {
		ran++
		return Report{State: "nothing to do", Quiet: true}, nil
	}}
	h.k.Run(context.Background(), Designate, "labelled", kinds)
	if ran != 1 || strings.Contains(yours(t, h.k.Paths), "designate") {
		t.Errorf("ran %d\n%s", ran, yours(t, h.k.Paths))
	}
}

func TestRunWritesItsStateAndHoldsTheBudget(t *testing.T) {
	h := setup(t)
	kinds := map[string]RunFunc{
		"dream": func(context.Context, string) (Report, error) {
			return Report{State: "done", Line: "Summarized one day.", Cost: 0.25}, nil
		},
		"mission": func(_ context.Context, name string) (Report, error) {
			return Report{}, errors.New("failed for " + name)
		},
	}
	if err := h.k.Run(context.Background(), "dream", "", kinds); err != nil {
		t.Fatal(err)
	}
	if err := h.k.Run(context.Background(), "mission", "price-check", kinds); err == nil {
		t.Error("a failed run returned no error")
	}
	if h.k.Run(context.Background(), "nothing", "", kinds) == nil {
		t.Error("an unknown kind ran")
	}
	j := yours(t, h.k.Paths)
	for _, want := range []string{"run dream\ndone.\nSummarized one day.\nEstimated cost: 0.250 $.", "run mission price-check\nfailed."} {
		if !strings.Contains(j, want) {
			t.Errorf("your journal lacks %q:\n%s", want, j)
		}
	}
	if strings.Contains(j, "failed for") {
		t.Error("an error's text went to your journal")
	}
	// Over budget: nothing starts.
	os.MkdirAll(h.k.Paths.State, 0o700)
	os.WriteFile(filepath.Join(h.k.Paths.State, "costs.tsv"), []byte(h.now.Format(time.RFC3339)+"\tdream\t5.0000\t60\tbackground\n"), 0o600)
	h.k.Config.DailyBudgetUSD = 2
	ran := false
	kinds["dream"] = func(context.Context, string) (Report, error) { ran = true; return Report{}, nil }
	h.k.Run(context.Background(), "dream", "", kinds)
	if ran || !strings.Contains(yours(t, h.k.Paths), "Not started: the daily budget is reached (2.00 $).") {
		t.Errorf("over budget: ran %v\n%s", ran, yours(t, h.k.Paths))
	}
}

func lockExchange(p home.Paths) (func(), error) {
	return lockFile(filepath.Join(p.State, "exchange.lock"), true)
}

func TestImprovingStartsAfterADreamWhenDue(t *testing.T) {
	h := setup(t)
	ok := map[string]RunFunc{"dream": func(context.Context, string) (Report, error) { return Report{State: "done"}, nil }}
	failed := map[string]RunFunc{"dream": func(context.Context, string) (Report, error) { return Report{}, errors.New("x") }}
	improving := func() int {
		n := 0
		for _, s := range h.started {
			if s == Improve {
				n++
			}
		}
		return n
	}
	h.k.Run(context.Background(), "dream", "", ok)
	if improving() != 1 {
		t.Fatalf("the first dream: %v", h.started)
	}
	h.now = h.now.Add(10 * time.Hour)
	h.k.Run(context.Background(), "dream", "", ok)
	if improving() != 1 {
		t.Errorf("the same day: %v", h.started)
	}
	h.now = h.now.Add(20 * time.Hour)
	h.k.Run(context.Background(), "dream", "", failed)
	if improving() != 1 {
		t.Errorf("after a failed dream: %v", h.started)
	}
	h.k.Run(context.Background(), "dream", "", ok)
	if improving() != 2 {
		t.Errorf("the next night: %v", h.started)
	}
	s, _ := LoadState(h.k.Paths)
	if s.ImproveFirst.IsZero() || !s.LastImprove.Equal(h.now) {
		t.Errorf("state: %+v", s)
	}
}
