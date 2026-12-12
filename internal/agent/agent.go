// Package agent runs her agents: Claude Code runs of the agent role, in the folder of one of the
// person's projects, that the operator starts and the engine follows to a closed state
// (docs/architecture.md § 3.6, I9, I18, I19).
package agent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/mattboll/hocus-ada/internal/access"
	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/forge"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/journal"
	"github.com/mattboll/hocus-ada/internal/memory"
	"github.com/mattboll/hocus-ada/internal/project"
	"github.com/mattboll/hocus-ada/internal/registry"
	"github.com/mattboll/hocus-ada/internal/run"
	"github.com/mattboll/hocus-ada/internal/say"
	"github.com/mattboll/hocus-ada/internal/thread"
)

// Kind is the run kind of agents, for the model and the costs.
const Kind = "agent"

// MaxInstruction is the longest instruction the operator may give, in characters.
const MaxInstruction = 4000

// Dir is where the engine keeps its agents, in its state: no run reads it.
const Dir = "agents"

// Tools are an agent's built-in tools. What its project does not allow goes to the approval tool.
var Tools = []string{"Bash", "Read", "Edit", "Write", "Grep", "Glob", "WebFetch"}

// State is how an agent's run ended, as the operator sees it: closed, nothing free (I18).
type State string

const (
	Running State = "running"
	Done    State = "done"
	Failed  State = "failed"
	Waiting State = "waiting for you" // an approval went unanswered during its run
)

// Record is an agent, as the engine keeps it.
type Record struct {
	ID          string    `json:"id"`
	Project     string    `json:"project"`
	Thread      string    `json:"thread"`
	Title       string    `json:"title"`
	Instruction string    `json:"instruction"` // the operator's, from the person's words
	Session     string    `json:"session"`     // its Claude Code session
	Runs        int       `json:"runs"`        // the first starts its session, the next resume it
	Prompt      string    `json:"prompt"`      // what its next run starts with: the instruction, then the person's answer
	State       State     `json:"state"`
	Unanswered  int       `json:"unanswered"` // approvals left without an answer during its run
	Why         string    `json:"why,omitempty"`
	Started     time.Time `json:"started"`
	Ended       time.Time `json:"ended,omitzero"`
}

// Agents starts and follows the agents of one folder.
type Agents struct {
	Paths    home.Paths
	Config   home.Config
	Runner   *run.Runner
	Store    *thread.Store
	Outside  journal.Outside
	Yours    journal.Yours     // its closed state, never its text (I2, I18)
	Registry registry.Registry // its closed state
	Post     func(door.Command)
	// Detach starts the run of the agent id without waiting for it; by default the engine itself,
	// in its own session: assistant run agent <id> <folder>.
	Detach func(id string) error
	// Lock takes her folder's lock before the engine commits it; nil when the caller holds it.
	Lock func() (func(), error)
	Now  func() time.Time
}

// New returns the agents of the folder p.
func New(p home.Paths, c home.Config, post func(door.Command)) *Agents {
	return &Agents{Paths: p, Config: c, Post: post,
		Runner:   &run.Runner{Paths: p, Config: c},
		Store:    thread.OpenStore(p.State),
		Outside:  journal.OpenOutside(p),
		Yours:    journal.OpenYours(p),
		Registry: registry.Open(p.Home),
		Detach:   func(id string) error { return run.Detach(p, "run", Kind, id, p.Home) },
	}
}

func (a *Agents) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

// Check refuses what an agent could not start with: an instruction that is empty, too long or
// not text, or a project that is not the person's or has no token.
func (a *Agents) Check(name, instruction string) error {
	instruction = strings.TrimSpace(instruction)
	switch n := utf8.RuneCountInString(instruction); {
	case n == 0:
		return errors.New("an agent needs an instruction")
	case n > MaxInstruction:
		return fmt.Errorf("an instruction is at most %d characters", MaxInstruction)
	case !utf8.ValidString(instruction) || strings.ContainsRune(instruction, 0):
		return errors.New("an instruction is text")
	}
	_, err := a.project(name)
	return err
}

// Start keeps a new agent for the project name, with its instruction (the person's words, or one
// of hers they clicked), and starts its run in the background. A project that is not the
// person's, or has no token, starts nothing.
func (a *Agents) Start(th thread.Thread, name, instruction string) (Record, error) {
	instruction = strings.TrimSpace(instruction)
	if err := a.Check(name, instruction); err != nil {
		return Record{}, err
	}
	if !door.ValidThread(th.Name) {
		return Record{}, errors.New("bad thread name")
	}
	now := a.now()
	rec := Record{ID: newID(now), Project: name, Thread: th.Name, Title: th.Title, Instruction: instruction,
		Session: thread.NewID(), Prompt: instruction, State: Running, Started: now}
	if err := a.save(rec, true); err != nil {
		return Record{}, err
	}
	a.Yours.Append(now, thread.Who(Kind, th.Name), say.Say(a.Config.Lang(), "agent_started", name, rec.ID)+"\n"+instruction)
	if err := a.Detach(rec.ID); err != nil {
		a.update(rec.ID, func(r *Record) error {
			r.State, r.Why, r.Ended = Failed, "it could not be started", a.now()
			return nil
		})
		return Record{}, fmt.Errorf("the agent could not be started: %w", err)
	}
	return rec, nil
}

// project returns the person's project name, as it is now, when an agent may work in it: its
// folder checked and its token saved.
func (a *Agents) project(name string) (project.Project, error) {
	ps, err := project.Load(a.Paths.Home)
	if err != nil {
		return project.Project{}, err
	}
	pr, ok := ps[name]
	if !ok {
		return pr, fmt.Errorf("no project %q: propose it to the person first (kind: project)", name)
	}
	if err := pr.CheckDisk(a.Paths); err != nil {
		return pr, err
	}
	if _, err := a.creds(name, pr); err != nil {
		return pr, err
	}
	return pr, nil
}

// Remote reads a repository's origin, for the policy and the tokens.
func Remote(dir string) (forge.Remote, error) { return forge.RemoteOf(context.Background(), dir) }

// creds are the project's tokens: one per forge host its repositories live on, each the host's
// own or the project's one token (#108); with no origin read, the project's one token alone.
func (a *Agents) creds(name string, pr project.Project) ([]run.Cred, error) {
	hosts := pr.Forges(Remote)
	var out []run.Cred
	for _, h := range slices.Sorted(maps.Keys(hosts)) {
		t, err := project.TokenFor(a.Paths, name, h)
		if err != nil {
			return nil, err
		}
		out = append(out, run.Cred{Host: h, Forge: hosts[h], Token: t})
	}
	if len(out) == 0 {
		if _, err := project.Token(a.Paths, name); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Run runs the agent id, which Start or Answer marked running, and closes it: its state to your
// journal and the registry, its last message to the person, labelled as coming from outside.
func (a *Agents) Run(ctx context.Context, id string) error {
	rec, err := a.Get(id)
	if err != nil {
		return err
	}
	if rec.State != Running {
		return fmt.Errorf("the agent %s is %s, not running", id, rec.State)
	}
	if err := a.update(id, func(r *Record) error { r.Unanswered = 0; return nil }); err != nil {
		return err
	}
	spec, err := a.spec(rec)
	if err != nil {
		return a.close(rec, Failed, err.Error(), "")
	}
	res, err := a.Runner.Start(ctx, spec)
	now, _ := a.Get(id)
	state, why := closed(res, err, now.Unanswered)
	return errors.Join(err, a.close(rec, state, why, res.Text))
}

// spec is the run of an agent: its role, in its project's folder, its project's rules, limits and
// token, the engine's approval tool told which agent asks.
func (a *Agents) spec(rec Record) (run.Spec, error) {
	pr, err := a.project(rec.Project)
	if err != nil {
		return run.Spec{}, err
	}
	creds, err := a.creds(rec.Project, pr)
	if err != nil {
		return run.Spec{}, err
	}
	token, _ := project.Token(a.Paths, rec.Project) // the one token, for a host without its own
	env, err := run.AgentGit(filepath.Join(a.Paths.Agents, rec.ID), token, creds...)
	if err != nil {
		return run.Spec{}, err
	}
	mcp, err := a.mcpConfig(rec.ID)
	if err != nil {
		return run.Spec{}, err
	}
	allow := pr.Rules()
	for _, d := range pr.Domains {
		allow = append(allow, "WebFetch(domain:"+d+")")
	}
	// What looks like a secret in the project, by its name (#108) or its content (#3), is neither
	// read nor changed.
	var deny []string
	if real, err := filepath.EvalSymlinks(pr.Path); err == nil {
		for _, d := range (access.Given{Path: real, Held: access.FindIn(real).Files[real]}).Denies() {
			deny = append(deny, d, "Edit("+strings.TrimPrefix(d, "Read("))
		}
	}
	session := run.Session{Mode: run.NewSession, ID: rec.Session}
	if rec.Runs > 0 {
		session.Mode = run.Resume
	}
	return run.Spec{
		Kind: Kind, Role: run.Agent, Prompt: rec.Prompt, Dir: pr.Path,
		Tools: Tools, Allow: allow, Deny: deny, AllowedDomains: pr.Domains,
		MCPConfig: mcp, PromptTool: door.AskTool, Env: env,
		MaxTurns: pr.MaxTurns, Timeout: time.Duration(pr.Minutes) * time.Minute, Budget: pr.Budget,
		// An answer of the person resumes it: never refused for the daily budget.
		AnswersPerson: rec.Runs > 0,
		Session:       session,
	}, nil
}

// mcpConfig writes the MCP configuration of the agent's run: only the engine's approval tool.
func (a *Agents) mcpConfig(id string) (string, error) {
	b, err := json.MarshalIndent(map[string]any{"mcpServers": map[string]any{
		"assistant-ask": door.AgentAskServer(a.Paths, id)}}, "", "  ")
	if err != nil {
		return "", err
	}
	dir := filepath.Join(a.Paths.State, "mcp")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "agent-"+id+".json")
	return path, os.WriteFile(path, b, 0o600)
}

// closed says how a run ended, in the engine's words.
func closed(res run.Result, err error, unanswered int) (State, string) {
	switch {
	case errors.Is(err, run.ErrBudget):
		return Failed, "the daily budget is reached"
	case errors.Is(err, run.ErrTimeout):
		return Failed, "it ran out of time"
	case err != nil:
		return Failed, "its run failed"
	case res.IsError:
		return Failed, "it stopped on an error or a limit (turns, cost)"
	case unanswered > 0:
		return Waiting, fmt.Sprintf("%d request(s) unanswered", unanswered)
	}
	return Done, ""
}

// close records how the agent's run ended: its state in the agent, your journal and the registry
// (never its text); its last message to the person, labelled as coming from outside, kept in the
// outside journal, so that their answer under it resumes it (I9).
func (a *Agents) close(rec Record, state State, why, text string) error {
	now := a.now()
	lang := a.Config.Lang()
	errs := []error{a.update(rec.ID, func(r *Record) error {
		r.State, r.Why, r.Ended, r.Prompt = state, why, now, ""
		r.Runs++
		return nil
	})}
	label := say.Say(lang, "agent_label", rec.Project)
	if text = strings.TrimSpace(text); text != "" {
		errs = append(errs, a.Outside.Append(now, thread.Who(Kind+" "+rec.ID, rec.Thread), text))
		post := thread.NewPostID()
		a.Post(door.Command{Type: door.Post, ID: post, Thread: rec.Thread, Title: rec.Title,
			Label: label, Headline: headline(text), Text: text})
		errs = append(errs, a.Store.Update(rec.Thread, func(r *thread.Record) error {
			r.Last = now
			if r.Readers == nil {
				r.Readers = map[string]thread.Reader{}
			}
			r.Readers[post] = thread.Reader{Session: thread.Session{ID: rec.Session, Started: rec.Started, Last: now},
				Kind: Kind, Role: string(run.Agent), Label: label, From: string(registry.Agent), Agent: rec.ID}
			return nil
		}))
	}
	line := say.Say(lang, "agent_state", rec.Project, string(state))
	if why != "" {
		line += " (" + why + ")"
	}
	errs = append(errs, a.Yours.Append(now, thread.Who(Kind, rec.Thread), line),
		a.Registry.Record(registry.Entry{At: now, From: registry.Agent, Name: rec.Project, Thread: rec.Thread,
			Values: map[string]any{"agent": rec.ID, "state": string(state)}}))
	msg := "agent " + rec.ID + ": " + string(state)
	if a.Lock != nil {
		unlock, err := a.Lock()
		if err != nil {
			return errors.Join(append(errs, err)...)
		}
		defer unlock()
	}
	errs = append(errs, memory.WriteUpcoming(a.Paths.Home, now), journal.CommitPaths(a.Paths.Home, msg, "."),
		a.Outside.Commit(msg))
	return errors.Join(errs...)
}

// Answer resumes the agent id with the person's answer under its last message, in the background.
// While it runs, the answer waits for nothing: the person is told it is still working.
func (a *Agents) Answer(th thread.Thread, id, text string) error {
	rec, err := a.Get(id)
	if err != nil {
		return err
	}
	if rec.Thread != th.Name {
		return fmt.Errorf("the agent %s works in another thread", id)
	}
	busy := false
	err = a.update(id, func(r *Record) error {
		if r.State == Running {
			busy = true
			return nil
		}
		r.State, r.Prompt, r.Why, r.Unanswered = Running, text, "", 0
		return nil
	})
	if err != nil {
		return err
	}
	if busy {
		msg := say.Say(a.Config.Lang(), "agent_busy", rec.Project)
		a.Post(door.Command{Type: door.Post, ID: thread.NewPostID(), Thread: th.Name, Title: th.Title, Headline: msg, Text: msg})
		return nil
	}
	if err := a.Detach(id); err != nil {
		return errors.Join(err, a.close(rec, Failed, "it could not be started", ""))
	}
	return nil
}

// Ask tells the doors' service, for an approval the agent id requests, the thread where to ask
// the person and whether its project's policy allows it by itself. Only a running agent asks.
func (a *Agents) Ask(id, tool string, input map[string]any) (door.AgentAsk, error) {
	rec, err := a.Get(id)
	if err != nil {
		return door.AgentAsk{}, errors.New("no such agent")
	}
	if rec.State != Running {
		return door.AgentAsk{}, errors.New("the agent is not running")
	}
	pr, err := a.project(rec.Project)
	if err != nil {
		return door.AgentAsk{}, err
	}
	return door.AgentAsk{Thread: rec.Thread, Allowed: pr.Allows(tool, input, Remote)}, nil
}

// Answered counts an approval the person left without an answer: its run ends waiting for them.
func (a *Agents) Answered(id, choice string) {
	if choice != "" {
		return
	}
	a.update(id, func(r *Record) error { r.Unanswered++; return nil })
}

// Get returns the agent id.
func (a *Agents) Get(id string) (Record, error) {
	if !door.ValidAgent(id) {
		return Record{}, fmt.Errorf("%q is not an agent's id", id)
	}
	unlock, err := a.lock()
	if err != nil {
		return Record{}, err
	}
	defer unlock()
	return a.load(id)
}

func (a *Agents) dir() string { return filepath.Join(a.Paths.State, Dir) }

func (a *Agents) load(id string) (Record, error) {
	var r Record
	b, err := os.ReadFile(filepath.Join(a.dir(), id+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return r, fmt.Errorf("no agent %s", id)
	}
	if err != nil {
		return r, err
	}
	return r, json.Unmarshal(b, &r)
}

func (a *Agents) lock() (func(), error) {
	if err := os.MkdirAll(a.dir(), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(a.dir(), ".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	return func() { syscall.Flock(int(f.Fd()), syscall.LOCK_UN); f.Close() }, nil
}

// save writes rec; a new one must not exist yet.
func (a *Agents) save(rec Record, isNew bool) error {
	unlock, err := a.lock()
	if err != nil {
		return err
	}
	defer unlock()
	return a.write(rec, isNew)
}

func (a *Agents) write(rec Record, isNew bool) error {
	path := filepath.Join(a.dir(), rec.ID+".json")
	if _, err := os.Stat(path); isNew && err == nil {
		return fmt.Errorf("the agent %s exists", rec.ID)
	}
	b, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(path+".tmp", b, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

// update changes the agent id under the lock.
func (a *Agents) update(id string, change func(*Record) error) error {
	unlock, err := a.lock()
	if err != nil {
		return err
	}
	defer unlock()
	r, err := a.load(id)
	if err != nil {
		return err
	}
	if err := change(&r); err != nil {
		return err
	}
	return a.write(r, false)
}

func newID(now time.Time) string {
	b := make([]byte, 3)
	rand.Read(b)
	return now.UTC().Format("20060102-150405") + "-" + hex.EncodeToString(b)
}

// headline is the first line of text, cut for a notification.
func headline(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	if r := []rune(line); len(r) > 120 {
		line = string(r[:119]) + "…"
	}
	return line
}
