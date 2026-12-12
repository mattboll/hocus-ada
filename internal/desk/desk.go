// Package desk drives the person's desktop (docs/architecture.md § 3.10). The operator never
// loads the desktop's tools: she calls the engine's tool desk, which takes no text of hers. The
// engine starts a run of its own with the person's message that started her turn, as they wrote
// it, her clean memory and the thread's clean handover; the run has the desktop server alone, its
// allowed tools, no file tool, and a hook that refuses any other tool. What it sees on the screen
// is outside content: its answer goes back to her, whose conversation it marks, and to the outside
// journal.
package desk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/journal"
	"github.com/mattboll/hocus-ada/internal/mcp"
	"github.com/mattboll/hocus-ada/internal/memory"
	"github.com/mattboll/hocus-ada/internal/prompt"
	"github.com/mattboll/hocus-ada/internal/run"
	"github.com/mattboll/hocus-ada/internal/thread"
	"github.com/mattboll/hocus-ada/internal/tools"
)

// Limits of a desk run (I19), and of what the operator is given back.
const (
	Kind      = "desk"
	MaxTurns  = 40
	Timeout   = 10 * time.Minute
	Budget    = 1.0
	MaxAnswer = 4000 // characters of the run's answer the operator gets
	Handover  = 8000 // characters of the thread's handover the run gets
)

// Dir is where the engine keeps, in its state, the person's message that started each thread's
// turn: no run writes it.
const Dir = "desk"

// State is how a desk run ended.
type State string

const (
	Done    State = "done"
	Failed  State = "failed"
	Unknown State = "unknown" // it did not say, or ran out of time: what it did is not known
)

// Outcome is what the operator gets back.
type Outcome struct {
	State  State  `json:"state"`
	Answer string `json:"answer"`
}

// Ask is the person's message that started a thread's turn, as they wrote it.
type Ask struct {
	When time.Time `json:"when"`
	Text string    `json:"text"`
}

func askFile(p home.Paths, threadName string) (string, error) {
	if !door.ValidThread(threadName) {
		return "", errors.New("bad thread name")
	}
	return filepath.Join(p.State, Dir, threadName+".json"), nil
}

// SetAsk keeps the person's message that starts the thread's turn, for a desk run of that turn and
// the brief of a web run (§ 3.3).
func SetAsk(p home.Paths, threadName string, a Ask) error {
	path, err := askFile(p, threadName)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(a)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path+".tmp", b, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

// ClearAsk forgets it when the turn ends: a turn not started by the person's message (a click, a
// form, a designation) drives nothing, and gives a web run nothing of theirs.
func ClearAsk(p home.Paths, threadName string) error {
	path, err := askFile(p, threadName)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// AskOf returns the person's message that started the thread's turn, if one did.
func AskOf(p home.Paths, threadName string) (Ask, bool, error) {
	var a Ask
	path, err := askFile(p, threadName)
	if err != nil {
		return a, false, err
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return a, false, nil
	}
	if err != nil {
		return a, false, err
	}
	if err := json.Unmarshal(b, &a); err != nil {
		return a, false, err
	}
	return a, strings.TrimSpace(a.Text) != "", nil
}

// Desk starts the desk runs of one folder.
type Desk struct {
	Paths   home.Paths
	Config  home.Config
	Runner  *run.Runner
	Yours   journal.Yours
	Outside journal.Outside
	Now     func() time.Time
}

// New returns the desk of the folder p.
func New(p home.Paths, c home.Config) *Desk {
	return &Desk{Paths: p, Config: c, Runner: &run.Runner{Paths: p, Config: c},
		Yours: journal.OpenYours(p), Outside: journal.OpenOutside(p)}
}

func (d *Desk) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

// ErrNoDesktop means no desktop server is set in config.json.
var ErrNoDesktop = errors.New(`no desktop server is set: the person names one in config.json ("desktop": {"server": …, "tools": […]}), then checks it with assistant desktop check`)

// Do drives the desktop on the person's message that started the thread's turn.
func (d *Desk) Do(ctx context.Context, th thread.Thread) (Outcome, error) {
	dt := d.Config.Desktop
	if !dt.Set() {
		return Outcome{}, ErrNoDesktop
	}
	ask, ok, err := AskOf(d.Paths, th.Name)
	if err != nil {
		return Outcome{}, err
	}
	if !ok {
		return Outcome{}, errors.New("the desktop is driven only on the person's own message, in the turn it starts: ask them to write what to do on it")
	}
	now := d.now()
	handover, err := thread.Handover(d.Paths.Home, d.Yours, th.Name, now, Handover)
	if err != nil {
		return Outcome{}, err
	}
	cfg, cleanup, err := Config(d.Paths, d.Config)
	if err != nil {
		return Outcome{}, err
	}
	defer cleanup()
	hook, err := Hook(d.Paths)
	if err != nil {
		return Outcome{}, err
	}
	allow, deny := Rules(d.Config)
	task := prompt.Task("desk", map[string]string{"ASK": ask.Text, "VIEW": memory.View(d.Paths, now), "HANDOVER": handover})
	out, err := d.Runner.Start(ctx, run.Spec{Kind: Kind, Role: run.Desk, Prompt: task, Allow: allow, Deny: deny,
		MCPConfig: cfg, Hook: hook, AnswersPerson: true, MaxTurns: MaxTurns, Timeout: Timeout, Budget: Budget,
		Session: run.Session{Mode: run.NoSession}})
	var o Outcome
	switch {
	case errors.Is(err, run.ErrTimeout):
		o = Outcome{Unknown, "the desk run ran out of time: what it did on the desktop is not known"}
	case err != nil:
		return Outcome{}, fmt.Errorf("the desk run did not run: %w", err)
	case out.IsError:
		o = Outcome{Unknown, "the desk run stopped before it ended: what it did on the desktop is not known"}
	default:
		o.State, o.Answer = parse(out.Text)
	}
	o.Answer = cut(o.Answer)
	// What the run saw is outside content: kept where no run reads it, beside what the operator gets.
	return o, errors.Join(d.Outside.Append(d.now(), "desk · "+th.Name, string(o.State)+": "+o.Answer), d.Outside.Commit("a desk run"))
}

// parse reads the run's answer: its first word, DONE or FAILED, and the rest.
func parse(text string) (State, string) {
	text = strings.TrimSpace(text)
	word, rest, _ := strings.Cut(text, " ")
	if w, r, ok := strings.Cut(word, "\n"); ok {
		word, rest = w, r+" "+rest
	}
	switch strings.ToUpper(strings.Trim(word, ".*:")) {
	case "DONE":
		return Done, strings.TrimSpace(rest)
	case "FAILED":
		return Failed, strings.TrimSpace(rest)
	}
	return Unknown, text
}

func cut(s string) string {
	if r := []rune(s); len(r) > MaxAnswer {
		return string(r[:MaxAnswer-1]) + "…"
	}
	return s
}

// Rules are the permission rules of a desk run: the desktop server's allowed tools, and those
// denied by name.
func Rules(c home.Config) (allow, deny []string) {
	dt := c.Desktop
	for _, t := range dt.Tools {
		if dt.Allows(t) {
			allow = append(allow, tools.Rule(dt.Server, t))
		}
	}
	for _, t := range dt.Deny {
		deny = append(deny, tools.Rule(dt.Server, t))
	}
	return allow, deny
}

// Allowed decides, for the hook of a desk run, on the call it is about to make: a tool of the
// desktop server the configuration allows, nothing else. It returns why not, or "".
func Allowed(c home.Config, tool string) string {
	dt := c.Desktop
	if !dt.Set() {
		return "no desktop server is set"
	}
	name, ok := strings.CutPrefix(tool, "mcp__"+dt.Server+"__")
	if !ok || !dt.Allows(name) {
		return "a desk run calls only the desktop's allowed tools: " + strings.Join(allowedNames(dt), ", ")
	}
	return ""
}

func allowedNames(dt home.Desktop) []string {
	var out []string
	for _, t := range dt.Tools {
		if dt.Allows(t) {
			out = append(out, t)
		}
	}
	return out
}

// Server returns the desktop server of mcp.json.
func Server(p home.Paths, c home.Config) (mcp.Server, error) {
	if !c.Desktop.Set() {
		return mcp.Server{}, ErrNoDesktop
	}
	servers, err := mcp.Servers(p.Home)
	if err != nil {
		return mcp.Server{}, err
	}
	s, ok := servers[c.Desktop.Server]
	if !ok {
		return mcp.Server{}, fmt.Errorf("the desktop server %s is not in mcp.json", c.Desktop.Server)
	}
	return s, nil
}

// Config writes an MCP configuration with the desktop server alone, and returns its path.
func Config(p home.Paths, c home.Config) (string, func(), error) {
	none := func() {}
	s, err := Server(p, c)
	if err != nil {
		return "", none, err
	}
	b, err := json.MarshalIndent(map[string]any{"mcpServers": map[string]mcp.Server{c.Desktop.Server: s}}, "", "  ")
	if err != nil {
		return "", none, err
	}
	dir := filepath.Join(p.State, "mcp")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", none, err
	}
	f, err := os.CreateTemp(dir, "desk-*.json")
	if err != nil {
		return "", none, err
	}
	defer f.Close()
	if _, err := f.Write(b); err != nil {
		os.Remove(f.Name())
		return "", none, err
	}
	return f.Name(), func() { os.Remove(f.Name()) }, nil
}

// Hook is the command Claude Code runs before each call of a desk run.
func Hook(p home.Paths) (string, error) {
	for _, s := range []string{p.Engine, p.Home} {
		if s == "" || strings.ContainsAny(s, "'\n") {
			return "", fmt.Errorf("%q cannot be given to a hook", s)
		}
	}
	return "'" + p.Engine + "' hook-desk '" + p.Home + "'", nil
}
