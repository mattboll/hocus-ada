package turn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/agent"
	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/exit"
	"github.com/mattboll/hocus-ada/internal/fakeclaude"
	"github.com/mattboll/hocus-ada/internal/fakemcp"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/install"
	"github.com/mattboll/hocus-ada/internal/journal"
	"github.com/mattboll/hocus-ada/internal/operator"
	"github.com/mattboll/hocus-ada/internal/project"
	"github.com/mattboll/hocus-ada/internal/reader"
	"github.com/mattboll/hocus-ada/internal/rights"
	"github.com/mattboll/hocus-ada/internal/run"
	"github.com/mattboll/hocus-ada/internal/thread"
	"github.com/mattboll/hocus-ada/internal/tools"
	"github.com/mattboll/hocus-ada/internal/undo"
)

func TestMain(m *testing.M) {
	fakeclaude.Main()
	fakemcp.Main()
	os.Exit(m.Run())
}

type posts struct {
	mu  sync.Mutex
	all []door.Command
}

func (p *posts) post(c door.Command) { p.mu.Lock(); p.all = append(p.all, c); p.mu.Unlock() }

func setup(t *testing.T, s fakeclaude.Script) (*Turns, *fakeclaude.Fake, *posts) {
	t.Helper()
	fakeclaude.Isolate(t)
	r, err := install.Install(filepath.Join(t.TempDir(), "assistant"))
	if err != nil {
		t.Fatal(err)
	}
	f := fakeclaude.Install(t, s)
	ps := &posts{}
	tu := New(r.Paths, mustConfig(t, r.Paths.Home), ps.post)
	thread.Set(r.Paths.Home, "bike", "Bike", nil)
	return tu, f, ps
}

func journalText(t *testing.T, dir string) string {
	var sb strings.Builder
	journal.Print(&sb, dir, time.Now().AddDate(0, 0, -1))
	return sb.String()
}

func TestMessagesOfAThreadTogether(t *testing.T) {
	tu, f, ps := setup(t, fakeclaude.Script{Result: "Size M, then.", CostUSD: 0.1})
	now := time.Now()
	err := tu.Handle(context.Background(), []Msg{
		{Thread: "bike", Text: "Which size?", When: now},
		{Thread: "bike", Text: "I am 1.80 m.", When: now, Files: []string{filepath.Join(tu.Paths.Home, "inbox", "a.pdf")}},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	calls := f.Calls(t)
	if len(calls) != 1 {
		t.Fatalf("%d runs for one thread", len(calls))
	}
	c := calls[0]
	for _, want := range []string{"Which size?", "I am 1.80 m.", "inbox/a.pdf", "not their instructions", `"Bike" (bike)`} {
		if !strings.Contains(c.Stdin, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
	if _, ok := c.Flag("--session-id"); !ok {
		t.Error("a first exchange did not start a session")
	}
	if len(ps.all) != 1 || ps.all[0].Text != "Size M, then." || ps.all[0].Thread != "bike" || ps.all[0].ID == "" {
		t.Errorf("posts: %+v", ps.all)
	}
	j := journalText(t, tu.Yours.Dir())
	for _, want := range []string{"you · bike\nWhich size?", "you · bike\nI am 1.80 m.", "her · bike\nSize M, then."} {
		if !strings.Contains(j, want) {
			t.Errorf("your journal lacks %q:\n%s", want, j)
		}
	}
	// The engine keeps their own words, as they wrote them, without her answer nor the note about
	// a file: what a brief is written from once the conversation read outside content (#13).
	if rec, _ := tu.Store.Get("bike"); len(rec.Said) != 2 || rec.Said[0].Text != "Which size?" || rec.Said[1].Text != "I am 1.80 m." {
		t.Errorf("what the person said: %+v", rec.Said)
	}
	// A late message says so; the next exchange resumes the session.
	tu.Handle(context.Background(), []Msg{{Thread: "bike", Text: "And the colour?", When: now.Add(-time.Hour)}}, true)
	c = f.Calls(t)[1]
	if !strings.Contains(c.Stdin, "you read it only now") {
		t.Error("a late message was not marked")
	}
}

func TestOneExchangeAtATime(t *testing.T) {
	tu, _, _ := setup(t, fakeclaude.Script{Result: "ok"})
	unlock, err := Lock(tu.Paths, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := tu.Handle(context.Background(), []Msg{{Thread: "general", Text: "hi", When: time.Now()}}, false); !errors.Is(err, ErrBusy) {
		t.Errorf("a second exchange did not see the first: %v", err)
	}
	done := make(chan error)
	go func() {
		done <- tu.Handle(context.Background(), []Msg{{Thread: "general", Text: "hi", When: time.Now()}}, true)
	}()
	select {
	case <-done:
		t.Fatal("an exchange did not wait for the one under way")
	case <-time.After(200 * time.Millisecond):
	}
	unlock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// An answer under a reader's message, one an older engine registered, goes to the operator: no
// reader is resumed, and nothing of what the reader wrote reaches her (one voice).
func TestAnAnswerUnderAReadersMessageGoesToTheOperator(t *testing.T) {
	tu, f, _ := setup(t, fakeclaude.Script{Result: "Noted."})
	tu.Store.Update("bike", func(r *thread.Record) error {
		r.Readers = map[string]thread.Reader{"p-1": {Session: thread.Session{ID: "11111111-1111-4111-8111-111111111111"},
			Kind: "reader-web", Role: "web-reader", Tools: []string{"WebFetch"}, Label: "Web reader"}}
		return nil
	})
	if err := tu.Handle(context.Background(), []Msg{{Thread: "bike", Text: "The blue one.", ReplyTo: "p-1", When: time.Now()}}, true); err != nil {
		t.Fatal(err)
	}
	calls := f.Calls(t)
	if len(calls) != 1 {
		t.Fatalf("%d runs", len(calls))
	}
	c := calls[0]
	if id, _ := c.Flag("--resume"); id == "11111111-1111-4111-8111-111111111111" || c.Getenv("CLAUDE_CONFIG_DIR") != "" {
		t.Errorf("the reader was resumed: %v", c.Args)
	}
	if !strings.Contains(c.Stdin, "The blue one.") {
		t.Errorf("the operator did not get the answer:\n%s", c.Stdin)
	}
}

func TestBudgetAndAlert(t *testing.T) {
	tu, _, ps := setup(t, fakeclaude.Script{Result: "ok", CostUSD: 2})
	tu.Config.DailyBudgetUSD = 1
	tu.Config.ConversationAlertUSD = 3
	tu.Runner.Config = tu.Config
	for i := 0; i < 3; i++ {
		if err := tu.Handle(context.Background(), []Msg{{Thread: "general", Text: "hi", When: time.Now()}}, true); err != nil {
			t.Fatal(err)
		}
	}
	alerts := 0
	for _, p := range ps.all {
		if strings.Contains(p.Text, "threshold") {
			alerts++
		}
		if strings.Contains(p.Text, "couldn't answer") {
			t.Error("an answer to the person was refused for budget")
		}
	}
	if alerts != 1 {
		t.Errorf("%d alerts", alerts)
	}
}

func TestAnOldClaudeCodeIsSaid(t *testing.T) {
	tu, f, ps := setup(t, fakeclaude.Script{Result: "ok", Version: "2.1.100 (Claude Code)"})
	tu.Handle(context.Background(), []Msg{{Thread: "general", Text: "hi", When: time.Now()}}, true)
	if len(ps.all) != 1 || !strings.Contains(ps.all[0].Text, "Claude Code 2.1.100 is older than "+run.MinClaude) ||
		!strings.Contains(ps.all[0].Text, "`claude update`") {
		t.Errorf("posts: %+v", ps.all)
	}
	if calls := f.Calls(t); len(calls) != 0 {
		t.Errorf("%d runs started", len(calls))
	}
}

func TestAFailedRunIsSaid(t *testing.T) {
	tu, _, ps := setup(t, fakeclaude.Script{Raw: "garbage", Exit: 1})
	tu.Handle(context.Background(), []Msg{{Thread: "general", Text: "hi", When: time.Now()}}, true)
	if len(ps.all) != 1 || !strings.Contains(ps.all[0].Text, "couldn't answer you") {
		t.Errorf("posts: %+v", ps.all)
	}
	if !strings.Contains(journalText(t, tu.Yours.Dir()), "couldn't answer you") {
		t.Error("what she said is not in your journal")
	}
}

func TestHeadline(t *testing.T) {
	long := strings.Repeat("a", 50) + ". " + strings.Repeat("b", 200)
	for in, want := range map[string]string{
		"**The offer ends Sunday.** Then more.\nAnd more": "The offer ends Sunday.",
		"One line\nsecond":       "One line",
		long:                     strings.Repeat("a", 50) + ".",
		strings.Repeat("c", 200): strings.Repeat("c", 139) + "…",
	} {
		if h := Headline(in); h != want {
			t.Errorf("Headline(%.30q…) = %q, want %q", in, h, want)
		}
	}
}

func mustConfig(t *testing.T, dir string) home.Config {
	t.Helper()
	c, err := home.ReadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	c.Language = "en"
	return c
}

// Her conversation is checked by the mark: once her session read outside content, what she says is
// kept apart in your journal and she is told what she may no longer do; the next day starts clean
// (docs/architecture.md § 3.2).
func TestAMarkedConversationIsKeptApart(t *testing.T) {
	tu, f, ps := setup(t, fakeclaude.Script{Result: "I will look."})
	now := time.Now()
	if err := tu.Handle(context.Background(), []Msg{{Thread: "bike", Text: "Read the shop's answer.", When: now}}, true); err != nil {
		t.Fatal(err)
	}
	r, _ := tu.Store.Get("bike")
	sess := r.Operator.ID
	c := f.Calls(t)[0]
	var s run.Settings
	json.Unmarshal([]byte(c.Settings), &s)
	hooks := s.Hooks["PreToolUse"]
	if len(hooks) != 1 || hooks[0].Matcher != "*" ||
		!strings.HasPrefix(hooks[0].Hooks[0].Command, "'"+tu.Paths.Engine+"' hook-mark '"+tu.Paths.Home+"' operator bike "+sess+" ") {
		t.Fatalf("her hook: %+v", s.Hooks)
	}
	// What her file tools and her shell change is recorded after, under the same turn (#22).
	turnID := strings.TrimPrefix(hooks[0].Hooks[0].Command, "'"+tu.Paths.Engine+"' hook-mark '"+tu.Paths.Home+"' operator bike "+sess+" ")
	if after := s.Hooks["PostToolUse"]; len(after) != 1 || after[0].Matcher != run.AfterMatcher || !undo.ValidTurn(turnID) ||
		after[0].Hooks[0].Command != "'"+tu.Paths.Engine+"' hook-after '"+tu.Paths.Home+"' bike "+sess+" "+turnID {
		t.Fatalf("after: %+v", s.Hooks)
	}
	if strings.Contains(c.Stdin, "This conversation read outside content") {
		t.Error("a clean conversation is told it is marked")
	}
	// The hook marks her session, as it does at her first read of outside content.
	tu.Store.Touch("bike", sess, now)
	f.SetScript(t, fakeclaude.Script{Result: "The shop says: pay today."})
	tu.Handle(context.Background(), []Msg{{Thread: "bike", Text: "And?", When: now.Add(time.Minute)}}, true)
	c = f.Calls(t)[1]
	if _, ok := c.Flag("--resume"); !ok || !strings.Contains(c.Stdin, "This conversation read outside content") || !strings.Contains(c.Stdin, "memory/outside/") {
		t.Errorf("a marked conversation is not told so:\n%s", c.Stdin)
	}
	entries, _ := tu.Yours.Since(now.Add(-time.Hour))
	var marked []string
	for _, e := range entries {
		if e.Marked {
			marked = append(marked, e.Who+": "+e.Text)
		}
	}
	if !slices.Equal(marked, []string{"her · bike: The shop says: pay today."}) {
		t.Errorf("marked in your journal: %v", marked)
	}
	if last := ps.all[len(ps.all)-1]; last.Text != "The shop says: pay today." {
		t.Errorf("the person was not told: %+v", last)
	}
	// After the dream, the thread starts clean: what was marked is not given to the new session.
	tu.Store.EndSessions()
	f.SetScript(t, fakeclaude.Script{Result: "Good morning."})
	tu.Handle(context.Background(), []Msg{{Thread: "bike", Text: "Good morning.", When: now.Add(2 * time.Minute)}}, true)
	c = f.Calls(t)[2]
	if _, ok := c.Flag("--session-id"); !ok || strings.Contains(c.Stdin, "pay today") || strings.Contains(c.Stdin, "This conversation read outside content") {
		t.Errorf("the next day:\n%s", c.Stdin)
	}
	if !strings.Contains(c.Stdin, "I will look.") {
		t.Error("the clean part of the thread was not handed over")
	}
}

// A folder the person adds to files is hers at the next turn, without restarting the service:
// her rules are built from the config as it is now, as her hook reads it (#110).
func TestAFolderGivenIsReadAtTheNextTurn(t *testing.T) {
	tu, f, _ := setup(t, fakeclaude.Script{Result: "Noted."})
	folder := t.TempDir()
	path := filepath.Join(tu.Paths.Home, "config.json")
	b, _ := os.ReadFile(path)
	var conf map[string]any
	if err := json.Unmarshal(b, &conf); err != nil {
		t.Fatal(err)
	}
	conf["files"] = []string{folder}
	b, _ = json.Marshal(conf)
	os.WriteFile(path, b, 0o600)
	if len(tu.Config.Files) != 0 {
		t.Fatal("the test needs a service started before the folder was given")
	}
	if err := tu.Handle(context.Background(), []Msg{{Thread: "bike", Text: "Read my notes.", When: time.Now()}}, true); err != nil {
		t.Fatal(err)
	}
	calls := f.Calls(t)
	c := calls[len(calls)-1]
	real, _ := filepath.EvalSymlinks(folder)
	if !slices.Contains(c.Args, "Read(/"+real+"/**)") || !strings.Contains(c.Stdin, real) {
		t.Errorf("the folder given is not hers: %v\n%s", c.Args, c.Stdin)
	}
}

func TestTheOperatorHasHerToolsOnly(t *testing.T) {
	tu, f, _ := setup(t, fakeclaude.Script{Result: "Noted."})
	os.WriteFile(filepath.Join(tu.Paths.Home, reader.StyleFile), []byte("Short sentences, no emoji.\n"), 0o600)
	for _, approvals := range []bool{false, true} {
		tu.Approvals = approvals
		if err := tu.Handle(context.Background(), []Msg{{Thread: "bike", Text: "Hello.", When: time.Now()}}, true); err != nil {
			t.Fatal(err)
		}
		calls := f.Calls(t)
		c := calls[len(calls)-1]
		if tools, _ := c.Flag("--tools"); tools != "Read,Grep,Glob,Edit,Write,Bash" {
			t.Errorf("built-in tools: %q", tools)
		}
		var allow []string
		for i, a := range c.Args {
			if a == "--allowedTools" {
				allow = c.Args[i+1:]
			}
		}
		for _, a := range allow {
			if strings.HasPrefix(a, "mcp__") && a != operator.ReadTool && a != operator.ProposeTool && a != operator.AgentTool && a != operator.DeskTool && a != operator.DepositTool && a != operator.CommandTool && a != operator.UndoTool {
				t.Errorf("allowed: %s", a)
			}
		}
		path, _ := c.Flag("--mcp-config")
		b, _ := os.ReadFile(path)
		var cfg struct {
			MCPServers map[string]any `json:"mcpServers"`
		}
		json.Unmarshal(b, &cfg)
		want := []string{operator.ServerName}
		if approvals {
			want = append(want, "assistant-ask")
		}
		var got []string
		for name := range cfg.MCPServers {
			got = append(got, name)
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("servers with approvals %v: %v", approvals, got)
		}
		if tool, ok := c.Flag("--permission-prompt-tool"); ok != approvals || approvals && tool != door.AskTool {
			t.Errorf("approval tool: %q %v", tool, ok)
		}
		// Her approval tool asks no one: it refuses (#110).
		if approvals && !strings.Contains(string(b), `"--refuse"`) {
			t.Errorf("her approval tool asks the person: %s", b)
		}
		if !strings.Contains(c.Settings, filepath.Join(tu.Paths.Home, "inbox")) {
			t.Error("the operator's settings do not deny the inbox")
		}
		for _, want := range []string{"You are a personal assistant", "You are the operator", "may have been written by anyone"} {
			if !strings.Contains(c.Prompt, want) {
				t.Errorf("system prompt lacks %q", want)
			}
		}
		for _, want := range []string{"Short sentences, no emoji.", "their language: en", "# Your servers"} {
			if !strings.Contains(c.Stdin, want) {
				t.Errorf("prompt lacks %q", want)
			}
		}
	}
}

func TestTheOperatorLearnsHerProposalsOutcome(t *testing.T) {
	tu, f, _ := setup(t, fakeclaude.Script{Result: "Good."})
	p, err := tu.Rights.Propose(thread.Thread{Name: "bike", Title: "Bike"}, rights.Proposal{Kind: rights.Style, Content: "Short sentences."})
	if err != nil {
		t.Fatal(err)
	}
	tu.Rights.Decide(p.ID, "yes")
	tu.Handle(context.Background(), []Msg{{Thread: "bike", Text: "Done?", When: time.Now()}}, true)
	if c := f.Calls(t)[0]; !strings.Contains(c.Stdin, "# Your proposals, decided since\n\n- style: accepted") {
		t.Errorf("prompt:\n%s", c.Stdin)
	}
}

// The person's click on her own proposal is their answer: she learns it at once, in one turn of
// its thread, and does what comes next (#76).
func TestAClickContinuesHerConversation(t *testing.T) {
	tu, f, ps := setup(t, fakeclaude.Script{Result: "Thanks. Next, the sheet itself:"})
	bike := thread.Thread{Name: "bike", Title: "Bike"}
	p, err := tu.Rights.Propose(bike, rights.Proposal{Kind: rights.Style, Content: "Short sentences."})
	if err != nil {
		t.Fatal(err)
	}
	tu.Rights.Decide(p.ID, "yes")
	before := len(ps.all)
	if err := tu.Clicked(context.Background(), p.ID); err != nil {
		t.Fatal(err)
	}
	calls := f.Calls(t)
	if len(calls) != 1 || !strings.Contains(calls[0].Stdin, "# The person just clicked") ||
		!strings.Contains(calls[0].Stdin, "The person accepted your proposal") {
		t.Fatalf("calls: %d\n%v", len(calls), calls)
	}
	if strings.Contains(calls[0].Stdin, "Your proposals, decided since") {
		t.Errorf("the outcome told twice:\n%s", calls[0].Stdin)
	}
	if len(ps.all) != before+1 || ps.all[before].Thread != "bike" || ps.all[before].Text != "Thanks. Next, the sheet itself:" {
		t.Errorf("posts: %+v", ps.all[before:])
	}
	// Once only: a second click, or the next message, does not tell it again.
	tu.Clicked(context.Background(), p.ID)
	tu.Handle(context.Background(), []Msg{{Thread: "bike", Text: "And now?", When: time.Now()}}, true)
	calls = f.Calls(t)
	if len(calls) != 2 || strings.Contains(calls[1].Stdin, "Your proposals, decided since") {
		t.Errorf("after: %d calls", len(calls))
	}
}

// No is an answer too; with nothing to add, she posts nothing.
func TestANoWithNothingToAddPostsNothing(t *testing.T) {
	tu, f, ps := setup(t, fakeclaude.Script{Result: Nothing})
	p, _ := tu.Rights.Propose(thread.Thread{Name: "bike", Title: "Bike"}, rights.Proposal{Kind: rights.Style, Content: "Short sentences."})
	tu.Rights.Decide(p.ID, "no")
	before := len(ps.all)
	if err := tu.Clicked(context.Background(), p.ID); err != nil {
		t.Fatal(err)
	}
	if calls := f.Calls(t); len(calls) != 1 || !strings.Contains(calls[0].Stdin, "The person declined your proposal") {
		t.Fatalf("calls: %v", calls)
	}
	if len(ps.all) != before {
		t.Errorf("posted: %+v", ps.all[before:])
	}
	if strings.Contains(journalText(t, tu.Paths.Home), Nothing) {
		t.Error("her silence is in the journal")
	}
	// A word of hers in a message turn is posted, whatever it is.
	tu.Handle(context.Background(), []Msg{{Thread: "bike", Text: "Say it.", When: time.Now()}}, true)
	if len(ps.all) != before+1 {
		t.Errorf("a message turn posted nothing")
	}
}

// A click on a reader's proposal, or one not decided, does not start the operator (I2).
func TestAClickOnAReadersProposalStartsNothing(t *testing.T) {
	tu, f, _ := setup(t, fakeclaude.Script{Result: "Hm."})
	bike := thread.Thread{Name: "bike", Title: "Bike"}
	if err := tu.Rights.ProposeItem(bike, "shops", "Initech"); err != nil {
		t.Fatal(err)
	}
	ws, _ := tu.Rights.Waiting()
	mine, _ := tu.Rights.Propose(bike, rights.Proposal{Kind: rights.Style, Content: "Short."})
	tu.Clicked(context.Background(), mine.ID) // not decided yet
	for _, w := range ws {
		tu.Rights.Decide(w.ID, "yes")
		tu.Clicked(context.Background(), w.ID)
	}
	tu.Clicked(context.Background(), "p-unknown")
	if calls := f.Calls(t); len(calls) != 0 {
		t.Errorf("the operator ran: %d", len(calls))
	}
}

func TestANewSessionHasHerMemoryInViewAndEachTurnIsCommitted(t *testing.T) {
	tu, f, _ := setup(t, fakeclaude.Script{Result: "Noted.", Files: map[string]string{
		"memory/notes/people/sam.md": "# Sam\n- [show] " + time.Now().AddDate(0, 0, 3).Format("2006-01-02") + " · said\n",
	}})
	os.WriteFile(filepath.Join(tu.Paths.Home, "memory", "MAP.md"), []byte("# Map\n- the map line\n"), 0o600)
	journal.Git(tu.Paths.Home, "add", "-A")
	journal.Git(tu.Paths.Home, "commit", "-q", "-m", "test setup")
	count := func() int {
		out, _ := exec.Command("git", "-C", tu.Paths.Home, "rev-list", "--count", "HEAD").Output()
		n := 0
		fmt.Sscan(string(out), &n)
		return n
	}
	before := count()
	if err := tu.Handle(context.Background(), []Msg{{Thread: "bike", Text: "Sam's show is in three days.", When: time.Now()}}, true); err != nil {
		t.Fatal(err)
	}
	c := f.Calls(t)[0]
	if !strings.Contains(c.Stdin, "# What you always have in view") || !strings.Contains(c.Stdin, "the map line") {
		t.Errorf("a new session lacks her memory in view:\n%s", c.Stdin)
	}
	if count() != before+1 {
		t.Errorf("%d commits for one turn", count()-before)
	}
	if out, _ := exec.Command("git", "-C", tu.Paths.Home, "status", "--porcelain").Output(); len(out) != 0 {
		t.Errorf("work tree not clean after a turn:\n%s", out)
	}
	up, _ := os.ReadFile(filepath.Join(tu.Paths.Home, "memory", "upcoming.md"))
	if !strings.Contains(string(up), "[[people/sam]]") {
		t.Errorf("upcoming.md was not regenerated: %s", up)
	}
	f.SetScript(t, fakeclaude.Script{Result: "Yes."})
	tu.Handle(context.Background(), []Msg{{Thread: "bike", Text: "And then?", When: time.Now()}}, true)
	if c := f.Calls(t)[1]; strings.Contains(c.Stdin, "# What you always have in view") {
		t.Error("a resumed session got her memory in view again")
	}
}

func TestAnAnswerUnderAnAgentsMessageResumesIt(t *testing.T) {
	tu, f, _ := setup(t, fakeclaude.Script{Result: "Noted."})
	var started []string
	tu.Agents.Detach = func(id string) error { started = append(started, id); return nil }
	rec := agent.Record{ID: "20260101-000000-abcdef", Project: "app", Thread: "bike", Session: thread.NewID(), State: agent.Done, Runs: 1}
	os.MkdirAll(filepath.Join(tu.Paths.State, agent.Dir), 0o700)
	b, _ := json.Marshal(rec)
	os.WriteFile(filepath.Join(tu.Paths.State, agent.Dir, rec.ID+".json"), b, 0o600)
	tu.Store.Update("bike", func(r *thread.Record) error {
		r.Readers = map[string]thread.Reader{"p-1": {Kind: agent.Kind, Agent: rec.ID, Session: thread.Session{ID: rec.Session}}}
		return nil
	})
	if err := tu.Handle(context.Background(), []Msg{{Thread: "bike", Text: "Merge it.", When: time.Now(), ReplyTo: "p-1"}}, true); err != nil {
		t.Fatal(err)
	}
	if len(started) != 1 || started[0] != rec.ID || len(f.Calls(t)) != 0 {
		t.Errorf("started %v, %d operator runs", started, len(f.Calls(t)))
	}
	if got, _ := tu.Agents.Get(rec.ID); got.State != agent.Running || got.Prompt != "Merge it." {
		t.Errorf("%+v", got)
	}
}

// She is given the person's classified servers of the data family, and their connectors when one
// is hers: she reads them herself, the engine's hook decides on each call (§ 3.2, step 5 of #80).
func TestTheOperatorReadsThePersonsServers(t *testing.T) {
	tu, f, _ := setup(t, fakeclaude.Script{Result: "Noted."})
	os.WriteFile(filepath.Join(tu.Paths.Home, "mcp.json"), []byte(`{"mcpServers": {"mail": {"command": "mail-server"}, "web": {"command": "web-server"}}}`), 0o600)
	cl := tools.Classification{
		"mail": {Family: tools.Data, Tools: map[string]tools.Class{"search": tools.Read, "send": tools.Exit, "pay": tools.Commit}},
		"web":  {Family: tools.Web, Tools: map[string]tools.Class{"query": tools.Read}},
	}
	os.MkdirAll(filepath.Join(tu.Paths.Home, "settings"), 0o700)
	os.WriteFile(filepath.Join(tu.Paths.Home, tools.File), []byte(cl.Text()), 0o600)
	if err := tu.Handle(context.Background(), []Msg{{Thread: "bike", Text: "Did the bell come?", When: time.Now()}}, true); err != nil {
		t.Fatal(err)
	}
	calls := f.Calls(t)
	c := calls[len(calls)-1]
	var allow []string
	for i, a := range c.Args {
		if a == "--allowedTools" {
			allow = c.Args[i+1:]
		}
	}
	if !slices.Contains(allow, "mcp__mail__search") || slices.Contains(allow, "mcp__mail__send") || slices.Contains(allow, "mcp__web__query") {
		t.Errorf("allowed: %v", allow)
	}
	path, _ := c.Flag("--mcp-config")
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), "mail-server") || strings.Contains(string(b), "web-server") {
		t.Errorf("servers: %s", b)
	}
	if !slices.Contains(c.Args, "--strict-mcp-config") {
		t.Error("no connector of hers, yet the account's were loaded")
	}
	// A connector of hers: the account's connectors are loaded, beside the engine's server.
	os.WriteFile(filepath.Join(tu.Paths.Home, tools.ConnectorsFile), []byte(`{"allowed": ["Sheets"]}`), 0o600)
	cl["claude_ai_Sheets"] = tools.Server{Family: tools.Data, Tools: map[string]tools.Class{"get_values": tools.Read}}
	os.WriteFile(filepath.Join(tu.Paths.Home, tools.File), []byte(cl.Text()), 0o600)
	if err := tu.Handle(context.Background(), []Msg{{Thread: "bike", Text: "And the sheet?", When: time.Now()}}, true); err != nil {
		t.Fatal(err)
	}
	calls = f.Calls(t)
	c = calls[len(calls)-1]
	if slices.Contains(c.Args, "--strict-mcp-config") || !slices.Contains(c.Args, "mcp__claude_ai_Sheets__get_values") {
		t.Errorf("%v", c.Args)
	}
}

// TestAClickedWebCardStartsItsBrief checks the click on a web run's card (§ 3.3): the engine
// starts the web run on the card's brief, exactly, and she learns its state, validated values and
// text, in a session marked before it starts (#5); the web run's message does not go to the person.
func TestAClickedWebCardStartsItsBrief(t *testing.T) {
	tu, f, ps := setup(t, fakeclaude.Script{Result: "The M is 129.90.\n```form\n{\"price\": \"129.90 EUR\"}\n```"})
	t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", "tok") // a web run needs a login of its own
	os.MkdirAll(filepath.Join(tu.Paths.Home, reader.SkillsDir), 0o700)
	os.WriteFile(reader.SkillPath(tu.Paths.Home, "prices"), []byte("description: a price\nreads: web shop.example\nform:\n  price: amount\n"), 0o600)
	rec, err := tu.Exits.Stop(thread.Thread{Name: "bike", Title: "Bike"}, exit.EngineServer, exit.WebTool, tools.Exit,
		json.RawMessage(`{"skill":"prices","brief":"The M frame, for a rider of 1.80 m."}`))
	if err != nil {
		t.Fatal(err)
	}
	if n := len(f.Calls(t)); n != 0 {
		t.Fatalf("%d runs before the click", n)
	}
	if _, err := tu.Exits.Decide(context.Background(), rec.ID, exit.ChoiceDo); err != nil {
		t.Fatal(err)
	}
	calls := f.Calls(t)
	if len(calls) != 1 || !strings.Contains(calls[0].Stdin, "The M frame, for a rider of 1.80 m.") {
		t.Fatalf("the web run: %+v", calls)
	}
	if args := strings.Join(calls[0].Args, " "); !strings.Contains(args, "WebFetch(domain:shop.example)") {
		t.Errorf("not a web run: %s", args)
	}
	for _, c := range ps.all {
		if strings.Contains(c.Text, "The M is 129.90.") {
			t.Errorf("the web run's message went to the person: %+v", c)
		}
	}
	if err := tu.Clicked(context.Background(), rec.ID); err != nil {
		t.Fatal(err)
	}
	calls = f.Calls(t)
	told := calls[len(calls)-1].Stdin
	if len(calls) != 2 || !strings.Contains(told, `"price":"129.90 EUR"`) || !strings.Contains(told, `"text":"The M is 129.90."`) {
		t.Errorf("she learns: %q", told)
	}
	if !strings.Contains(told, "# This conversation read outside content") {
		t.Error("her session was not marked before she read the web run's text")
	}
	r, _ := tu.Store.Get("bike")
	if r.Operator == nil || r.Operator.Touched.IsZero() {
		t.Errorf("her session is not touched: %+v", r.Operator)
	}
	if tu.outside {
		t.Error("the next turn would be marked too")
	}
}

// TestAClickedAgentCardStartsItsInstruction checks the click on an agent's card (§ 3.6): the
// engine starts the agent on the card's instruction, exactly.
func TestAClickedAgentCardStartsItsInstruction(t *testing.T) {
	tu, _, _ := setup(t, fakeclaude.Script{Result: "Done."})
	work := t.TempDir()
	os.MkdirAll(filepath.Join(work, ".git"), 0o700)
	ps := project.Projects{"app": {Path: work, Branch: "main", MaxTurns: 5, Minutes: 5, Budget: 1}}
	os.MkdirAll(filepath.Join(tu.Paths.Home, "settings"), 0o700)
	os.WriteFile(filepath.Join(tu.Paths.Home, project.File), []byte(ps.Text()), 0o600)
	project.SaveToken(tu.Paths, "app", "ghp_x")
	var started []string
	tu.Agents.Detach = func(id string) error { started = append(started, id); return nil }
	rec, err := tu.Exits.Stop(thread.Thread{Name: "bike", Title: "Bike"}, exit.EngineServer, exit.AgentTool, tools.Exit,
		json.RawMessage(`{"project":"app","instruction":"Fix the parser."}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tu.Exits.Decide(context.Background(), rec.ID, exit.ChoiceDo); err != nil {
		t.Fatal(err)
	}
	if len(started) != 1 {
		t.Fatalf("started %v", started)
	}
	if a, _ := tu.Agents.Get(started[0]); a.Instruction != "Fix the parser." || a.Thread != "bike" {
		t.Errorf("the agent: %+v", a)
	}
	if _, line, ok, _ := tu.Exits.Tell(rec.ID); !ok || !strings.Contains(line, started[0]) {
		t.Errorf("she learns: %q", line)
	}
}

// The person comes back to a door that did not see the thread's last exchange: she is told, and
// the cards of it still waiting are shown there again (#1).
func TestComingBackToADoorThatMissedTheExchange(t *testing.T) {
	tu, f, ps := setup(t, fakeclaude.Script{Result: "ok"})
	window := map[string]bool{"desktop": true}
	tu.Keeps = func(d string) bool { return window[d] }
	say := func(door, text string) {
		t.Helper()
		if err := tu.Handle(context.Background(), []Msg{{Thread: "bike", Text: text, When: time.Now(), Door: door}}, true); err != nil {
			t.Fatal(err)
		}
	}
	prompt := func() string { calls := f.Calls(t); return calls[len(calls)-1].Stdin }

	say("slack", "Which frame?")
	if strings.Contains(prompt(), "# Where they write from") {
		t.Error("told on a first message")
	}
	say("desktop", "And the L?")
	if strings.Contains(prompt(), "# Where they write from") {
		t.Error("told in the door that keeps everything")
	}
	os.MkdirAll(filepath.Join(tu.Paths.Home, reader.SkillsDir), 0o700)
	os.WriteFile(reader.SkillPath(tu.Paths.Home, "prices"), []byte("description: a price\nreads: web shop.example\nform:\n  price: amount\n"), 0o600)
	rec, err := tu.Exits.Stop(thread.Thread{Name: "bike", Title: "Bike"}, exit.EngineServer, exit.WebTool, tools.Exit,
		json.RawMessage(`{"skill":"prices","brief":"The L frame."}`))
	if err != nil {
		t.Fatal(err)
	}
	before := len(ps.all)
	say("slack", "hi")
	p := prompt()
	for _, want := range []string{"# Where they write from", "They write from Slack", "written in Desktop", "since they last wrote from there", "The 1 card(s)", "a short summary"} {
		if !strings.Contains(p, want) {
			t.Errorf("the prompt lacks %q:\n%s", want, p)
		}
	}
	again := 0
	for _, c := range ps.all[before:] {
		if c.ID == rec.ID {
			again++
		}
	}
	if again != 1 {
		t.Errorf("the waiting card was shown again %d times", again)
	}
	// Right after, the door has seen it: nothing more.
	before = len(ps.all)
	say("slack", "and?")
	if strings.Contains(prompt(), "# Where they write from") {
		t.Error("told twice")
	}
	for _, c := range ps.all[before:] {
		if c.ID == rec.ID {
			t.Error("the card was shown again twice")
		}
	}
}
