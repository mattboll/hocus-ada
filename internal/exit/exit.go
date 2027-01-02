// Package exit holds what leaves through her (docs/architecture.md § 3.5). A call of hers to a
// server's tool that can carry something out, or destroy, is stopped by the engine's hook before
// it runs, kept with its exact arguments, and shown to the person whole as a card. On their click
// the engine makes that call itself, once, in a short run with that tool alone and a hook that
// lets through only those arguments. She learns the outcome at once (#76), in the engine's words.
package exit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/mattboll/hocus-ada/internal/destination"
	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/journal"
	"github.com/mattboll/hocus-ada/internal/mcp"
	"github.com/mattboll/hocus-ada/internal/prompt"
	"github.com/mattboll/hocus-ada/internal/run"
	"github.com/mattboll/hocus-ada/internal/say"
	"github.com/mattboll/hocus-ada/internal/thread"
	"github.com/mattboll/hocus-ada/internal/tools"
)

// Limits of an exit's run (I19), and of what a card shows.
const (
	Kind     = "exit"
	MaxTurns = 4
	Timeout  = 2 * time.Minute
	Budget   = 0.3
	MaxArgs  = 64 << 10 // bytes of arguments a card shows whole; a bigger call is refused
	MaxShown = 300      // characters of the server's answer the person is shown
)

// Dir is where the engine keeps the exits, in its state: no run reads it.
const Dir = "exits"

// The engine's own calls a card may hold, which start only on the person's click: a web run on a
// brief she wrote herself (docs/architecture.md § 3.3, step 6 of #80), an agent on an instruction she
// wrote herself (§ 3.6, step 9 of #80).
const (
	EngineServer = "assistant"
	WebTool      = "read"
	AgentTool    = "start_agent"
)

// State is where an exit stands.
type State string

const (
	Waiting State = "waiting" // shown, until the person decides
	Running State = "running" // its run is going
	Done    State = "done"
	Dropped State = "dropped" // the person said no
	Failed  State = "failed"
	Unknown State = "unknown" // its run did not say how it ended
)

// Choices on an exit's buttons.
const (
	ChoiceDo   = "do"
	ChoiceDrop = "drop"
	// ChoiceAlways makes the call and approves its new destinations, so the next call to them
	// goes without a click (§ 3.5); on the card of a tool its server says nothing of, it makes the
	// call and classes the tool keep with the card's rule, so the next calls it covers go without
	// a click (#20).
	ChoiceAlways = "always"
)

// Record is a call stopped for the person, kept in the engine's state.
type Record struct {
	ID      string          `json:"id"` // the id of the post that shows it
	Thread  string          `json:"thread"`
	Title   string          `json:"title,omitempty"`
	Server  string          `json:"server"`
	Tool    string          `json:"tool"`
	Class   tools.Class     `json:"class"`
	Args    json.RawMessage `json:"args"`
	State   State           `json:"state"`
	Called  bool            `json:"called,omitempty"` // the hook let the call through, once
	Created time.Time       `json:"created"`
	Decided time.Time       `json:"decided,omitzero"`
	Told    bool            `json:"told,omitempty"` // the operator learnt the outcome right after the click
	// Result is what she learns of a web run started on the click: its state and the values the
	// engine validated, never its text.
	Result string `json:"result,omitempty"`
	// New are the call's destinations the person has not approved, when the engine knows them
	// all: the card offers to approve them with the call.
	New []destination.One `json:"new,omitempty"`
	// Always is the rule the person's "always" gives the tool, when its server says nothing of
	// it: keep, so that the next calls the rule covers go without a card (#20).
	Always tools.KeepRule `json:"always,omitzero"`
}

// Rule is the call's tool as Claude Code names it.
func (r Record) Rule() string { return tools.Rule(r.Server, r.Tool) }

// Web says whether the record is a web run's brief, not a call of a server of hers.
func (r Record) Web() bool { return r.Server == EngineServer && r.Tool == WebTool }

// Agent says whether the record is an agent's instruction, not a call of a server of hers.
func (r Record) Agent() bool { return r.Server == EngineServer && r.Tool == AgentTool }

// what is the card's subject, in the phrases' keys: the call's class, or web.
func (r Record) what() string {
	switch {
	case r.Web():
		return "web"
	case r.Agent():
		return "agent"
	}
	return string(r.Class)
}

// Exits keeps the exits of one folder.
type Exits struct {
	Paths   home.Paths
	Config  home.Config
	Post    func(door.Command) // to the person, through their door
	Yours   journal.Yours
	Outside journal.Outside
	Runner  *run.Runner
	// Lock takes the folder's exchange lock, for a call made on the person's click.
	Lock func() (func(), error)
	Now  func() time.Time
	// Web starts a web run on the brief of a card the person clicked, and returns its state and
	// what she may learn of it. Without it, such a card fails.
	Web func(ctx context.Context, th thread.Thread, args json.RawMessage) (State, string, error)
	// Agent starts an agent on the instruction of a card the person clicked, likewise.
	Agent func(ctx context.Context, th thread.Thread, args json.RawMessage) (State, string, error)
}

// New returns the exits of the folder p.
func New(p home.Paths, c home.Config, post func(door.Command)) *Exits {
	return &Exits{Paths: p, Config: c, Post: post, Yours: journal.OpenYours(p), Outside: journal.OpenOutside(p),
		Runner: &run.Runner{Paths: p, Config: c}}
}

func (x *Exits) now() time.Time {
	if x.Now != nil {
		return x.Now()
	}
	return time.Now()
}

// Stops says whether a call of that class is stopped for the person: what can carry something out
// or destroy, and, until the engine checks its arguments (step 4), what keeps.
func Stops(c tools.Class) bool { return c == tools.Keep || c == tools.Exit || c == tools.Destroy }

// Stop keeps a call the hook stopped and shows it to the person, unless the same call already
// waits in the thread. It returns the record shown.
func (x *Exits) Stop(th thread.Thread, server, tool string, class tools.Class, args json.RawMessage) (Record, error) {
	return x.StopNew(th, server, tool, class, args, nil)
}

// StopNew is Stop for a call whose destinations the engine knows, unapproved the new ones: its
// card offers to make the call and approve them.
func (x *Exits) StopNew(th thread.Thread, server, tool string, class tools.Class, args json.RawMessage, unapproved []destination.One) (Record, error) {
	return x.StopWith(th, server, tool, class, args, unapproved, nil)
}

// StopWith is StopNew for an exit tool its server says nothing of, too: with always, the rule the
// tool would be kept with, its card offers to make the call and keep the tool so (#20).
func (x *Exits) StopWith(th thread.Thread, server, tool string, class tools.Class, args json.RawMessage, unapproved []destination.One, always tools.KeepRule) (Record, error) {
	if !Stops(class) {
		return Record{}, fmt.Errorf("a %s call is not stopped", class)
	}
	if len(args) > MaxArgs {
		return Record{}, fmt.Errorf("this call's arguments are too long to show the person whole (%d bytes, at most %d)", len(args), MaxArgs)
	}
	block, notes, err := x.card(server, tool, args)
	if err != nil {
		return Record{}, err
	}
	rec := Record{ID: thread.NewPostID(), Thread: th.Name, Title: th.Title, Server: server, Tool: tool,
		Class: class, Args: args, State: Waiting, Created: x.now(), New: unapproved}
	if class == tools.Exit && len(unapproved) == 0 && always != nil {
		rec.Always = always
	}
	again := false
	err = x.update(func(all map[string]*Record) error {
		for _, q := range all {
			if q.State == Waiting && q.Thread == th.Name && q.Server == server && q.Tool == tool && same(q.Args, args) {
				rec, again = *q, true
				return nil
			}
		}
		all[rec.ID] = &rec
		return nil
	})
	if err != nil || again {
		return rec, err
	}
	x.post(rec, block, notes)
	return rec, nil
}

// ShowAgain posts again, with their ids, the cards of the thread still waiting for the person
// that were made after since: the door they write from now did not see them (#1). It returns
// how many.
func (x *Exits) ShowAgain(threadName string, since time.Time) (int, error) {
	waiting, err := x.Waiting()
	if err != nil {
		return 0, err
	}
	n := 0
	for _, rec := range waiting {
		if rec.Thread != threadName || !rec.Created.After(since) {
			continue
		}
		block, notes, err := x.card(rec.Server, rec.Tool, rec.Args)
		if err != nil {
			continue
		}
		x.post(rec, block, notes)
		n++
	}
	return n, nil
}

// post shows the card of rec to the person.
func (x *Exits) post(rec Record, block string, notes []string) {
	lang := x.Config.Lang()
	head := say.Say(lang, "exit_headline_"+rec.what(), serverName(x.Paths.Home, rec.Server), rec.Tool)
	if rec.Web() || rec.Agent() {
		head = say.Say(lang, "exit_headline_"+rec.what())
	}
	// The call as the person reads it (#72): the destinations never approved first, its arguments
	// in one block shown as they are, then what the engine says of them.
	text := head + "\n\n"
	answer := say.Say(lang, "exit_without_buttons", rec.ID)
	buttons := []door.Button{{Choice: ChoiceDo, Label: say.Say(lang, "exit_do_"+rec.what()), Style: style(rec.Class)}}
	switch {
	case len(rec.New) > 0:
		text += newNote(lang, rec.New) + "\n\n"
		answer = say.Say(lang, "exit_without_buttons_always", rec.ID)
		buttons = append(buttons, door.Button{Choice: ChoiceAlways, Label: say.Say(lang, "exit_do_always")})
	case rec.Always != nil:
		answer = say.Say(lang, "exit_without_buttons_keep", rec.ID)
		buttons = append(buttons, door.Button{Choice: ChoiceAlways, Label: say.Say(lang, "exit_do_keep_always")})
	}
	text += fenced(block)
	if len(notes) > 0 {
		text += "\n\n" + strings.Join(notes, "\n")
	}
	if rec.Always != nil {
		text += "\n\n" + say.Say(lang, "exit_keep_note", serverName(x.Paths.Home, rec.Server), rec.Tool, ruleShown(lang, rec.Always))
	}
	buttons = append(buttons, door.Button{Choice: ChoiceDrop, Label: say.Say(lang, "exit_drop")})
	x.Post(door.Command{Type: door.Post, ID: rec.ID, Ask: rec.ID, Thread: rec.Thread, Title: rec.Title,
		Label: say.Say(lang, "exit_label"), Headline: head, Text: text, Answer: answer, Buttons: buttons})
}

func style(c tools.Class) string {
	if c == tools.Destroy {
		return "danger"
	}
	return "primary"
}

// Arguments is a call's arguments as the card shows them: each one, in full, by name; a text as
// it is, anything else as JSON.
func Arguments(args json.RawMessage) (string, error) {
	var m map[string]any
	dec := json.NewDecoder(bytes.NewReader(args))
	dec.UseNumber()
	if len(bytes.TrimSpace(args)) == 0 {
		return "(no argument)", nil
	}
	if err := dec.Decode(&m); err != nil {
		return "", errors.New("the engine could not read the call's arguments")
	}
	if len(m) == 0 {
		return "(no argument)", nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for i, k := range keys {
		if i > 0 {
			b.WriteString("\n")
		}
		v := m[k]
		if s, ok := v.(string); ok {
			if strings.Contains(s, "\n") {
				fmt.Fprintf(&b, "%s:\n```\n%s\n```", k, strings.ReplaceAll(s, "```", "`\u200b``"))
			} else {
				fmt.Fprintf(&b, "%s: %s", k, s)
			}
			continue
		}
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		enc.Encode(v)
		j := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
		if bytes.ContainsRune(j, '\n') {
			fmt.Fprintf(&b, "%s:\n```\n%s\n```", k, j)
		} else {
			fmt.Fprintf(&b, "%s: %s", k, j)
		}
	}
	return b.String(), nil
}

// same says whether two calls' arguments are the same values, whatever their spacing.
func same(a, b json.RawMessage) bool {
	var x, y any
	da, db := json.NewDecoder(bytes.NewReader(a)), json.NewDecoder(bytes.NewReader(b))
	da.UseNumber()
	db.UseNumber()
	if len(bytes.TrimSpace(a)) == 0 && len(bytes.TrimSpace(b)) == 0 {
		return true
	}
	if da.Decode(&x) != nil || db.Decode(&y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

// Allow decides, for the hook of the run that makes the exit id, on the call it is about to
// make: only that tool, with exactly those arguments, once. It returns why not, or "".
func (x *Exits) Allow(id, tool string, args json.RawMessage) string {
	why := ""
	err := x.update(func(all map[string]*Record) error {
		q, ok := all[id]
		switch {
		case !ok || q.State != Running:
			why = "no call of this run is approved"
		case tool != q.Rule():
			why = "this run makes " + q.Rule() + " only"
		case !same(q.Args, args):
			why = "these are not the arguments the person approved: call " + q.Rule() + " with exactly those of the task"
		case q.Called:
			why = "the call was already made: it is made once"
		default:
			q.Called = true
		}
		return nil
	})
	if err != nil {
		return "the engine could not check the call"
	}
	return why
}

// Decide applies the person's click on the exit shown in the post id: Do makes the call, once;
// Drop leaves everything as it is. It returns false when id is not an exit's post.
func (x *Exits) Decide(ctx context.Context, id, choice string) (bool, error) {
	var rec Record
	found, was := false, State("")
	if err := x.update(func(all map[string]*Record) error {
		if q, ok := all[id]; ok {
			found, was, rec = true, q.State, *q
			if q.State == Waiting {
				q.State = Running
			}
		}
		return nil
	}); err != nil || !found {
		return found, err
	}
	if was != Waiting {
		x.say(rec, "exit_was_"+string(was))
		return true, nil
	}
	if x.Lock != nil {
		unlock, err := x.Lock()
		if err != nil {
			x.close(rec, Waiting)
			return true, err
		}
		defer unlock()
	}
	if choice == ChoiceAlways {
		switch {
		case len(rec.New) > 0:
			if err := x.approve(rec); err != nil {
				x.close(rec, Waiting)
				return true, err
			}
		case rec.Always != nil:
			if err := x.keep(rec); err != nil {
				x.close(rec, Waiting)
				return true, err
			}
			// The call is made as the tool is classified now: keep.
			rec.Class = tools.Keep
			if err := x.update(func(all map[string]*Record) error {
				if q, ok := all[rec.ID]; ok {
					q.Class = tools.Keep
				}
				return nil
			}); err != nil {
				return true, err
			}
		}
		choice = ChoiceDo
	}
	if choice != ChoiceDo {
		x.say(rec, "exit_dropped", serverName(x.Paths.Home, rec.Server), rec.Tool)
		return true, errors.Join(x.close(rec, Dropped), x.journal(rec, Dropped, ""))
	}
	if rec.Web() || rec.Agent() {
		return true, x.engine(ctx, rec)
	}
	state, answer, err := x.run(ctx, rec)
	switch {
	case err != nil:
		state, answer = Failed, err.Error()
		x.say(rec, "exit_failed", serverName(x.Paths.Home, rec.Server), rec.Tool, answer)
	case state == Done:
		x.say(rec, "exit_done", serverName(x.Paths.Home, rec.Server), rec.Tool, shown(answer))
	case state == Failed:
		x.say(rec, "exit_failed", serverName(x.Paths.Home, rec.Server), rec.Tool, shown(answer))
	default:
		x.say(rec, "exit_unknown", serverName(x.Paths.Home, rec.Server), rec.Tool)
	}
	return true, errors.Join(x.close(rec, state), x.journal(rec, state, answer))
}

func shown(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > MaxShown {
		s = string(r[:MaxShown-1]) + "…"
	}
	if s == "" {
		return "-"
	}
	return s
}

// approve writes the call's new destinations in settings/destinations.json, on the person's
// click, and commits it in her folder.
func (x *Exits) approve(rec Record) error {
	d, err := destination.Load(x.Paths.Home)
	if err != nil {
		return err
	}
	path := filepath.Join(x.Paths.Home, destination.File)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(path+".tmp", []byte(d.With(rec.New...).Text()), 0o600); err != nil {
		return err
	}
	if err := os.Rename(path+".tmp", path); err != nil {
		return err
	}
	if err := journal.Git(x.Paths.Home, "add", "--", destination.File); err != nil {
		return err
	}
	return journal.Git(x.Paths.Home, "commit", "-q", "-m", "destinations: "+destination.Names(rec.New)+" approved", "--", destination.File)
}

// keep classes the call's tool keep with the card's rule in settings/tools.json, on the person's
// click, and commits it in her folder (#20). It refuses when the tool is no longer an exit: the
// card was made for that class.
func (x *Exits) keep(rec Record) error {
	c, err := tools.Load(x.Paths.Home)
	if err != nil {
		return err
	}
	s, ok := c[rec.Server]
	if !ok || s.Family != tools.Data || s.Tools[rec.Tool] != tools.Exit || s.Keep[rec.Tool] != nil {
		return fmt.Errorf("%s · %s is no longer classified as the card was made for: nothing changed", rec.Server, rec.Tool)
	}
	s.Tools = maps.Clone(s.Tools)
	s.Tools[rec.Tool] = tools.Keep
	s.Keep = maps.Clone(s.Keep)
	if s.Keep == nil {
		s.Keep = map[string]tools.KeepRule{}
	}
	s.Keep[rec.Tool] = rec.Always
	if err := s.Check(); err != nil {
		return err
	}
	path := filepath.Join(x.Paths.Home, tools.File)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(path+".tmp", []byte(c.With(rec.Server, s).Text()), 0o600); err != nil {
		return err
	}
	if err := os.Rename(path+".tmp", path); err != nil {
		return err
	}
	if err := journal.Git(x.Paths.Home, "add", "--", tools.File); err != nil {
		return err
	}
	return journal.Git(x.Paths.Home, "commit", "-q", "-m", "rights: "+rec.Server+" · "+rec.Tool+" kept on the person's word", "--", tools.File)
}

// ruleShown is a keep rule as a card shows it: each argument and what it may hold, or that the
// tool has none.
func ruleShown(lang string, r tools.KeepRule) string {
	if len(r) == 0 {
		return say.Say(lang, "exit_keep_no_argument")
	}
	keys := make([]string, 0, len(r))
	for a := range r {
		keys = append(keys, a)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, a := range keys {
		parts[i] = a + " (" + say.Say(lang, "exit_keep_kind_"+string(r[a])) + ")"
	}
	return strings.Join(parts, ", ")
}

// engine makes the engine's own call of a card the person clicked: a web run on its brief, or an
// agent on its instruction, exactly as shown. What a web run finds, or what an agent ends with,
// goes to the person in its own message; she learns its state and what the engine may tell her.
func (x *Exits) engine(ctx context.Context, rec Record) error {
	start := x.Web
	if rec.Agent() {
		start = x.Agent
	}
	state, result := Failed, "it cannot start here"
	var err error
	if start != nil {
		state, result, err = start(ctx, thread.Thread{Name: rec.Thread, Title: rec.Title}, rec.Args)
		if err != nil {
			state, result = Failed, err.Error()
		}
	}
	switch state {
	case Done:
		x.say(rec, "exit_"+rec.what()+"_done")
	case Failed:
		x.say(rec, "exit_"+rec.what()+"_failed", shown(result))
	default:
		x.say(rec, "exit_unknown", serverName(x.Paths.Home, rec.Server), rec.Tool)
	}
	errs := []error{x.update(func(all map[string]*Record) error {
		if q, ok := all[rec.ID]; ok {
			q.Result = result
		}
		return nil
	})}
	return errors.Join(append(errs, x.close(rec, state), x.journal(rec, state, ""))...)
}

// run makes the call: a run in the role exit, the call's server alone, its tool alone, the hook
// letting through only the approved arguments, once.
func (x *Exits) run(ctx context.Context, rec Record) (State, string, error) {
	c, err := tools.Load(x.Paths.Home)
	if err != nil {
		return Failed, "", err
	}
	if cl := c[rec.Server].Tools[rec.Tool]; cl != rec.Class {
		return Failed, "", fmt.Errorf("%s · %s is no longer classified %s", rec.Server, rec.Tool, rec.Class)
	}
	hook, err := Hook(x.Paths, rec.ID)
	if err != nil {
		return Failed, "", err
	}
	task := prompt.Task("exit", map[string]string{"TOOL": rec.Rule(), "ARGS": string(rec.Args)})
	spec := run.Spec{Kind: Kind, Role: run.Exiter, Prompt: task, Allow: []string{rec.Rule()}, Hook: hook,
		AnswersPerson: true, MaxTurns: MaxTurns, Timeout: Timeout, Budget: Budget, Session: run.Session{Mode: run.NoSession}}
	cleanup := func() {}
	if tools.IsConnector(rec.Server) {
		spec.Connectors = true
	} else if spec.MCPConfig, cleanup, err = x.config(rec.Server); err != nil {
		return Failed, "", err
	}
	defer cleanup()
	out, err := x.Runner.Start(ctx, spec)
	called := x.called(rec.ID)
	switch {
	case errors.Is(err, run.ErrTimeout):
		if !called {
			return Failed, "the run ended before making the call: nothing was sent", nil
		}
		return Unknown, "", nil
	case err != nil:
		return Failed, "", errors.New("the exit's run did not run")
	case !called:
		// What the run says is checked against the call its hook let through.
		return Failed, "the run did not make the call: nothing was sent", nil
	case out.IsError:
		return Unknown, "", nil
	}
	state, answer := parse(out.Text)
	return state, answer, nil
}

func (x *Exits) called(id string) bool {
	r, _ := x.Get(id)
	return r.Called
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

// config is an MCP configuration with the call's server alone.
func (x *Exits) config(server string) (string, func(), error) {
	servers, err := mcp.Servers(x.Paths.Home)
	if err != nil {
		return "", func() {}, err
	}
	s, ok := servers[server]
	if !ok {
		return "", func() {}, fmt.Errorf("%s is not in mcp.json", server)
	}
	b, err := json.MarshalIndent(map[string]any{"mcpServers": map[string]mcp.Server{server: s}}, "", "  ")
	if err != nil {
		return "", func() {}, err
	}
	dir := filepath.Join(x.Paths.State, "mcp")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", func() {}, err
	}
	f, err := os.CreateTemp(dir, "exit-*.json")
	if err != nil {
		return "", func() {}, err
	}
	defer f.Close()
	if _, err := f.Write(b); err != nil {
		return "", func() {}, err
	}
	return f.Name(), func() { os.Remove(f.Name()) }, nil
}

// Hook is the command Claude Code runs before each call of the run that makes the exit id.
func Hook(p home.Paths, id string) (string, error) {
	if !thread.ValidPostID(id) {
		return "", fmt.Errorf("%q is not an exit's id", id)
	}
	for _, s := range []string{p.Engine, p.Home} {
		if s == "" || strings.ContainsAny(s, "'\n") {
			return "", fmt.Errorf("%q cannot be given to a hook", s)
		}
	}
	return "'" + p.Engine + "' hook-exit '" + p.Home + "' " + id, nil
}

// Tell claims, once, the outcome of the exit id the person decided, for a turn of the operator's
// right after the click (#76). The line is the engine's: what the server answered is outside
// content, and goes to the person only.
func (x *Exits) Tell(id string) (Record, string, bool, error) {
	var rec Record
	found := false
	err := x.update(func(all map[string]*Record) error {
		q, ok := all[id]
		if !ok || q.Told || q.State == Waiting || q.State == Running {
			return nil
		}
		q.Told, rec, found = true, *q, true
		return nil
	})
	if !found {
		return rec, "", false, err
	}
	what := rec.Server + " · " + rec.Tool
	var line string
	if rec.Web() {
		switch rec.State {
		case Done:
			line = "The person said yes, and the engine ran your web search on your brief. It answered: " + rec.Result
		case Dropped:
			line = "The person said no to your web search: nothing was searched."
		default:
			line = "The person said yes, but your web search failed: " + rec.Result
		}
		return rec, line, true, err
	}
	if rec.Agent() {
		switch rec.State {
		case Done:
			line = "The person said yes, and the engine started your agent on your instruction: " + rec.Result
		case Dropped:
			line = "The person said no to your agent: nothing was started."
		default:
			line = "The person said yes, but your agent could not start: " + rec.Result
		}
		return rec, line, true, err
	}
	switch rec.State {
	case Done:
		line = "The person said yes, and the engine made your call " + what + ": the server says it is done."
	case Dropped:
		line = "The person said no to your call " + what + ": nothing was done."
	case Failed:
		line = "The person said yes, but your call " + what + " failed: nothing was done, or the server refused it. They saw why."
	default:
		line = "The person said yes, but nobody knows whether your call " + what + " was made: it is not made again; they check before you try another way."
	}
	return rec, line, true, err
}

// Recover closes the exits left running when the engine stopped: nobody knows whether they were
// made, so they are not made again, and the person is told.
func (x *Exits) Recover() error {
	var stuck []Record
	err := x.update(func(all map[string]*Record) error {
		for _, q := range all {
			if q.State == Running {
				stuck = append(stuck, *q)
			}
		}
		return nil
	})
	for _, rec := range stuck {
		x.say(rec, "exit_unknown", serverName(x.Paths.Home, rec.Server), rec.Tool)
		err = errors.Join(err, x.close(rec, Unknown), x.journal(rec, Unknown, ""))
	}
	return err
}

// journal writes the outcome in your journal, in the engine's words, and what the server answered
// in the outside journal: it is outside content.
func (x *Exits) journal(rec Record, state State, answer string) error {
	lang := x.Config.Lang()
	now := x.now()
	errs := []error{x.Yours.Append(now, thread.Who(thread.You, rec.Thread), say.Say(lang, "journal_exit_"+string(state), serverName(x.Paths.Home, rec.Server), rec.Tool))}
	if answer != "" {
		errs = append(errs, x.Outside.Append(now, rec.Server+" · "+rec.Thread, answer), x.Outside.Commit("an exit's answer"))
	}
	errs = append(errs, journal.CommitPaths(x.Paths.Home, "an exit through "+rec.Server, "journal"))
	return errors.Join(errs...)
}

func (x *Exits) close(rec Record, state State) error {
	now := x.now()
	return x.update(func(all map[string]*Record) error {
		if q, ok := all[rec.ID]; ok {
			q.State = state
			if state != Waiting {
				q.Decided = now
			}
		}
		return nil
	})
}

// say posts a short line of the engine's in the exit's thread.
func (x *Exits) say(rec Record, key string, args ...any) {
	msg := say.Say(x.Config.Lang(), key, args...)
	x.Post(door.Command{Type: door.Post, ID: thread.NewPostID(), Thread: rec.Thread, Title: rec.Title, Headline: oneLine(msg), Text: msg})
}

func oneLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return strings.TrimRightFunc(s, unicode.IsSpace)
}

// Waiting returns the exits waiting for the person, oldest first.
func (x *Exits) Waiting() ([]Record, error) {
	var out []Record
	err := x.update(func(all map[string]*Record) error {
		for _, r := range all {
			if r.State == Waiting {
				out = append(out, *r)
			}
		}
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Created.Before(out[j].Created) })
	return out, err
}

// Pending says whether id is an exit's post, whatever its state: a click on it is the exits'.
func (x *Exits) Pending(id string) bool {
	_, ok := x.Get(id)
	return ok
}

// Get returns the exit shown in the post id.
func (x *Exits) Get(id string) (Record, bool) {
	var r Record
	found := false
	x.update(func(all map[string]*Record) error {
		if q, ok := all[id]; ok {
			r, found = *q, true
		}
		return nil
	})
	return r, found
}

// update changes the exits under a lock, in the engine's state.
func (x *Exits) update(change func(map[string]*Record) error) error {
	dir := filepath.Join(x.Paths.State, Dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(dir, "exits.json")
	lf, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lf.Close()
	if err := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(lf.Fd()), syscall.LOCK_UN)
	all := map[string]*Record{}
	if b, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(b, &all); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := change(all); err != nil {
		return err
	}
	b, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(path+".tmp", b, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}
