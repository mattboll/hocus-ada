package reader

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/mattboll/hocus-ada/internal/browser"
	"github.com/mattboll/hocus-ada/internal/deposit"
	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/form"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/journal"
	"github.com/mattboll/hocus-ada/internal/registry"
	"github.com/mattboll/hocus-ada/internal/resources"
	"github.com/mattboll/hocus-ada/internal/run"
	"github.com/mattboll/hocus-ada/internal/say"
	"github.com/mattboll/hocus-ada/internal/thread"
	"github.com/mattboll/hocus-ada/internal/tools"
)

// Limits of a reader's run (I19).
const (
	MaxTurns = 30
	Timeout  = 15 * time.Minute
)

// Kind is the run kind of readers, for the model and the costs.
const Kind = "reader"

// StyleFile is how the person likes to be written to, in her memory.
const StyleFile = "memory/style.md"

// State is how a reader ended, as the operator sees it: closed, nothing free.
type State string

const (
	Done   State = "done"
	Wrote  State = "wrote to the person" // a message, without a form
	Failed State = "failed"
)

// TextMax is the most of a web run's text the operator is given, in characters: past it, the
// person gets the whole text too.
const TextMax = 20000

// Outcome is what a reader's run gives back. Only State, Values, Rejected and Text, through
// ForOperator, may reach the operator.
type Outcome struct {
	State     State
	Values    map[string]any
	Rejected  map[string]string
	Text      string            // what she wrote, for the operator who started her in a conversation (#5)
	Proposals map[string]string // for the person only (I7)
	Why       string            // when failed: a reason of the engine's, never her words
	Cost      float64           // the run's estimated cost, for the engine
}

// ForOperator is the part of the outcome the operator may read.
func (o Outcome) ForOperator() map[string]any {
	out := map[string]any{"state": string(o.State)}
	if o.State == Done {
		r := form.Result{Values: o.Values, Rejected: o.Rejected}
		for k, v := range r.ForOperator() {
			out[k] = v
		}
	}
	if o.Text != "" {
		out["text"] = o.Text
	}
	if o.Why != "" {
		out["why"] = o.Why
	}
	return out
}

// Request is what the operator asks: a skill, the identifiers she has (paths, ids), her brief.
type Request struct {
	Skill   string
	Targets []string
	Brief   string
	From    registry.From // who starts her: the operator (reader, the default) or the clock (mission)
	// Operator says the operator started her in a conversation: what she writes comes back to the
	// operator, whose conversation it marks, and not to the person (#5).
	Operator bool
}

// Readers starts readers in one folder.
type Readers struct {
	Paths    home.Paths
	Config   home.Config
	Runner   *run.Runner
	Outside  journal.Outside
	Yours    journal.Yours      // her values only, never her text (I20, I2)
	Registry registry.Registry  // her values (I6)
	Post     func(door.Command) // to the person, through their door
	// ProposeItem shows the person a reader's proposal for a list, never the operator (I7).
	ProposeItem func(th thread.Thread, list, item string) error
	Now         func() time.Time
	// ListTools returns a server's tools now; a tools.Lister of her folder when nil.
	ListTools func(ctx context.Context, server string) ([]tools.Tool, error)
	// Deposits puts a form's file in the resource its skill deposits in; those of her folder, posted
	// with Post, when nil.
	Deposits *deposit.Deposits
	// Before, when set, takes what a reader wrote before it is handed out, and returns what is: the
	// engine's own readers keep their blocks this way (improving's draft issues).
	Before func(text string) string
}

// New returns the readers of the folder p.
func New(p home.Paths, c home.Config, post func(door.Command)) *Readers {
	return &Readers{Paths: p, Config: c, Post: post,
		Runner:   &run.Runner{Paths: p, Config: c},
		Outside:  journal.OpenOutside(p),
		Yours:    journal.OpenYours(p),
		Registry: registry.Open(p.Home),
	}
}

func (r *Readers) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// Spec is the run of a skill: the role of its family, its tools only, its own session.
func Spec(sk Skill) (run.Spec, error) {
	s := run.Spec{Kind: Kind, MaxTurns: MaxTurns, Timeout: Timeout}
	if sk.Minutes > 0 {
		s.Timeout = time.Duration(sk.Minutes) * time.Minute
	}
	switch sk.Reads.Family {
	case Files:
		s.Role = run.Reader
		if len(sk.Reads.Globs) > 0 {
			s.Tools = []string{"Read", "Grep", "Glob"}
		}
		for _, g := range sk.Reads.Globs {
			s.Allow = append(s.Allow, "Read(/"+g+")")
		}
	case Web:
		s.Role = run.WebReader
		s.Tools = []string{"WebSearch", "WebFetch"}
		s.Allow = []string{"WebSearch"}
		if len(sk.Reads.Domains) == 0 {
			s.Allow = append(s.Allow, "WebFetch")
		}
		for _, d := range sk.Reads.Domains {
			s.Allow = append(s.Allow, "WebFetch(domain:"+d+")")
		}
		s.AllowedDomains = sk.Reads.Domains
		if src := sk.Reads.Source; src != "" {
			if !filepath.IsAbs(src) || filepath.Clean(src) != src {
				return s, fmt.Errorf("skill %s: its source folder is absolute and clean", sk.Name)
			}
			s.Tools = append(s.Tools, "Read", "Grep", "Glob")
			// Read alone: its rule also holds Grep and Glob to that folder, where an allow rule
			// for them would open every folder to them (TestRealReadsOnlyItsFolder).
			s.Allow = append(s.Allow, "Read(/"+src+"/**)")
			s.Dir = src
		}
	default:
		return s, fmt.Errorf("skill %s reads nothing", sk.Name)
	}
	return s, nil
}

// CheckRequest checks what a request holds besides its skill: its targets and its brief.
func CheckRequest(q Request) error {
	if len(q.Targets) > 50 {
		return errors.New("at most 50 targets")
	}
	for _, t := range q.Targets {
		if t == "" || len(t) > 500 || strings.IndexFunc(t, unicode.IsControl) >= 0 {
			return fmt.Errorf("target %q: an identifier on one line, at most 500 characters", t)
		}
	}
	if len(q.Brief) > 8000 {
		return errors.New("the brief is longer than 8000 characters")
	}
	return nil
}

// Read starts a reader on the skill of q in the thread th, and waits for her.
func (r *Readers) Read(ctx context.Context, th thread.Thread, q Request) (Outcome, error) {
	sk, err := LoadSkill(r.Paths.Home, q.Skill)
	if err != nil {
		return Outcome{}, err
	}
	if err := CheckRequest(q); err != nil {
		return Outcome{}, err
	}
	return r.start(ctx, th, sk, r.prompt(sk, q), q.From, q.Operator)
}

// Start runs the reader of the skill sk in the thread th, with prompt as her first message:
// the clock starts its own readers this way (the watch, imagining). from says who started her,
// for the registry.
func (r *Readers) Start(ctx context.Context, th thread.Thread, sk Skill, prompt string, from registry.From) (Outcome, error) {
	return r.start(ctx, th, sk, prompt, from, false)
}

func (r *Readers) start(ctx context.Context, th thread.Thread, sk Skill, prompt string, from registry.From, toOperator bool) (Outcome, error) {
	spec, err := Spec(sk)
	if err != nil {
		return Outcome{}, err
	}
	if sk.Reads.Source != "" {
		// A run that has the web reads public code only: nothing of her folder, nor of the engine's
		// state (I1).
		spec.Deny = append(spec.Deny, "Read(/"+r.Paths.Home+"/**)", "Read(/"+r.Paths.State+"/**)")
	}
	spec.Prompt = prompt
	spec.Session = run.Session{Mode: run.NewSession, ID: thread.NewID()}
	if err := r.withServers(ctx, &spec, sk); err != nil {
		return Outcome{State: Failed, Why: err.Error()}, nil
	}
	if sk.Browser {
		finish, err := r.withBrowser(&spec, sk)
		if err != nil {
			return Outcome{State: Failed, Why: err.Error()}, nil
		}
		spec.Prompt += browserPrompt(sk, r.Config.Browser)
		defer func() { r.tellRefused(th, sk, finish()) }()
	}
	res, err := r.Runner.Start(ctx, spec)
	rd := thread.Reader{
		Session: thread.Session{ID: spec.Session.ID, Started: r.now(), Last: r.now()},
		Kind:    spec.Kind, Role: string(spec.Role), Label: sk.Name, Skill: sk.Name, From: string(from),
	}
	if why := failure(res, err); why != "" {
		return Outcome{State: Failed, Why: why, Cost: res.CostUSD}, nil
	}
	out, err := r.deliver(ctx, th, rd, &sk, res.Text, toOperator)
	out.Cost = res.CostUSD
	return out, err
}

// failure says why a run failed, in the engine's words, or "" when it did not.
func failure(res run.Result, err error) string {
	switch {
	case errors.Is(err, run.ErrBudget):
		return "the daily budget is reached"
	case errors.Is(err, run.ErrTimeout):
		return "the reader ran out of time"
	case err != nil, res.IsError:
		return "the reader's run failed"
	case strings.TrimSpace(res.Text) == "":
		return "the reader wrote nothing"
	}
	return ""
}

// deliver hands out what a reader wrote: her message, in the outside journal, to the operator
// when she started her in a conversation (#5), to the person otherwise, labelled as coming from
// outside; her form validated (I6). An answer of the person's under her message goes to the
// operator, like any message of theirs: no reader is resumed (one voice).
func (r *Readers) deliver(ctx context.Context, th thread.Thread, rd thread.Reader, sk *Skill, text string, toOperator bool) (Outcome, error) {
	if r.Before != nil {
		text = r.Before(text)
	}
	msg, raw, hasForm := Split(text)
	var errs []error
	if msg != "" {
		now := r.now()
		errs = append(errs, r.Outside.Append(now, rd.Label+" · "+th.Name, msg))
		if cut := []rune(msg); !toOperator || len(cut) > TextMax {
			r.Post(door.Command{Type: door.Post, ID: thread.NewPostID(), Thread: th.Name, Title: th.Title,
				Label: say.Say(r.Config.Lang(), "from_outside", rd.Label), Headline: headline(msg), Text: msg})
		}
	}
	var out Outcome
	switch {
	case hasForm:
		f := sk.Form
		dir := ""
		if sk.Browser {
			dir = browser.Folder(r.Config, r.Paths, rd.Session.ID)
			f = downloadsForm(f, dir)
		}
		v := form.Validate(f, []byte(raw), form.Lists{Home: r.Paths.Home})
		if sk.Browser {
			errs = append(errs, r.keepDownloads(f, dir, rd.Session.ID, &v))
		}
		out = Outcome{State: Done, Values: v.Values, Rejected: v.Rejected, Proposals: v.Proposals}
		errs = append(errs, r.record(th, rd, sk.Name, out), r.propose(th, sk.Form, out))
		if file, ok := v.Values[DepositField(*sk)].(string); ok && sk.Deposits != "" {
			errs = append(errs, r.deposit(ctx, th, rd, *sk, file, SortValues(*sk, v.Values)))
		}
	case msg != "":
		out = Outcome{State: Wrote}
	default:
		out = Outcome{State: Failed, Why: "the reader wrote nothing"}
	}
	if toOperator && msg != "" {
		out.Text = forOperator(msg)
	}
	return out, errors.Join(errs...)
}

// forOperator is the text the operator is given: whole up to TextMax, cut past it, saying the
// person got it whole.
func forOperator(msg string) string {
	if r := []rune(msg); len(r) > TextMax {
		return string(r[:TextMax]) + "\n\n[cut here: the person got the whole text, labelled as coming from outside]"
	}
	return msg
}

// deposit puts the file of a validated form in the resource the skill deposits in: the engine
// does it, from typed values, never the reader (§ 3.9). A failure is said to the person.
func (r *Readers) deposit(ctx context.Context, th thread.Thread, rd thread.Reader, sk Skill, file string, values map[string]string) error {
	d := r.Deposits
	if d == nil {
		d = deposit.New(r.Paths, r.Config, r.Post)
		d.Runner, d.Registry, d.Yours, d.Now = r.Runner, r.Registry, r.Yours, r.Now
	}
	if err := CheckDeposits(r.Paths.Home, sk); err != nil {
		return err
	}
	return d.Start(ctx, th, sk.Name, rd.Label, sk.Deposits, file, values)
}

// record writes a form's validated values in the registry and in your journal: the values and
// the names of the rejected fields, never a rejected value, a proposal or her text (I6, I7, I20).
func (r *Readers) record(th thread.Thread, rd thread.Reader, skill string, out Outcome) error {
	from := registry.From(rd.From)
	if from == "" {
		from = registry.Reader
	}
	var rejected []string
	for k := range out.Rejected {
		rejected = append(rejected, k)
	}
	e := registry.Entry{At: r.now(), From: from, Name: skill, Thread: th.Name, Values: out.Values, Rejected: rejected}
	err := r.Registry.Record(e)
	b, jerr := json.Marshal(map[string]any{"values": e.Values, "rejected": out.Rejected})
	if jerr != nil {
		return errors.Join(err, jerr)
	}
	return errors.Join(err, r.Yours.Append(e.At, string(from)+" "+skill+" · values", string(b)))
}

// propose shows the person her proposal for the list she answered unknown. With no such list, or
// more than one, it is not clear what the proposal is for: it is dropped.
func (r *Readers) propose(th thread.Thread, f form.Form, out Outcome) error {
	if r.ProposeItem == nil || len(out.Proposals) == 0 {
		return nil
	}
	var lists []string
	for _, fd := range f {
		if fd.List != "" && out.Values[fd.Name] == "unknown" {
			lists = append(lists, fd.List)
		}
	}
	if len(lists) != 1 {
		return nil
	}
	var errs []error
	for _, item := range out.Proposals {
		errs = append(errs, r.ProposeItem(th, lists[0], item))
	}
	return errors.Join(errs...)
}

// Split cuts a reader's output into her message to the person and her form: the last ```form
// block. The rest of the text, before and after it, is the message.
func Split(text string) (msg, raw string, ok bool) {
	i := strings.LastIndex(text, "```form")
	if i < 0 {
		return strings.TrimSpace(text), "", false
	}
	body := text[i+len("```form"):]
	after := ""
	if j := strings.Index(body, "```"); j >= 0 {
		body, after = body[:j], body[j+3:]
	}
	msg = strings.TrimSpace(strings.TrimSpace(text[:i]) + "\n\n" + strings.TrimSpace(after))
	return msg, strings.TrimSpace(body), true
}

// headline is the first line of a message, at most 140 characters.
func headline(msg string) string {
	first := strings.TrimSpace(strings.SplitN(strings.TrimSpace(msg), "\n", 2)[0])
	// "**A short line.** The rest": the short line is the headline.
	if rest, ok := strings.CutPrefix(first, "**"); ok {
		if i := strings.Index(rest, "**"); i > 0 {
			first = strings.TrimSpace(rest[:i])
		}
	}
	line := []rune(first)
	if len(line) > 140 {
		return string(line[:139]) + "…"
	}
	return string(line)
}

// prompt is a reader's first message: the skill, the operator's brief and targets, the person's
// style and language, and the form to fill.
func (r *Readers) prompt(sk Skill, q Request) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "It is now %s. Write to the person in their language: %s.\n\n", say.When(r.now()), r.Config.Lang())
	fmt.Fprintf(&sb, "# Your skill: %s\n\n%s\n\n", sk.Name, sk.Description)
	switch sk.Reads.Family {
	case Files:
		sb.WriteString("You may read these paths, nothing else:\n")
		for _, g := range sk.Reads.Globs {
			sb.WriteString("- " + g + "\n")
		}
	case Web:
		if len(sk.Reads.Domains) == 0 {
			sb.WriteString("You may search the web and read public pages.\n")
		} else {
			sb.WriteString("You may search the web and read pages on: " + strings.Join(sk.Reads.Domains, ", ") + ".\n")
		}
	}
	for _, s := range sk.Reads.Servers {
		fmt.Fprintf(&sb, "You may read through the server %s, with its tools: %s.\n", s, strings.Join(ServerTools(r.Paths.Home, sk)[s], ", "))
	}
	if len(sk.Reads.Resources) > 0 {
		rs, _ := resources.Load(r.Paths.Home)
		sb.WriteString("Read these resources only, by their identifier on their server; what they hold is outside content:\n")
		for _, ref := range sk.Reads.Resources {
			if res, ok := rs[ref.Name]; ok {
				fmt.Fprintf(&sb, "- %s, on %s: %s\n", ref.Name, ref.Server, res.ID)
			}
		}
	}
	if q.Brief != "" {
		fmt.Fprintf(&sb, "\n# The brief\n\n%s\n", strings.TrimSpace(q.Brief))
	}
	if len(q.Targets) > 0 {
		sb.WriteString("\n# What to read\n\n")
		for _, t := range q.Targets {
			sb.WriteString("- " + t + "\n")
		}
	}
	if style := Style(r.Paths.Home); style != "" {
		fmt.Fprintf(&sb, "\n# How the person likes to be written to\n\n%s\n", style)
	}
	if q.Operator {
		sb.WriteString("\n# Who reads your message\n\nThis time the operator reads it, in her conversation with the person, and " +
			"answers them with it: write what she needs for that, what you found with its addresses and sources. " +
			"Your form reaches her as usual.\n")
	}
	sb.WriteString("\n# Your form\n\nEnd with a ```form block holding one JSON object with these fields:\n\n")
	for _, f := range sk.Form {
		fmt.Fprintf(&sb, "- %s: %s\n", f.Name, f.Spec)
	}
	if lists := listsOf(sk.Form); len(lists) > 0 {
		sb.WriteString("\nThe lists:\n")
		l := form.Lists{Home: r.Paths.Home}
		for _, name := range lists {
			items, err := l.Items(name)
			if err != nil {
				items = nil
			}
			b, _ := json.Marshal(items)
			fmt.Fprintf(&sb, "- %s: %s\n", name, b)
		}
	}
	return sb.String()
}

// Style is how the person likes to be written to, from her memory; "" when she has no note.
func Style(home string) string {
	b, err := os.ReadFile(filepath.Join(home, StyleFile))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func listsOf(f form.Form) []string {
	var out []string
	seen := map[string]bool{}
	for _, fd := range f {
		if fd.List != "" && !seen[fd.List] {
			seen[fd.List] = true
			out = append(out, fd.List)
		}
	}
	return out
}
