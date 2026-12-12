// Package mission runs the readers the clock starts: the missions (skills with a schedule), the
// watch and imagining. Their text goes to the person and to the outside journal, their values to
// the registry; nothing goes to the operator, and no operator run follows (docs/architecture.md
// § 3.3, I3, I5, I14; docs/memory.md § 9).
package mission

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/mattboll/hocus-ada/internal/clock"
	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/form"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/journal"
	"github.com/mattboll/hocus-ada/internal/memory"
	"github.com/mattboll/hocus-ada/internal/prompt"
	"github.com/mattboll/hocus-ada/internal/reader"
	"github.com/mattboll/hocus-ada/internal/registry"
	"github.com/mattboll/hocus-ada/internal/rights"
	"github.com/mattboll/hocus-ada/internal/say"
	"github.com/mattboll/hocus-ada/internal/thread"
)

// ToldDays is how far back the watch is reminded of what it told.
const ToldDays = 14

// Runs starts the clock's readers in one folder.
type Runs struct {
	Paths   home.Paths
	Config  home.Config
	Readers *reader.Readers
	Now     func() time.Time
}

// New returns the clock's readers of the folder p, posting through the outbox.
func New(p home.Paths, c home.Config) *Runs {
	out := door.OpenOutbox(p.State)
	post := func(cmd door.Command) { out.Put(cmd) }
	rd := reader.New(p, c, post)
	rd.ProposeItem = rights.New(p, c, post).ProposeItem
	return &Runs{Paths: p, Config: c, Readers: rd}
}

func (m *Runs) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

func (m *Runs) thread(name string) (thread.Thread, error) {
	threads, err := thread.List(m.Paths.Home, say.Say(m.Config.Lang(), "general"))
	if err != nil {
		return thread.Thread{}, err
	}
	return thread.Find(threads, name), nil
}

// report turns a reader's outcome into what the clock writes in your journal: her state and cost,
// never her words.
func (m *Runs) report(out reader.Outcome, err error) (clock.Report, error) {
	journal.OpenOutside(m.Paths).Commit("the clock's readers")
	if err != nil && out.State == "" {
		return clock.Report{}, err
	}
	rep := clock.Report{State: string(out.State), Cost: out.Cost}
	if out.State == reader.Failed {
		rep.Line = out.Why // the engine's words
	}
	return rep, err
}

// Mission starts the skill name as a reader, in its thread, with its brief.
func (m *Runs) Mission(ctx context.Context, name string) (clock.Report, error) {
	sk, err := reader.LoadSkill(m.Paths.Home, name)
	if err != nil {
		return clock.Report{}, err
	}
	if sk.Schedule == "" {
		return clock.Report{}, fmt.Errorf("the skill %s has no schedule: it is not a mission", name)
	}
	th, err := m.thread(sk.Thread)
	if err != nil {
		return clock.Report{}, err
	}
	return m.report(m.Readers.Read(ctx, th, reader.Request{Skill: name, Brief: sk.Brief, From: registry.Mission}))
}

// WatchSkill is the watch: a reader of your data, her folder only, read only, no network.
func WatchSkill(p home.Paths) reader.Skill {
	var globs []string
	for _, d := range []string{"memory", "journal", registry.Dir} {
		globs = append(globs, filepath.Join(p.Home, d)+"/**")
	}
	return reader.Skill{
		Name: "watch", Description: "the watch: what to tell the person today",
		Reads: reader.Reads{Family: reader.Files, Globs: globs},
		Form:  form.Form{{Name: "about", Kind: form.IDs, Spec: "ids"}},
	}
}

// Watch runs the watch in the general thread.
func (m *Runs) Watch(ctx context.Context) (clock.Report, error) {
	th, err := m.thread(door.General)
	if err != nil {
		return clock.Report{}, err
	}
	now := m.now()
	told, err := m.told(now)
	if err != nil {
		return clock.Report{}, err
	}
	text := prompt.Task("watch", map[string]string{
		"NOW": say.When(now), "LANGUAGE": m.Config.Lang(), "VIEW": memory.View(m.Paths, now), "TOLD": told,
	})
	return m.report(m.Readers.Start(ctx, th, WatchSkill(m.Paths), text, registry.Watch))
}

// told lists what the watch told in the last ToldDays days, from the registry.
func (m *Runs) told(now time.Time) (string, error) {
	entries, err := registry.Open(m.Paths.Home).Since(now.AddDate(0, 0, -ToldDays))
	if err != nil {
		return "", err
	}
	var lines []string
	for _, e := range entries {
		if e.From != registry.Watch {
			continue
		}
		ids, _ := e.Values["about"].([]any)
		var s []string
		for _, id := range ids {
			if v, ok := id.(string); ok {
				s = append(s, v)
			}
		}
		if len(s) > 0 {
			lines = append(lines, "- "+e.At.Format("2006-01-02")+": "+strings.Join(s, ", "))
		}
	}
	return strings.Join(lines, "\n"), nil
}

// ImagineSkill is imagining: a web reader, no file tool, nothing of her memory.
func ImagineSkill() reader.Skill {
	return reader.Skill{
		Name: "imagine", Description: "imagining: ideas from what is happening on the person's topics",
		Reads: reader.Reads{Family: reader.Web},
		Form:  form.Form{{Name: "ideas", Kind: form.Integer, Spec: "integer"}},
	}
}

// TopicsList is the list of the topics imagining searches the web on: its items are written on
// the person's click only, as every list's (docs/architecture.md § 3.3).
const TopicsList = "topics"

// Notes are the names of her notes on topics and projects, nothing of their content: what the
// engine proposes once for the topics list.
func Notes(homeDir string) []string {
	var out []string
	for _, kind := range []string{"topics", "projects"} {
		names, _ := filepath.Glob(filepath.Join(homeDir, memory.NotesDir, kind, "*.md"))
		for _, n := range names {
			if info, err := os.Stat(n); err == nil && info.Mode().IsRegular() {
				out = append(out, strings.TrimSuffix(filepath.Base(n), ".md"))
			}
		}
	}
	sort.Strings(out)
	return slices.Compact(out)
}

// Imagine runs imagining in the general thread, on the topics the person approved.
func (m *Runs) Imagine(ctx context.Context) (clock.Report, error) {
	topics, err := form.Lists{Home: m.Paths.Home}.Items(TopicsList)
	if err != nil {
		return clock.Report{}, err
	}
	if len(topics) == 0 {
		return clock.Report{State: "nothing to do", Line: "No topic approved yet."}, nil
	}
	th, err := m.thread(door.General)
	if err != nil {
		return clock.Report{}, err
	}
	text := prompt.Task("imagine", map[string]string{
		"NOW": say.When(m.now()), "LANGUAGE": m.Config.Lang(), "TOPICS": "- " + strings.Join(topics, "\n- "),
	})
	return m.report(m.Readers.Start(ctx, th, ImagineSkill(), text, registry.Imagine))
}
