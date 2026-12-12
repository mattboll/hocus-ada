package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/fakeclaude"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/install"
	"github.com/mattboll/hocus-ada/internal/journal"
	"github.com/mattboll/hocus-ada/internal/project"
	"github.com/mattboll/hocus-ada/internal/registry"
	"github.com/mattboll/hocus-ada/internal/thread"
)

func TestMain(m *testing.M) {
	fakeclaude.Main()
	os.Exit(m.Run())
}

type world struct {
	a       *Agents
	fake    *fakeclaude.Fake
	work    string
	mu      sync.Mutex
	posts   []door.Command
	started []string
}

func (w *world) post(c door.Command) { w.mu.Lock(); w.posts = append(w.posts, c); w.mu.Unlock() }

func (w *world) lastPost() door.Command {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.posts) == 0 {
		return door.Command{}
	}
	return w.posts[len(w.posts)-1]
}

var bike = thread.Thread{Name: "bike", Title: "Bike"}

func setup(t *testing.T, s fakeclaude.Script) *world {
	t.Helper()
	fakeclaude.Isolate(t)
	t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", "tok")
	r, err := install.Install(filepath.Join(t.TempDir(), "assistant"))
	if err != nil {
		t.Fatal(err)
	}
	w := &world{work: t.TempDir(), fake: fakeclaude.Install(t, s)}
	os.MkdirAll(filepath.Join(w.work, ".git"), 0o700)
	ps := project.Projects{
		"app":   {Path: w.work, Branch: "main", Domains: []string{"github.com"}, Commands: []string{"go test"}, Allow: project.Allow{Push: true, PR: true}, MaxTurns: 5, Minutes: 5, Budget: 1},
		"other": {Path: w.work, Branch: "main", MaxTurns: 5, Minutes: 5, Budget: 1},
	}
	os.MkdirAll(filepath.Join(r.Paths.Home, "settings"), 0o700)
	os.WriteFile(filepath.Join(r.Paths.Home, project.File), []byte(ps.Text()), 0o600)
	if err := project.SaveToken(r.Paths, "app", "ghp_PROJECT"); err != nil {
		t.Fatal(err)
	}
	c := home.Defaults()
	c.Language = "en"
	w.a = New(r.Paths, c, w.post)
	w.a.Detach = func(id string) error { w.mu.Lock(); w.started = append(w.started, id); w.mu.Unlock(); return nil }
	return w
}

func journals(t *testing.T, p home.Paths) (string, string) {
	since := time.Now().AddDate(0, 0, -1)
	var mine, outside strings.Builder
	journal.Print(&mine, journal.OpenYours(p).Dir(), since)
	journal.Print(&outside, journal.OpenOutside(p).Dir(), since)
	return mine.String(), outside.String()
}

func TestStartIsRefusedWithoutAProjectReadyForIt(t *testing.T) {
	w := setup(t, fakeclaude.Script{Result: "ok"})
	for name, c := range map[string]struct{ project, instruction string }{
		"an unknown project":        {"nope", "fix it"},
		"a project without a token": {"other", "fix it"},
		"an instruction too long":   {"app", strings.Repeat("é", MaxInstruction+1)},
		"no instruction":            {"app", "  "},
	} {
		if _, err := w.a.Start(bike, c.project, c.instruction); err == nil {
			t.Errorf("%s: started", name)
		}
	}
	if len(w.started) != 0 {
		t.Errorf("started: %v", w.started)
	}
	if found, _ := filepath.Glob(filepath.Join(w.a.Paths.State, Dir, "*.json")); len(found) != 0 {
		t.Errorf("kept: %v", found)
	}
}

func TestAnAgentsRun(t *testing.T) {
	w := setup(t, fakeclaude.Script{Result: "Pushed fix/x and opened a pull request.\nThe tests pass.", CostUSD: 0.4})
	// A file that holds a secret, by its content (#3): neither read nor changed.
	os.WriteFile(filepath.Join(w.work, "notes.txt"), []byte("token: gh"+"p_"+strings.Repeat("a1", 18)), 0o600)
	rec, err := w.a.Start(bike, "app", "Fix the failing test on the parser.")
	if err != nil || len(w.started) != 1 || w.started[0] != rec.ID || rec.State != Running {
		t.Fatalf("%+v %v %v", rec, err, w.started)
	}
	if len(w.fake.Calls(t)) != 0 {
		t.Fatal("Start ran the agent itself: it answers at once")
	}
	if err := w.a.Run(context.Background(), rec.ID); err != nil {
		t.Fatal(err)
	}
	calls := w.fake.Calls(t)
	if len(calls) != 1 {
		t.Fatalf("%d calls", len(calls))
	}
	c := calls[0]
	if c.Dir != w.work || c.Stdin != "Fix the failing test on the parser." {
		t.Errorf("dir %q, stdin %q", c.Dir, c.Stdin)
	}
	for flag, want := range map[string]string{"--max-turns": "5", "--max-budget-usd": "1.00", "--session-id": rec.Session,
		"--permission-prompt-tool": door.AskTool} {
		if got, _ := c.Flag(flag); got != want {
			t.Errorf("%s: %q, want %q", flag, got, want)
		}
	}
	mcp, _ := c.Flag("--mcp-config")
	if b, _ := os.ReadFile(mcp); !strings.Contains(string(b), `"--agent"`) || !strings.Contains(string(b), rec.ID) {
		t.Errorf("the approval tool is not told the agent: %s", b)
	}
	if c.Getenv("GH_TOKEN") != "ghp_PROJECT" || c.Getenv("CLAUDE_CONFIG_DIR") != w.a.Paths.Transcripts {
		t.Errorf("env: GH_TOKEN %q, CLAUDE_CONFIG_DIR %q", c.Getenv("GH_TOKEN"), c.Getenv("CLAUDE_CONFIG_DIR"))
	}
	if !strings.Contains(c.Prompt, "You are an agent") || !strings.Contains(c.Settings, `"autoAllowBashIfSandboxed": false`) ||
		!strings.Contains(c.Settings, "Bash(go test:*)") || !strings.Contains(c.Settings, "/**/.env)") || !strings.Contains(c.Settings, `"Edit(/`) ||
		!strings.Contains(c.Settings, `/notes.txt)"`) || !strings.Contains(c.Settings, `"Edit(/`+realWork(t, w.work)+`/notes.txt)"`) {
		t.Errorf("prompt or settings:\n%s", c.Settings)
	}
	p := w.lastPost()
	if p.Thread != "bike" || p.Label != "The agent of app · from outside" || !strings.Contains(p.Text, "opened a pull request") {
		t.Errorf("its last message: %+v", p)
	}
	got, _ := w.a.Get(rec.ID)
	if got.State != Done || got.Runs != 1 || got.Prompt != "" {
		t.Errorf("record: %+v", got)
	}
	mine, outside := journals(t, w.a.Paths)
	if !strings.Contains(mine, "The agent of app: done") || strings.Contains(mine, "pull request") {
		t.Errorf("your journal holds its state, not its message:\n%s", mine)
	}
	if !strings.Contains(outside, "opened a pull request") {
		t.Errorf("the outside journal lacks its message:\n%s", outside)
	}
	es, _ := registry.Open(w.a.Paths.Home).Since(time.Now().Add(-time.Hour))
	if len(es) != 1 || es[0].From != registry.Agent || es[0].Name != "app" || es[0].Values["state"] != "done" || len(es[0].Values) != 2 {
		t.Errorf("registry: %+v", es)
	}
	tr, _ := thread.OpenStore(w.a.Paths.State).Get("bike")
	if rd, ok := tr.Readers[p.ID]; !ok || rd.Agent != rec.ID {
		t.Errorf("an answer under its message does not reach it: %+v", tr.Readers)
	}
	if _, err := w.a.Ask(rec.ID, "Bash", map[string]any{"command": "git push origin x"}); err == nil {
		t.Error("an agent that is not running asks")
	}

	// The person answers under its message: it resumes, in the background, the same session.
	if err := w.a.Answer(bike, rec.ID, "Yes, and add a test."); err != nil || len(w.started) != 2 {
		t.Fatalf("%v %v", err, w.started)
	}
	if err := w.a.Answer(bike, rec.ID, "Again"); err != nil || len(w.started) != 2 || !strings.Contains(w.lastPost().Text, "still working") {
		t.Errorf("an answer while it works: %v %v %+v", err, w.started, w.lastPost())
	}
	if err := w.a.Run(context.Background(), rec.ID); err != nil {
		t.Fatal(err)
	}
	c = w.fake.Calls(t)[1]
	if id, _ := c.Flag("--resume"); id != rec.Session || c.Stdin != "Yes, and add a test." {
		t.Errorf("resume: %q %q", id, c.Stdin)
	}
}

func TestAnAgentsClosedState(t *testing.T) {
	w := setup(t, fakeclaude.Script{Result: "I hit the turn limit.", IsError: true})
	rec, _ := w.a.Start(bike, "app", "Do it.")
	w.a.Run(context.Background(), rec.ID)
	if got, _ := w.a.Get(rec.ID); got.State != Failed {
		t.Errorf("an error: %+v", got)
	}

	// An approval left unanswered during the run: waiting for you.
	w.fake.SetScript(t, fakeclaude.Script{Result: "I need you to allow the push.", Sleep: "600ms"})
	rec, _ = w.a.Start(bike, "app", "Do it again.")
	go func() {
		time.Sleep(200 * time.Millisecond)
		if a, err := w.a.Ask(rec.ID, "Bash", map[string]any{"command": "curl https://e.org"}); err != nil || a.Allowed || a.Thread != "bike" {
			t.Errorf("ask: %+v %v", a, err)
		}
		if a, _ := w.a.Ask(rec.ID, "Bash", map[string]any{"command": "git push -u origin fix/x"}); !a.Allowed {
			t.Error("the policy allows this push")
		}
		w.a.Answered(rec.ID, "no")
		w.a.Answered(rec.ID, "")
	}()
	w.a.Run(context.Background(), rec.ID)
	if got, _ := w.a.Get(rec.ID); got.State != Waiting || got.Unanswered != 1 {
		t.Errorf("unanswered: %+v", got)
	}
	mine, _ := journals(t, w.a.Paths)
	if !strings.Contains(mine, "The agent of app: waiting for you") || !strings.Contains(mine, "The agent of app: failed") {
		t.Errorf("your journal:\n%s", mine)
	}
}

// realWork is the project's folder, links followed, as the engine writes it in the rules.
func realWork(t *testing.T, dir string) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	return real
}
