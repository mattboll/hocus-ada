package improve

import (
	"context"
	"os"
	"path/filepath"
	"sort"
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
	f := fakeclaude.Install(t, s)
	c := home.Defaults()
	c.Language, c.Improve.Minutes = "en", 7
	ps := &posts{}
	im := New(r.Paths, c)
	im.Readers.Post = ps.post
	im.Repository = filepath.Join(t.TempDir(), "no-repository") // no network in tests
	return im, f, ps
}

func TestThePackagesAreTheEngines(t *testing.T) {
	var got []string
	for _, root := range []string{"cmd", "internal", "doors"} {
		dirs, _ := filepath.Glob(filepath.Join("..", "..", root, "*"))
		for _, d := range dirs {
			if info, err := os.Stat(d); err == nil && info.IsDir() {
				got = append(got, root+"/"+filepath.Base(d))
			}
		}
	}
	sort.Strings(got)
	for _, g := range got {
		if Packages[g] == "" {
			t.Errorf("%s is missing from Packages", g)
		}
	}
	if len(got) != len(Packages) {
		t.Errorf("Packages has %d entries, the engine %d packages", len(Packages), len(got))
	}
}

func TestImproving(t *testing.T) {
	im, f, ps := setup(t, fakeclaude.Script{Result: "Two ideas.\n1. Ask before guessing a time (source: https://example.org/a).\n```form\n{\"proposals\": 2}\n```"})
	reg := registry.Open(im.Paths.Home)
	now := time.Now()
	reg.Record(registry.Entry{At: now.Add(-2 * time.Hour), From: registry.Dream, Name: "dream", Values: map[string]any{"needless_approval": 3, "site_refused": 1}})
	reg.Record(registry.Entry{At: now.Add(-time.Hour), From: registry.Dream, Name: "dream", Values: map[string]any{"needless_approval": 1}})
	reg.Record(registry.Entry{At: now.Add(-time.Hour), From: registry.Reader, Name: "x", Values: map[string]any{"needless_approval": 50}})
	os.MkdirAll(filepath.Join(im.Paths.Home, "memory"), 0o700)
	os.WriteFile(filepath.Join(im.Paths.Home, "memory", "people.md"), []byte("SECRET-OF-THE-PERSON\n"), 0o600)
	journal.OpenYours(im.Paths).Append(now, "you · general", "JOURNAL-LINE")

	rep, err := im.Run(context.Background(), "")
	if err != nil || rep.State != "done" {
		t.Fatalf("%+v %v", rep, err)
	}
	c := f.Calls(t)[0]
	for _, want := range []string{"most of your attention to **helping**", "Improving itself", "needless approval: 4", "site refused: 1", "budget reached: 0", im.Repository, "could not be fetched this time", "`internal/run`", "## core.md", "# You are a reader"} {
		if !strings.Contains(c.Stdin, want) {
			t.Errorf("the task lacks %q", want)
		}
	}
	for _, not := range []string{"SECRET-OF-THE-PERSON", "JOURNAL-LINE", im.Paths.Home} {
		if strings.Contains(c.Stdin, not) {
			t.Errorf("the task holds %q", not)
		}
	}
	if tools, _ := c.Flag("--tools"); tools != "WebSearch,WebFetch" {
		t.Errorf("tools: %q", tools)
	}
	if len(ps.all) != 1 || !strings.Contains(ps.all[0].Label, "from outside") || ps.all[0].Thread != door.General {
		t.Errorf("posted: %+v", ps.all)
	}
	since := now.AddDate(0, 0, -1)
	var mine, outside strings.Builder
	journal.Print(&mine, journal.OpenYours(im.Paths).Dir(), since)
	journal.Print(&outside, journal.OpenOutside(im.Paths).Dir(), since)
	if strings.Contains(mine.String(), "Ask before guessing") || !strings.Contains(outside.String(), "Ask before guessing") {
		t.Errorf("your journal:\n%s\noutside:\n%s", mine.String(), outside.String())
	}
	last, ok, _ := reg.Last(registry.Improve, Name)
	if !ok || last.Values["proposals"] != float64(2) {
		t.Errorf("registry: %+v %v", last, ok)
	}
	// The next time counts from this one.
	reg.Record(registry.Entry{At: time.Now().Add(time.Second), From: registry.Dream, Name: "dream", Values: map[string]any{"site_refused": 2}})
	text, _ := im.Task()
	if !strings.Contains(text, "needless approval: 0") || !strings.Contains(text, "site refused: 2") {
		t.Errorf("the next task does not count from the last improving")
	}
	if !strings.Contains(text, "most of your attention to **security**") {
		t.Errorf("the focus does not turn")
	}
	if Focus(len(Axes)) != Axes[0] {
		t.Error("the focus does not come back to the first axis")
	}
}

func TestImprovingIsBoundedByItsMinutes(t *testing.T) {
	spec, err := reader.Spec(Skill(7, ""))
	if err != nil || spec.Timeout != 7*time.Minute || spec.Role != run.WebReader || len(spec.Tools) != 2 || spec.Dir != "" {
		t.Errorf("%+v %v", spec, err)
	}
}
