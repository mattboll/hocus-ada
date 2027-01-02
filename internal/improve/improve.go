// Package improve runs improving: a web reader of the engine's own, after the dream, that looks
// for how she could do better and proposes it to the person, each proposal with its source
// (docs/architecture.md § 3.7, I1, I2, I6). It receives only what is typed or public: the
// categories of what went wrong, her prompts, the engine's packages and its repository.
package improve

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/mattboll/hocus-ada/internal/clock"
	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/dream"
	"github.com/mattboll/hocus-ada/internal/form"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/journal"
	"github.com/mattboll/hocus-ada/internal/prompt"
	"github.com/mattboll/hocus-ada/internal/reader"
	"github.com/mattboll/hocus-ada/internal/registry"
	"github.com/mattboll/hocus-ada/internal/say"
	"github.com/mattboll/hocus-ada/internal/thread"
)

// Name is the name of improving's skill, in the registry.
const Name = "improve"

// Repository is where the engine's code is kept, public (#94): improving reads a copy of it.
const Repository = "https://github.com/mattboll/hocus-ada"

// FirstDays is how far back the first improving looks, when none ran before.
const FirstDays = 30

// Axes are where improving looks, as its task numbers them; each run gives most of its attention
// to one, in turn.
var Axes = []string{"helping", "security", "dreams and memory", "readers and missions", "models and cost",
	"the engine", "improving itself"}

// Focus is the axis of the run after n runs of improving.
func Focus(n int) string { return Axes[n%len(Axes)] }

// Packages are the engine's packages, each in a line: what improving reads to know where to look.
var Packages = map[string]string{
	"cmd/assistant":            "the command line",
	"cmd/assistant-door-slack": "the Slack door's program",
	"doors/desktop":            "the desktop app's door (its window is a module of its own)",
	"doors/slack":              "the Slack door",
	"internal/access":          "the folders she reads, what they leave out: settings/access.json",
	"internal/agent":           "agents: start_agent, their run, their closed state",
	"internal/anticheat":       "the test that nothing specific to a person is in the engine",
	"internal/browser":         "her browser for missions: its profile, its proxy",
	"internal/deposit":         "a mission's file put in a resource: on its own or on your click",
	"internal/command":         "the person's named commands she runs: settings/commands.json, run_command",
	"internal/undo":            "the copies that take back what she changed outside her folder, 30 days",
	"internal/clock":           "the clock: reminders, background runs, their schedule",
	"internal/designate":       "designations: the person's gestures, as identifiers",
	"internal/destination":     "approved destinations: where an exit may go without a click",
	"internal/desk":            "the desk: a run that drives the desktop on the person's words",
	"internal/door":            "the doors' service, approvals through a door",
	"internal/dream":           "the dream and the digest",
	"internal/event":           "events on a project's forge, read as typed values, that start standing instructions",
	"internal/exit":            "exits: what she asks to carry out, change or delete, made on the person's click",
	"internal/fakeclaude":      "a fake claude, for the tests",
	"internal/fakedoor":        "a fake door, for the tests",
	"internal/fakemcp":         "a fake MCP server, for the tests",
	"internal/fakerclone":      "a fake rclone, for the tests",
	"internal/forge":           "where a repository lives: its origin's forge, host and path",
	"internal/form":            "forms and their validation",
	"internal/fsutil":          "file helpers",
	"internal/home":            "her folder, its paths and its configuration",
	"internal/improve":         "improving",
	"internal/install":         "making her folder",
	"internal/journal":         "your journal and the outside journal",
	"internal/keep":            "checking a keep call against its rule, argument by argument",
	"internal/mcp":             "the MCP protocol, for the engine's own servers",
	"internal/mark":            "the mark of a run that read outside content, and what it narrows",
	"internal/memory":          "her memory's format",
	"internal/mission":         "missions, the watch, imagining",
	"internal/notify":          "desktop notifications",
	"internal/operator":        "the operator's tools",
	"internal/project":         "projects and their policy",
	"internal/prompt":          "her prompts, embedded",
	"internal/rclone":          "depositing in a folder of the drive with the person's rclone",
	"internal/reader":          "readers and skills",
	"internal/registry":        "the registry of validated values",
	"internal/replaced":        "telling a program that an update replaced its executable",
	"internal/resources":       "resources: sheets, calendars, documents",
	"internal/rights":          "rights, written on the person's click",
	"internal/routine":         "her routines: a text and a schedule, run as her own turns",
	"internal/run":             "starting a Claude Code run, its settings and floor",
	"internal/say":             "the engine's sentences, in her languages",
	"internal/schedule":        "schedules",
	"internal/send":            "senders: where a sending tool's recipients are",
	"internal/thread":          "threads and sessions",
	"internal/tools":           "the classification of servers' tools",
	"internal/turn":            "a turn: the person's message, the operator's run",
}

// Skill is improving: a web reader, with the file tools on the engine's public code only when
// source names its folder, nothing of her folder, within minutes.
func Skill(minutes int, source string) reader.Skill {
	return reader.Skill{
		Name: Name, Description: "improving: how she could do better",
		Reads:   reader.Reads{Family: reader.Web, Source: source},
		Form:    form.Form{{Name: "proposals", Kind: form.Integer, Spec: "integer"}},
		Minutes: minutes,
	}
}

// Runs runs improving in one folder.
type Runs struct {
	Paths   home.Paths
	Config  home.Config
	Readers *reader.Readers
	Now     func() time.Time
	// Version is the engine's, whose code improving reads; Repository, where it is fetched from
	// (the package's when empty).
	Version    string
	Repository string

	proposals []Proposal // taken out of the message, posted after it
}

// New returns improving of the folder p, posting through the outbox.
func New(p home.Paths, c home.Config) *Runs {
	out := door.OpenOutbox(p.State)
	return &Runs{Paths: p, Config: c, Readers: reader.New(p, c, func(cmd door.Command) { out.Put(cmd) })}
}

func (r *Runs) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// Run runs improving in the general thread.
func (r *Runs) Run(ctx context.Context, _ string) (clock.Report, error) {
	threads, err := thread.List(r.Paths.Home, say.Say(r.Config.Lang(), "general"))
	if err != nil {
		return clock.Report{}, err
	}
	th := thread.Find(threads, door.General)
	// The engine's code, as public as its repository, fetched beside her folder (#11).
	src := fetchSource(ctx, r.repository(), r.Paths.Source, r.Version)
	text, err := r.task(src)
	if err != nil {
		return clock.Report{}, err
	}
	r.proposals = nil
	r.Readers.Before = func(text string) string {
		text = r.keepProposals(text)
		if r.Config.Improve.EngineProposals == "issue" {
			text = r.keepIssues(text)
		}
		return text
	}
	out, err := r.Readers.Start(ctx, th, Skill(r.Config.Improve.Minutes, src.Dir), text, registry.Improve)
	// Each proposal after the message, with its buttons: each door shows them its own way, and
	// `assistant improve` lists them for a door that has none.
	for _, pr := range r.proposals {
		r.Readers.Post(pr.Post(r.Config.Lang()))
	}
	journal.OpenOutside(r.Paths).Commit("improving")
	if err != nil && out.State == "" {
		return clock.Report{}, err
	}
	rep := clock.Report{State: string(out.State), Cost: out.Cost}
	if out.State == reader.Failed {
		rep.Line = out.Why // the engine's words
	}
	return rep, err
}

func (r *Runs) repository() string {
	if r.Repository != "" {
		return r.Repository
	}
	return Repository
}

// Task is what improving receives when the engine's code could not be fetched: typed or public,
// nothing of her memory.
func (r *Runs) Task() (string, error) {
	return r.task(Source{Why: "not fetched"})
}

func (r *Runs) task(src Source) (string, error) {
	now := r.now()
	reg := registry.Open(r.Paths.Home)
	since := now.AddDate(0, 0, -FirstDays)
	if last, ok, err := reg.Last(registry.Improve, Name); err != nil {
		return "", err
	} else if ok {
		since = last.At
	}
	counts, err := WentWrong(reg, since)
	if err != nil {
		return "", err
	}
	all, err := reg.Since(time.Time{})
	if err != nil {
		return "", err
	}
	runs := 0
	for _, e := range all {
		if e.From == registry.Improve {
			runs++
		}
	}
	var ww []string
	for _, c := range dream.Categories {
		ww = append(ww, fmt.Sprintf("- %s: %d", strings.ReplaceAll(c, "_", " "), counts[c]))
	}
	var pkgs []string
	for name, what := range Packages {
		pkgs = append(pkgs, "- `"+name+"`: "+what)
	}
	sort.Strings(pkgs)
	prompts := prompt.All()
	names := make([]string, 0, len(prompts))
	for n := range prompts {
		names = append(names, n)
	}
	sort.Strings(names)
	var ps strings.Builder
	for _, n := range names {
		fmt.Fprintf(&ps, "## %s\n\n%s\n\n", n, strings.TrimSpace(prompts[n]))
	}
	history, err := History(r.Paths, now)
	if err != nil {
		return "", err
	}
	issues := ""
	if r.Config.Improve.EngineProposals == "issue" {
		issues = issuesTask
	}
	return prompt.Task("improve", map[string]string{
		"NOW": say.When(now), "LANGUAGE": r.Config.Lang(), "SINCE": since.Format("2006-01-02"),
		"WENT_WRONG": strings.Join(ww, "\n"), "SOURCE": src.view(r.repository()), "PACKAGES": strings.Join(pkgs, "\n"),
		"PROMPTS": strings.TrimSpace(ps.String()), "ISSUES": issues, "FOCUS": Focus(runs),
		"AXES": strings.Join(Axes, ", "), "HISTORY": history,
	}), nil
}

// keepProposals takes improving's list of proposals out of its text, keeps those the engine
// accepts, to post them after the message, and says so in the message.
func (r *Runs) keepProposals(text string) string {
	rest, raw := SplitProposals(text)
	if raw == "" && rest == text {
		return text
	}
	list, _ := ParseProposals(raw)
	if len(list) == 0 {
		return rest
	}
	kept, err := KeepProposals(r.Paths, r.now(), list)
	if err != nil {
		return rest
	}
	r.proposals = kept
	return rest + "\n\n" + say.Say(r.Config.Lang(), "improve_proposals_below", len(kept))
}

// keepIssues takes improving's draft issues out of its text, keeps those the engine accepts, and
// says how many in the message to the person.
func (r *Runs) keepIssues(text string) string {
	rest, raws, bad := SplitIssues(text)
	if len(raws) == 0 && bad == 0 {
		return text
	}
	kept, refused, err := SaveIssues(r.Paths, r.now(), raws)
	refused += bad
	lang := r.Config.Lang()
	if kept > 0 {
		rest += "\n\n" + say.Say(lang, "improve_issues_kept", kept)
	}
	if refused > 0 || err != nil {
		rest += "\n\n" + say.Say(lang, "improve_issues_refused", refused)
	}
	return strings.TrimSpace(rest)
}

// WentWrong sums the dream's counts by category since a time, from the registry: integers only.
func WentWrong(reg registry.Registry, since time.Time) (map[string]int, error) {
	entries, err := reg.Since(since)
	if err != nil {
		return nil, err
	}
	out := map[string]int{}
	for _, e := range entries {
		if e.From != registry.Dream || !e.At.After(since) {
			continue
		}
		for _, c := range dream.Categories {
			if n, ok := e.Values[c].(float64); ok && n > 0 && n == float64(int(n)) {
				out[c] += int(n)
			}
		}
	}
	return out, nil
}

// issuesTask asks for the proposals about the engine as draft issues, when the person set
// "engine_proposals": "issue".
const issuesTask = "# Proposals about the engine\n\n" +
	"Write each proposal about the engine itself (its code, its prompts; not your style or your model) as a draft " +
	"issue for its maintainers, in a block of its own instead of in your message, in English:\n\n" +
	"```issue\n{\"title\": \"<one line>\", \"body\": \"<what, why, and how to check it>\", \"sources\": [\"https://…\"]}\n```\n\n" +
	"At most five. The person reviews each before creating it; nothing is sent by itself."
