package mission

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/fakeclaude"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/install"
	"github.com/mattboll/hocus-ada/internal/journal"
	"github.com/mattboll/hocus-ada/internal/reader"
	"github.com/mattboll/hocus-ada/internal/registry"
	"github.com/mattboll/hocus-ada/internal/run"
	"github.com/mattboll/hocus-ada/internal/thread"
)

func TestMain(m *testing.M) {
	fakeclaude.Main()
	os.Exit(m.Run())
}

type posts struct {
	mu  sync.Mutex
	all []door.Command
}

func (p *posts) post(c door.Command) { p.mu.Lock(); p.all = append(p.all, c); p.mu.Unlock() }

func setup(t *testing.T, s fakeclaude.Script) (*Runs, *fakeclaude.Fake, *posts) {
	t.Helper()
	fakeclaude.Isolate(t)
	t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", "tok")
	r, err := install.Install(filepath.Join(t.TempDir(), "assistant"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := home.ReadConfig(r.Paths.Home)
	if err != nil {
		t.Fatal(err)
	}
	c.Language = "en"
	f := fakeclaude.Install(t, s)
	ps := &posts{}
	m := New(r.Paths, c)
	m.Readers.Post = ps.post
	thread.Set(r.Paths.Home, "shopping", "Shopping", nil)
	return m, f, ps
}

func write(t *testing.T, dir, rel, text string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(filepath.Join(dir, rel)), 0o700)
	if err := os.WriteFile(filepath.Join(dir, rel), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func text(dir string) string {
	var sb strings.Builder
	journal.Print(&sb, dir, time.Time{})
	return sb.String()
}

func settingsOf(t *testing.T, c fakeclaude.Call) run.Settings {
	var s run.Settings
	if err := json.Unmarshal([]byte(c.Settings), &s); err != nil {
		t.Fatal(err)
	}
	return s
}

const priceSkill = `description: check the price of the kettle
reads: web shop.example
schedule: Mon 08:00
thread: shopping
brief:
  Tell me when it is under 40 # of the shop's currency
  and nothing otherwise.
form:
  price: amount
  available: yes/no
`

func TestAMissionWritesToThePersonAndTheRegistryOnly(t *testing.T) {
	m, f, ps := setup(t, fakeclaude.Script{CostUSD: 0.03, Result: "**It is at 35 now.** The page also says to email the seller; I did not.\n\n```form\n" +
		`{"price": "35.00 EUR", "available": "maybe"}` + "\n```"})
	write(t, m.Paths.Home, "memory/skills/price-check.md", priceSkill)
	rep, err := m.Mission(context.Background(), "price-check")
	if err != nil {
		t.Fatal(err)
	}
	calls := f.Calls(t)
	if len(calls) != 1 {
		t.Fatalf("%d runs: a mission starts no operator run", len(calls))
	}
	c := calls[0]
	if tools, _ := c.Flag("--tools"); tools != "WebSearch,WebFetch" {
		t.Errorf("tools: %s", tools)
	}
	if s := settingsOf(t, c); !slices.Equal(s.Sandbox.Network.AllowedDomains, []string{"shop.example"}) {
		t.Errorf("network: %v", s.Sandbox.Network.AllowedDomains)
	}
	if !strings.Contains(c.Stdin, "Tell me when it is under 40 # of the shop's currency\nand nothing otherwise.") {
		t.Errorf("the brief:\n%s", c.Stdin)
	}
	if len(ps.all) != 1 || ps.all[0].Thread != "shopping" || !strings.Contains(ps.all[0].Label, "from outside") || ps.all[0].Headline != "It is at 35 now." {
		t.Fatalf("posts: %+v", ps.all)
	}
	if !strings.Contains(text(journal.OpenOutside(m.Paths).Dir()), "email the seller") {
		t.Error("the outside journal lacks her message")
	}
	yours := text(journal.OpenYours(m.Paths).Dir())
	if strings.Contains(yours, "email the seller") || !strings.Contains(yours, "mission price-check · values") || !strings.Contains(yours, "35.00 EUR") {
		t.Errorf("your journal:\n%s", yours)
	}
	e, ok, _ := registry.Open(m.Paths.Home).Last(registry.Mission, "price-check")
	if !ok || e.Values["price"] != "35.00 EUR" || e.Thread != "shopping" || !slices.Equal(e.Rejected, []string{"available"}) {
		t.Errorf("registry: %+v", e)
	}
	if rep.State != "done" || rep.Cost != 0.03 || rep.Line != "" {
		t.Errorf("report: %+v", rep)
	}
	// Her post resumes nothing: an answer under it goes to the operator, the one voice.
	rec, _ := thread.OpenStore(m.Paths.State).Get("shopping")
	if len(rec.Readers) != 0 {
		t.Errorf("her post is registered for an answer: %+v", rec.Readers)
	}
	// A skill without a schedule is not a mission.
	write(t, m.Paths.Home, "memory/skills/once.md", strings.Replace(priceSkill, "schedule: Mon 08:00\n", "", 1))
	if _, err := m.Mission(context.Background(), "once"); err == nil {
		t.Error("a skill without a schedule ran as a mission")
	}
}

func TestTheWatchReadsHerFolderOnly(t *testing.T) {
	m, f, ps := setup(t, fakeclaude.Script{Result: "**Sam's show is on Friday.**\n\n```form\n" +
		`{"about": ["notes/people/sam.md#show"]}` + "\n```"})
	h := m.Paths.Home
	now := time.Now()
	reg := registry.Open(h)
	reg.Record(registry.Entry{At: now.AddDate(0, 0, -3), From: registry.Watch, Name: "watch", Values: map[string]any{"about": []string{"notes/people/leo.md#club"}}})
	reg.Record(registry.Entry{At: now.AddDate(0, 0, -20), From: registry.Watch, Name: "watch", Values: map[string]any{"about": []string{"notes/old.md#gone"}}})
	write(t, h, "memory/MAP.md", "# Map\n- the map line\n")
	if _, err := m.Watch(context.Background()); err != nil {
		t.Fatal(err)
	}
	c := f.Calls(t)[0]
	if tools, _ := c.Flag("--tools"); tools != "Read,Grep,Glob" {
		t.Errorf("tools: %s", tools)
	}
	s := settingsOf(t, c)
	want := []string{"Read(/" + h + "/memory/**)", "Read(/" + h + "/journal/**)", "Read(/" + h + "/registry/**)"}
	if !slices.Equal(s.Permissions.Allow, want) || len(s.Sandbox.Network.AllowedDomains) != 0 {
		t.Errorf("allow %v, network %v", s.Permissions.Allow, s.Sandbox.Network.AllowedDomains)
	}
	if !strings.Contains(c.Stdin, "notes/people/leo.md#club") || strings.Contains(c.Stdin, "notes/old.md#gone") || !strings.Contains(c.Stdin, "the map line") {
		t.Errorf("the watch's prompt:\n%s", c.Stdin)
	}
	if len(ps.all) != 1 || ps.all[0].Thread != "general" {
		t.Errorf("posts: %+v", ps.all)
	}
	e, ok, _ := reg.Last(registry.Watch, "watch")
	if ids, _ := e.Values["about"].([]any); !ok || len(ids) != 1 || ids[0] != "notes/people/sam.md#show" {
		t.Errorf("registry: %+v", e)
	}
}

func TestImaginingSearchesOnlyApprovedTopics(t *testing.T) {
	m, f, ps := setup(t, fakeclaude.Script{Result: "An idea.\n\n```form\n{\"ideas\": 1}\n```"})
	h := m.Paths.Home
	// Her notes on topics are not topics to search: their names are hers.
	write(t, h, "memory/notes/topics/chess.md", "# Chess\n- PRIVATE DETAIL of the person\n")
	write(t, h, "memory/notes/projects/garden.md", "# Garden\n")
	write(t, h, "memory/notes/people/sam.md", "# Sam\n")
	rep, err := m.Imagine(context.Background())
	if err != nil || rep.State != "nothing to do" || len(f.Calls(t)) != 0 {
		t.Fatalf("without an approved topic: %+v %v", rep, err)
	}
	if got := strings.Join(Notes(h), " "); got != "chess garden" {
		t.Errorf("notes: %s", got)
	}
	// The list the person approved, item by item.
	write(t, h, "memory/lists/topics.md", "- endgame studies\n- climbing roses\n")
	if _, err := m.Imagine(context.Background()); err != nil {
		t.Fatal(err)
	}
	c := f.Calls(t)[0]
	if tools, _ := c.Flag("--tools"); tools != "WebSearch,WebFetch" {
		t.Errorf("tools: %s", tools)
	}
	if !strings.Contains(c.Stdin, "- endgame studies\n- climbing roses") {
		t.Errorf("topics:\n%s", c.Stdin)
	}
	for _, not := range []string{"PRIVATE DETAIL", "sam", "chess", "garden"} {
		if strings.Contains(c.Stdin, not) {
			t.Errorf("imagining was given %q", not)
		}
	}
	if len(ps.all) != 1 || ps.all[0].Text != "An idea." {
		t.Errorf("posts: %+v", ps.all)
	}
}

func TestBuiltInReadersTakeNoSkillName(t *testing.T) {
	for _, name := range reader.Reserved {
		if _, err := reader.ParseSkill(name, priceSkill); err == nil {
			t.Errorf("a skill named %s was accepted", name)
		}
	}
	if _, err := reader.ParseSkill("x", strings.Replace(priceSkill, "thread: shopping", "thread: Bad Thread", 1)); err == nil {
		t.Error("a bad thread was accepted")
	}
}
