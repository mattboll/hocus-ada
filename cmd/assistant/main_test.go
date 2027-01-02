package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/fakeclaude"
	"github.com/mattboll/hocus-ada/internal/fakedoor"
	"github.com/mattboll/hocus-ada/internal/fakemcp"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/journal"
)

func TestMain(m *testing.M) {
	fakedoor.Main()
	fakeclaude.Main()
	fakemcp.Main()
	os.Exit(m.Run())
}

func call(args ...string) (int, string, string) {
	var out, errOut strings.Builder
	code := run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestHelpAndVersion(t *testing.T) {
	fakeclaude.Isolate(t) // no command may reach the person's own folder
	code, out, _ := call("help")
	for _, c := range []string{"install", "chat", "threads", "status", "door", "clock", "tools", "journal", "version", "help"} {
		if !strings.Contains(out, "  "+c+" ") {
			t.Errorf("help lacks %s", c)
		}
	}
	if code != 0 {
		t.Errorf("help: %d", code)
	}
	if code, out, _ := call("version"); code != 0 || !strings.HasPrefix(out, "assistant ") {
		t.Errorf("version: %d %q", code, out)
	}
	if code, _, _ := call("nonsense"); code != 2 {
		t.Errorf("unknown command: %d", code)
	}
}

func TestInstallAndJournal(t *testing.T) {
	fakeclaude.Isolate(t)
	dir := filepath.Join(t.TempDir(), "assistant")
	if code, out, e := call("install", dir); code != 0 || !strings.Contains(out, "ready") {
		t.Fatalf("install: %d %q %q", code, out, e)
	}
	if code, out, _ := call("install", dir); code != 0 || !strings.Contains(out, "nothing changed") {
		t.Errorf("install again: %d %q", code, out)
	}
	p, err := home.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	journal.OpenYours(p).Append(mustDay(t, "2026-02-03"), "you", "Mine.")
	journal.OpenOutside(p).Append(mustDay(t, "2026-02-03"), "a reader", "From outside.")
	code, out, e := call("journal", "--since", "2026-02-01", dir)
	if code != 0 || !strings.Contains(out, "Mine.") || strings.Contains(out, "From outside.") {
		t.Errorf("journal: %d %q %q", code, out, e)
	}
	code, out, _ = call("journal", "--outside", "--since", "2026-02-01", dir)
	if code != 0 || !strings.Contains(out, "From outside.") || strings.Contains(out, "Mine.") {
		t.Errorf("journal --outside: %d %q", code, out)
	}
	if code, _, _ := call("journal", "--since", "yesterday", dir); code != 2 {
		t.Errorf("a bad day: %d", code)
	}
	if code, _, e := call("journal", t.TempDir()); code != 1 || !strings.Contains(e, "not an assistant") {
		t.Errorf("journal of a foreign folder: %d %q", code, e)
	}
	foreign := t.TempDir()
	os.WriteFile(filepath.Join(foreign, "x"), nil, 0o600)
	if code, _, _ := call("install", foreign); code != 1 {
		t.Errorf("install into a foreign folder: %d", code)
	}
}

func mustDay(t *testing.T, s string) time.Time {
	t.Helper()
	d, err := time.ParseInLocation("2006-01-02", s, time.Local)
	if err != nil {
		t.Fatal(err)
	}
	return d.Add(9 * time.Hour)
}

func TestDoorSetup(t *testing.T) {
	fakeclaude.Isolate(t)
	d := fakedoor.Install(t)
	var calls []string
	systemctl = func(args ...string) error { calls = append(calls, strings.Join(args, " ")); return nil }
	dir := filepath.Join(t.TempDir(), "assistant")
	call("install", dir)
	os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"language": "en", "colour": "kept"}`), 0o600)
	if code, out, e := call("door", "fake", "setup", dir); code != 0 {
		t.Fatalf("door setup: %d %q %q", code, out, e)
	}
	p, _ := home.Open(dir)
	if d.SetUp() != p.DoorConfig {
		t.Errorf("the door's setup was given %q", d.SetUp())
	}
	c, err := home.ReadConfig(dir)
	b, _ := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil || len(c.Doors) != 1 || c.Doors[0] != "fake" || !strings.Contains(string(b), `"colour": "kept"`) {
		t.Errorf("config: %+v %v %s", c.Doors, err, b)
	}
	call("door", "fake", "setup", dir)
	if c, _ := home.ReadConfig(dir); len(c.Doors) != 1 {
		t.Errorf("a door added twice: %v", c.Doors)
	}
	unit, err := os.ReadFile(filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "systemd", "user", "assistant-doors.service"))
	if err != nil || !strings.Contains(string(unit), "serve \""+dir+"\"") {
		t.Errorf("unit: %s %v", unit, err)
	}
	if len(calls) < 3 || calls[0] != "daemon-reload" || calls[2] != "restart assistant-doors.service" {
		t.Errorf("systemctl: %v", calls)
	}
	if code, _, _ := call("door", "nothing", "setup", dir); code != 1 {
		t.Error("an unknown door was set up")
	}
	// Installed again without the door's setup.
	calls, setups := nil, d.SetUp()
	if code, out, e := call("door", "install", "--replace", dir); code != 0 || !strings.Contains(out, "installed again") {
		t.Fatalf("door install: %d %q %q", code, out, e)
	}
	if d.SetUp() != setups || len(calls) != 3 || calls[2] != "restart assistant-doors.service" {
		t.Errorf("install: setup %q, systemctl %v", d.SetUp(), calls)
	}
}

func TestChatThreadsStatus(t *testing.T) {
	fakeclaude.Isolate(t)
	f := fakeclaude.Install(t, fakeclaude.Script{Result: "Noted.", CostUSD: 0.05})
	dir := filepath.Join(t.TempDir(), "assistant")
	call("install", dir)
	os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"language": "en"}`), 0o600)
	p, _ := home.Open(dir)
	// She wrote while the person was away: an answer, and a reader's message.
	journal.OpenYours(p).Append(time.Now().Add(-time.Hour), "her · general", "Your reminder: call back.")
	journal.OpenOutside(p).Append(time.Now().Add(-time.Hour), "Web reader · general", "The page says the offer ends Sunday.")
	stdin = strings.NewReader("First message\n\nSecond message\n")
	defer func() { stdin = os.Stdin }()
	code, out, e := call("chat", dir)
	if code != 0 {
		t.Fatalf("chat: %d %q", code, e)
	}
	shown := strings.Index(out, "Your reminder: call back.")
	if shown < 0 || !strings.Contains(out, "offer ends Sunday") || strings.Count(out, "Noted.") != 2 {
		t.Errorf("chat output:\n%s", out)
	}
	calls := f.Calls(t)
	if len(calls) != 2 {
		t.Fatalf("%d runs", len(calls))
	}
	first, _ := calls[0].Flag("--session-id")
	again, _ := calls[1].Flag("--resume")
	if first == "" || again != first {
		t.Errorf("two messages, not one session: %v / %v", calls[0].Args, calls[1].Args)
	}
	for _, c := range calls {
		if strings.Contains(c.Stdin, "offer ends Sunday") {
			t.Errorf("a reader's text reached the operator: %s", c.Stdin)
		}
	}
	if !strings.Contains(calls[0].Stdin, "First message") || !strings.Contains(calls[1].Stdin, "Second message") {
		t.Error("the messages did not reach her")
	}
	if p, _ := calls[0].Flag("--permission-mode"); p != "auto" {
		t.Errorf("her turn is not in auto mode: %q", p)
	}
	var mine strings.Builder
	journal.Print(&mine, filepath.Join(dir, "journal"), time.Now().AddDate(0, 0, -1))
	for _, want := range []string{"you · general\nFirst message", "her · general\nNoted."} {
		if !strings.Contains(mine.String(), want) {
			t.Errorf("your journal lacks %q", want)
		}
	}
	// Read now: nothing shown next time.
	stdin = strings.NewReader("")
	if _, out, _ := call("chat", "general", dir); strings.Contains(out, "call back") {
		t.Error("what was read is shown again")
	}
	if code, _, e := call("chat", "nothing", dir); code != 1 || !strings.Contains(e, "no thread") {
		t.Errorf("an unknown thread: %d %q", code, e)
	}
	if code, out, _ := call("threads", dir); code != 0 || !strings.Contains(out, "general") || !strings.Contains(out, "open") {
		t.Errorf("threads: %q", out)
	}
	if code, out, _ := call("status", dir); code != 0 || !strings.Contains(out, "conversations 0.10 $") ||
		!strings.Contains(out, "of 2.00 $") || !strings.Contains(out, "alert at 3.00 $") {
		t.Errorf("status: %q", out)
	}
	// A skill of the person's data is listed, to remove; nothing is deleted.
	sort := filepath.Join(dir, "memory", "skills", "sort.md")
	os.MkdirAll(filepath.Dir(sort), 0o700)
	os.WriteFile(sort, []byte("description: sort files\nreads: files ~/Downloads/*.pdf\nform:\n  kind: choice [a, b]\n"), 0o600)
	if _, out, _ := call("status", dir); !strings.Contains(out, "Skills refused, to remove: she now reads your data and sends herself") || !strings.Contains(out, sort) {
		t.Errorf("status with a skill of the person's data: %q", out)
	}
	// 0 is no limit and no alert, not a budget of nothing.
	os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"daily_budget_usd": 0, "conversation_alert_usd": 0}`), 0o600)
	if _, out, _ := call("status", dir); !strings.Contains(out, "no limit") || !strings.Contains(out, "(no alert)") || strings.Contains(out, "0.00 $;") {
		t.Errorf("status with 0: %q", out)
	}
}

func TestClockInstallLeavesAnotherAssistantAlone(t *testing.T) {
	fakeclaude.Isolate(t)
	var calls []string
	systemctl = func(args ...string) error { calls = append(calls, strings.Join(args, " ")); return nil }
	dir := filepath.Join(t.TempDir(), "assistant")
	call("install", dir)
	units := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "systemd", "user")
	if code, out, e := call("clock", "install", dir); code != 0 {
		t.Fatalf("clock install: %d %q %q", code, out, e)
	}
	service, _ := os.ReadFile(filepath.Join(units, "assistant-clock.service"))
	timer, _ := os.ReadFile(filepath.Join(units, "assistant-clock.timer"))
	if !strings.Contains(string(service), "clock \""+dir+"\"") || !strings.Contains(string(timer), "Persistent=true") {
		t.Errorf("units:\n%s\n%s", service, timer)
	}
	if len(calls) != 2 || calls[1] != "enable --now assistant-clock.timer" {
		t.Errorf("systemctl: %v", calls)
	}
	// Installing again for the same folder is fine; for another folder it is refused.
	if code, _, e := call("clock", "install", dir); code != 0 {
		t.Errorf("the same folder again: %q", e)
	}
	other := filepath.Join(t.TempDir(), "other")
	call("install", other)
	if code, _, e := call("clock", "install", other); code != 1 || !strings.Contains(e, "leaving it alone") {
		t.Errorf("another folder: %d %q", code, e)
	}
	if b, _ := os.ReadFile(filepath.Join(units, "assistant-clock.service")); string(b) != string(service) {
		t.Error("the unit of another folder was overwritten")
	}
	if code, _, e := call("clock", "install", "--replace", other); code != 0 {
		t.Errorf("--replace: %q", e)
	}
	// The doors' unit has the same guard, checked before the door's setup runs.
	d := fakedoor.Install(t)
	os.WriteFile(filepath.Join(units, "assistant-doors.service"), []byte("[Service]\nExecStart=/elsewhere/assistant serve /elsewhere\n"), 0o600)
	if code, _, e := call("door", "fake", "setup", dir); code != 1 || !strings.Contains(e, "leaving it alone") || d.SetUp() != "" {
		t.Errorf("door setup over another unit: %d %q, set up %q", code, e, d.SetUp())
	}
}

func TestRunNeedsAKind(t *testing.T) {
	fakeclaude.Isolate(t)
	dir := filepath.Join(t.TempDir(), "assistant")
	call("install", dir)
	for _, args := range [][]string{{"run"}, {"run", "mission"}, {"run", "dream", dir, "extra"}} {
		if code, _, _ := call(args...); code != 2 {
			t.Errorf("%v: %d", args, code)
		}
	}
	if code, _, e := call("run", "nonsense", dir); code != 1 || !strings.Contains(e, "unknown run") {
		t.Errorf("an unknown kind: %d %q", code, e)
	}
}

// A routine runs as a turn she starts herself, with its text, as written (docs/architecture.md
// § 5.2); a mission from before routines runs the same way, its brief as its text.
func TestARoutineIsHerOwnTurn(t *testing.T) {
	fakeclaude.Isolate(t)
	f := fakeclaude.Install(t, fakeclaude.Script{Result: "NOTHING", CostUSD: 0.02})
	dir := filepath.Join(t.TempDir(), "assistant")
	call("install", dir)
	os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"language": "en"}`), 0o600)
	os.WriteFile(filepath.Join(dir, "settings", "routines.json"), []byte(`{"week": {"text": "Tell me what is due this week.", "schedule": "Mon 08:00"}}`), 0o600)
	if code, _, e := call("run", "routine", "week", dir); code != 0 {
		t.Fatalf("run routine: %d %q", code, e)
	}
	if code, _, _ := call("run", "routine", "nope", dir); code == 0 {
		t.Error("an unknown routine ran")
	}
	os.MkdirAll(filepath.Join(dir, "memory", "skills"), 0o700)
	os.WriteFile(filepath.Join(dir, "memory", "skills", "prices.md"), []byte("description: a price\nreads: web shop.example\nschedule: daily\nbrief:\n  Check the price of the M frame.\nform:\n  price: amount\n"), 0o600)
	if code, _, e := call("run", "mission", "prices", dir); code != 0 {
		t.Fatalf("run mission: %d %q", code, e)
	}
	calls := f.Calls(t)
	if len(calls) != 2 || !strings.Contains(calls[0].Stdin, "Tell me what is due this week.") || !strings.Contains(calls[0].Stdin, `your routine "week" is due`) ||
		!strings.Contains(calls[1].Stdin, "Check the price of the M frame.") || !strings.Contains(calls[1].Stdin, "# You start this turn yourself") {
		t.Fatalf("%d calls: %+v", len(calls), calls)
	}
	p, _ := home.Open(dir)
	var mine strings.Builder
	journal.Print(&mine, filepath.Join(p.Home, "journal"), time.Now().AddDate(0, 0, -1))
	if !strings.Contains(mine.String(), "run routine week") || !strings.Contains(mine.String(), "Estimated cost: 0.020 $.") {
		t.Errorf("your journal:\n%s", mine.String())
	}
}
