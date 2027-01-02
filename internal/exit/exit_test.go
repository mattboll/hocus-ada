package exit

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/destination"
	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/fakeclaude"
	"github.com/mattboll/hocus-ada/internal/fakemcp"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/install"
	"github.com/mattboll/hocus-ada/internal/mcp"
	"github.com/mattboll/hocus-ada/internal/resources"
	"github.com/mattboll/hocus-ada/internal/run"
	"github.com/mattboll/hocus-ada/internal/send"
	"github.com/mattboll/hocus-ada/internal/thread"
	"github.com/mattboll/hocus-ada/internal/tools"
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

func (p *posts) last() door.Command {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.all) == 0 {
		return door.Command{}
	}
	return p.all[len(p.all)-1]
}

func (p *posts) count() int { p.mu.Lock(); defer p.mu.Unlock(); return len(p.all) }

var bike = thread.Thread{Name: "bike", Title: "Bike"}

const mail = `{"to": "anna@example.com", "subject": "The bell", "body": "Hello Anna,\nthe bell came today.\n"}`

// folder is her folder with a server of mcp.json and a connector, their tools classified.
func folder(t *testing.T, s fakeclaude.Script) (*Exits, *fakeclaude.Fake, *posts) {
	t.Helper()
	fakeclaude.Isolate(t)
	r, err := install.Install(filepath.Join(t.TempDir(), "assistant"))
	if err != nil {
		t.Fatal(err)
	}
	f := fakemcp.New(t, "mail", fakemcp.Spec{Tools: []mcp.Tool{fakemcp.ReadOnly("search"), fakemcp.Plain("send"),
		fakemcp.Plain("label"), fakemcp.Destructive("delete"), fakemcp.Plain("pay")}})
	fakemcp.WriteConfig(t, r.Paths.Home, f)
	c := tools.Classification{
		"mail": {Family: tools.Data, Tools: map[string]tools.Class{"search": tools.Read, "send": tools.Exit,
			"label": tools.Keep, "delete": tools.Destroy, "pay": tools.Commit}},
		"claude_ai_Drive": {Family: tools.Data, Tools: map[string]tools.Class{"share_file": tools.Exit}},
	}
	if err := os.WriteFile(filepath.Join(r.Paths.Home, tools.File), []byte(c.Text()), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := home.ReadConfig(r.Paths.Home)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Language = "en"
	ps := &posts{}
	fc := fakeclaude.Install(t, s)
	return New(r.Paths, cfg, ps.post), fc, ps
}

// decide clicks on the exit id while its run goes, the hook letting through the call with args.
func decide(t *testing.T, x *Exits, id, choice, tool string, args json.RawMessage) (bool, error, string) {
	t.Helper()
	type result struct {
		ok  bool
		err error
	}
	done := make(chan result, 1)
	go func() {
		ok, err := x.Decide(context.Background(), id, choice)
		done <- result{ok, err}
	}()
	why := "not called"
	if tool != "" {
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			if r, _ := x.Get(id); r.State == Running {
				why = x.Allow(id, tool, args)
				break
			}
		}
	}
	r := <-done
	return r.ok, r.err, why
}

func journalText(t *testing.T, dir string) string {
	t.Helper()
	var all []string
	filepath.WalkDir(dir, func(p string, e os.DirEntry, err error) error {
		if err == nil && !e.IsDir() && strings.HasSuffix(p, ".md") {
			b, _ := os.ReadFile(p)
			all = append(all, string(b))
		}
		return nil
	})
	return strings.Join(all, "\n")
}

func TestAStoppedCallIsShownWhole(t *testing.T) {
	x, fc, ps := folder(t, fakeclaude.Script{})
	rec, err := x.Stop(bike, "mail", "send", tools.Exit, json.RawMessage(mail))
	if err != nil || rec.State != Waiting || !thread.ValidPostID(rec.ID) {
		t.Fatalf("%+v %v", rec, err)
	}
	card := ps.last()
	if card.ID != rec.ID || card.Ask != rec.ID || card.Thread != "bike" || card.Title != "Bike" || len(card.Buttons) != 2 {
		t.Fatalf("card: %+v", card)
	}
	// One block, shown as it is by every door: each argument labelled at its line's start, a text of
	// several lines indented under its label (#72).
	if want := "Send this out through mail · send?\n\n```\nbody:\n  Hello Anna,\n  the bell came today.\n\nsubject: The bell\nto:      anna@example.com\n```"; card.Text != want {
		t.Errorf("the card:\n%s\nwant:\n%s", card.Text, want)
	}
	// How to answer without buttons is apart, for a door that shows none (#110).
	if !strings.Contains(card.Answer, "assistant exits do "+rec.ID) || strings.Contains(card.Text, "assistant exits") {
		t.Errorf("the card's answer: %q, its text: %q", card.Answer, card.Text)
	}
	if card.Buttons[0].Choice != ChoiceDo || card.Buttons[0].Style != "primary" || card.Buttons[1].Choice != ChoiceDrop {
		t.Errorf("buttons: %+v", card.Buttons)
	}
	if len(fc.Calls(t)) != 0 {
		t.Error("a run started before the click")
	}
	// The same call again, its spacing aside, is the same card.
	again, err := x.Stop(bike, "mail", "send", tools.Exit, json.RawMessage(`{"body":"Hello Anna,\nthe bell came today.\n","subject":"The bell","to":"anna@example.com"}`))
	if err != nil || again.ID != rec.ID || ps.count() != 1 {
		t.Errorf("again: %+v %v, %d posts", again, err, ps.count())
	}
	if w, _ := x.Waiting(); len(w) != 1 || !x.Pending(rec.ID) {
		t.Errorf("waiting: %+v", w)
	}
	// A deletion is red; a keep is stopped too, until its arguments are checked (step 4).
	if _, err := x.Stop(bike, "mail", "delete", tools.Destroy, json.RawMessage(`{"id": "m1"}`)); err != nil || ps.last().Buttons[0].Style != "danger" {
		t.Errorf("destroy: %v %+v", err, ps.last().Buttons)
	}
	if _, err := x.Stop(bike, "mail", "label", tools.Keep, json.RawMessage(`{"id": "m1", "label": "bills"}`)); err != nil {
		t.Errorf("keep: %v", err)
	}
	// What is not stopped, or too long to be shown whole.
	for _, cl := range []tools.Class{tools.Read, tools.Commit, ""} {
		if _, err := x.Stop(bike, "mail", "x", cl, nil); err == nil {
			t.Errorf("%q stopped", cl)
		}
	}
	for _, n := range []int{MaxArgs, MaxCard} {
		long, _ := json.Marshal(map[string]string{"body": strings.Repeat("a", n)})
		if _, err := x.Stop(bike, "mail", "send", tools.Exit, long); err == nil {
			t.Errorf("a call too long to show on a card (%d)", n)
		}
	}
	if _, err := x.Stop(bike, "mail", "send", tools.Exit, json.RawMessage(`[1, 2]`)); err == nil {
		t.Error("arguments that are not an object")
	}
}

// A card is what the person reads (#72): a message's parts first, in their order and by their
// names, what cannot be seen shown as ⟨U+…⟩ and said, a resource of theirs named, a connector by
// the name they gave it, nothing escaped for HTML.
func TestACardIsReadable(t *testing.T) {
	x, _, ps := folder(t, fakeclaude.Script{})
	ss := send.Senders{"mail": {Server: "mail", Tool: "send", Fields: map[string]string{send.To: "to", send.Subject: "subject", send.Body: "body", send.Cc: "cc"}}}
	os.WriteFile(filepath.Join(x.Paths.Home, send.File), []byte(ss.Text()), 0o600)
	rs := resources.Resources{"accounts": {Server: "claude_ai_Drive", ID: "f-123", Read: resources.ReadYou, Write: resources.WriteClick}}
	os.WriteFile(filepath.Join(x.Paths.Home, resources.File), []byte(rs.Text()), 0o600)
	os.WriteFile(filepath.Join(x.Paths.Home, tools.ConnectorsFile), []byte(`{"allowed": ["Drive"]}`), 0o600)

	call := `{"body": "See <a href=\"x\">this</a> & that.", "subject": "pay\u202egnp.exe", "to": "anna@example.com", "cc": ["b@x.org", "c@x.org"], "z": 1}`
	if _, err := x.Stop(bike, "mail", "send", tools.Exit, json.RawMessage(call)); err != nil {
		t.Fatal(err)
	}
	card := ps.last().Text
	want := "```\nTo:      anna@example.com\nCc:      b@x.org, c@x.org\nSubject: pay⟨U+202E⟩gnp.exe\n" +
		"Text:    See <a href=\"x\">this</a> & that.\nz:       1\n```"
	if !strings.Contains(card, want) || !strings.Contains(card, "⟨U+…⟩") || strings.Contains(card, "\\u003c") {
		t.Errorf("the card:\n%s\nwant:\n%s", card, want)
	}
	if _, err := x.Stop(bike, "claude_ai_Drive", "share_file", tools.Exit, json.RawMessage(`{"file": "f-123", "with": "b@x.org"}`)); err != nil {
		t.Fatal(err)
	}
	card = ps.last().Text
	if !strings.HasPrefix(card, "Send this out through Drive · share_file?") || !strings.Contains(card, "f-123 is your resource accounts.") ||
		strings.Contains(card, "⟨U+") {
		t.Errorf("the connector's card:\n%s", card)
	}
}

func TestArguments(t *testing.T) {
	for in, want := range map[string]string{
		``:                                      "(no argument)",
		`{}`:                                    "(no argument)",
		`{"b": 2, "a": "x"}`:                    "a: x\nb: 2",
		`{"n": 12345678901234567890}`:           "n: 12345678901234567890",
		`{"to": ["a@x.org", "b@x.org"]}`:        "to:\n```\n[\n  \"a@x.org\",\n  \"b@x.org\"\n]\n```",
		"{\"body\": \"one\\n```\\ntwo\"}":       "body:\n```\none\n`\u200b``\ntwo\n```",
		`{"flag": true, "none": null}`:          "flag: true\nnone: null",
		`{"o": {"k": "v"}, "s": "with: colon"}`: "o:\n```\n{\n  \"k\": \"v\"\n}\n```\ns: with: colon",
	} {
		if got, err := Arguments(json.RawMessage(in)); err != nil || got != want {
			t.Errorf("%s: %q %v, want %q", in, got, err, want)
		}
	}
}

func TestOnlyTheApprovedCallOnce(t *testing.T) {
	x, _, _ := folder(t, fakeclaude.Script{})
	rec, _ := x.Stop(bike, "mail", "send", tools.Exit, json.RawMessage(mail))
	rule := "mcp__mail__send"
	// Nothing goes through before the click.
	if why := x.Allow(rec.ID, rule, json.RawMessage(mail)); why == "" {
		t.Fatal("a call before the click")
	}
	x.update(func(all map[string]*Record) error { all[rec.ID].State = Running; return nil })
	for _, c := range []struct {
		tool, args string
	}{
		{"mcp__mail__delete", mail},
		{"mcp__other__send", mail},
		{rule, strings.Replace(mail, "anna@", "eve@", 1)},
		{rule, `{"to": "anna@example.com", "subject": "The bell"}`},
		{rule, strings.Replace(mail, "}", `, "bcc": "eve@example.com"}`, 1)},
	} {
		if why := x.Allow(rec.ID, c.tool, json.RawMessage(c.args)); why == "" {
			t.Errorf("%s %s let through", c.tool, c.args)
		}
	}
	if why := x.Allow("p-0000000000000000", rule, json.RawMessage(mail)); why == "" {
		t.Error("an unknown exit")
	}
	// The exact call, its keys in any order, once.
	reordered := `{"body": "Hello Anna,\nthe bell came today.\n", "subject": "The bell", "to": "anna@example.com"}`
	if why := x.Allow(rec.ID, rule, json.RawMessage(reordered)); why != "" {
		t.Fatalf("the approved call: %s", why)
	}
	if why := x.Allow(rec.ID, rule, json.RawMessage(mail)); !strings.Contains(why, "once") {
		t.Errorf("a second call: %q", why)
	}
}

func TestDoMakesTheCall(t *testing.T) {
	x, fc, ps := folder(t, fakeclaude.Script{Result: "DONE Sent, message id 42.", Sleep: "300ms"})
	rec, _ := x.Stop(bike, "mail", "send", tools.Exit, json.RawMessage(mail))
	ok, err, why := decide(t, x, rec.ID, ChoiceDo, "mcp__mail__send", json.RawMessage(mail))
	if !ok || err != nil || why != "" {
		t.Fatalf("%v %v %q", ok, err, why)
	}
	calls := fc.Calls(t)
	if len(calls) != 1 {
		t.Fatalf("%d calls", len(calls))
	}
	c := calls[0]
	if i := slices.Index(c.Args, "--allowedTools"); i < 0 || !slices.Equal(c.Args[i+1:], []string{"mcp__mail__send"}) {
		t.Errorf("allowed: %v", c.Args)
	}
	if tools, _ := c.Flag("--tools"); tools != "" {
		t.Errorf("--tools %q", tools)
	}
	cfg, _ := c.Flag("--mcp-config")
	if !slices.Contains(c.Args, "--strict-mcp-config") || !strings.HasPrefix(filepath.Base(cfg), "exit-") {
		t.Errorf("args: %v", c.Args)
	}
	if _, err := os.Stat(cfg); !os.IsNotExist(err) {
		t.Errorf("its MCP configuration is left: %v", err)
	}
	var s run.Settings
	if err := json.Unmarshal([]byte(c.Settings), &s); err != nil {
		t.Fatal(err)
	}
	want, _ := Hook(x.Paths, rec.ID)
	if h := s.Hooks["PreToolUse"]; len(h) != 1 || h[0].Matcher != "*" || len(h[0].Hooks) != 1 || h[0].Hooks[0].Command != want {
		t.Errorf("hooks: %+v", s.Hooks)
	}
	for _, w := range []string{"mcp__mail__send", "anna@example.com", "DONE"} {
		if !strings.Contains(c.Stdin, w) {
			t.Errorf("the task lacks %q:\n%s", w, c.Stdin)
		}
	}
	r, _ := x.Get(rec.ID)
	if r.State != Done || !r.Called || r.Decided.IsZero() {
		t.Errorf("%+v", r)
	}
	// The person sees what the server answered; your journal only the engine's line.
	if last := ps.last(); !strings.Contains(last.Text, "Sent, message id 42.") || len(last.Buttons) != 0 || last.Thread != "bike" {
		t.Errorf("told: %+v", last)
	}
	yours := journalText(t, x.Yours.Dir())
	if !strings.Contains(yours, "mail") || strings.Contains(yours, "message id 42") {
		t.Errorf("your journal:\n%s", yours)
	}
	if out := journalText(t, x.Outside.Dir()); !strings.Contains(out, "message id 42") {
		t.Errorf("the outside journal lacks the answer:\n%s", out)
	}
	// The operator is told once, in the engine's words.
	_, line, told, err := x.Tell(rec.ID)
	if !told || err != nil || !strings.Contains(line, "done") || strings.Contains(line, "42") {
		t.Errorf("tell: %q %v %v", line, told, err)
	}
	if _, _, told, _ := x.Tell(rec.ID); told {
		t.Error("told twice")
	}
	// A second click makes nothing.
	n := ps.count()
	x.Decide(context.Background(), rec.ID, ChoiceDo)
	if len(fc.Calls(t)) != 1 || ps.count() != n+1 {
		t.Errorf("a second click: %d calls", len(fc.Calls(t)))
	}
	if ok, _ := x.Decide(context.Background(), "p-nothing", ChoiceDo); ok {
		t.Error("an unknown post was an exit's")
	}
}

func TestARunIsBelievedOnlyAsFarAsItsCall(t *testing.T) {
	// It says it is done, but the hook let nothing through.
	x, fc, ps := folder(t, fakeclaude.Script{Result: "DONE Sent."})
	rec, _ := x.Stop(bike, "mail", "send", tools.Exit, json.RawMessage(mail))
	if ok, err, _ := decide(t, x, rec.ID, ChoiceDo, "", nil); !ok || err != nil {
		t.Fatalf("%v %v", ok, err)
	}
	if r, _ := x.Get(rec.ID); r.State != Failed || !strings.Contains(ps.last().Text, "nothing was sent") {
		t.Errorf("%s, told %q", r.State, ps.last().Text)
	}
	// It made the call but does not say how it went: nobody knows, it is not made again.
	fc.SetScript(t, fakeclaude.Script{Result: "Hmm.", Sleep: "300ms"})
	rec, _ = x.Stop(bike, "mail", "send", tools.Exit, json.RawMessage(`{"to": "bob@example.com", "body": "Hi"}`))
	decide(t, x, rec.ID, ChoiceDo, "mcp__mail__send", json.RawMessage(`{"to": "bob@example.com", "body": "Hi"}`))
	if r, _ := x.Get(rec.ID); r.State != Unknown {
		t.Errorf("%s", r.State)
	}
	if _, line, _, _ := x.Tell(rec.ID); !strings.Contains(line, "not made again") {
		t.Errorf("tell: %q", line)
	}
	// It made the call and the server refused it.
	fc.SetScript(t, fakeclaude.Script{Result: "FAILED The address does not exist.", Sleep: "300ms"})
	rec, _ = x.Stop(bike, "mail", "send", tools.Exit, json.RawMessage(`{"to": "nobody@example.com", "body": "Hi"}`))
	decide(t, x, rec.ID, ChoiceDo, "mcp__mail__send", json.RawMessage(`{"to": "nobody@example.com", "body": "Hi"}`))
	if r, _ := x.Get(rec.ID); r.State != Failed || !strings.Contains(ps.last().Text, "does not exist") {
		t.Errorf("%s, told %q", r.State, ps.last().Text)
	}
	// The tool was classified otherwise since it was shown: not made.
	rec, _ = x.Stop(bike, "mail", "delete", tools.Destroy, json.RawMessage(`{"id": "m1"}`))
	c, _ := tools.Load(x.Paths.Home)
	c["mail"].Tools["delete"] = tools.Commit
	os.WriteFile(filepath.Join(x.Paths.Home, tools.File), []byte(c.Text()), 0o600)
	n := len(fc.Calls(t))
	x.Decide(context.Background(), rec.ID, ChoiceDo)
	if r, _ := x.Get(rec.ID); r.State != Failed || len(fc.Calls(t)) != n {
		t.Errorf("reclassified: %s, %d calls", r.State, len(fc.Calls(t))-n)
	}
}

func TestDropMakesNothing(t *testing.T) {
	x, fc, ps := folder(t, fakeclaude.Script{Result: "DONE"})
	rec, _ := x.Stop(bike, "mail", "send", tools.Exit, json.RawMessage(mail))
	if ok, err := x.Decide(context.Background(), rec.ID, ChoiceDrop); !ok || err != nil {
		t.Fatalf("%v %v", ok, err)
	}
	if r, _ := x.Get(rec.ID); r.State != Dropped || len(fc.Calls(t)) != 0 || len(ps.last().Buttons) != 0 {
		t.Errorf("%s, %d calls", r.State, len(fc.Calls(t)))
	}
	if _, line, told, _ := x.Tell(rec.ID); !told || !strings.Contains(line, "said no") {
		t.Errorf("tell: %q", line)
	}
	if !strings.Contains(journalText(t, x.Yours.Dir()), "mail") {
		t.Error("your journal lacks it")
	}
	// A card of the same call can be shown again once this one is closed.
	if again, _ := x.Stop(bike, "mail", "send", tools.Exit, json.RawMessage(mail)); again.ID == rec.ID {
		t.Error("a closed exit was shown again")
	}
}

func TestAConnectorsCallLoadsTheConnectors(t *testing.T) {
	args := json.RawMessage(`{"file": "f1", "with": "anna@example.com"}`)
	x, fc, _ := folder(t, fakeclaude.Script{Result: "DONE Shared.", Sleep: "300ms"})
	rec, _ := x.Stop(bike, "claude_ai_Drive", "share_file", tools.Exit, args)
	decide(t, x, rec.ID, ChoiceDo, "mcp__claude_ai_Drive__share_file", args)
	c := fc.Calls(t)[0]
	if slices.Contains(c.Args, "--strict-mcp-config") {
		t.Errorf("a connector's call loads the account's connectors: %v", c.Args)
	}
	if r, _ := x.Get(rec.ID); r.State != Done {
		t.Errorf("%s", r.State)
	}
}

func TestRecover(t *testing.T) {
	x, fc, ps := folder(t, fakeclaude.Script{})
	rec, _ := x.Stop(bike, "mail", "send", tools.Exit, json.RawMessage(mail))
	waiting, _ := x.Stop(bike, "mail", "label", tools.Keep, json.RawMessage(`{"id": "m1"}`))
	x.update(func(all map[string]*Record) error { all[rec.ID].State = Running; return nil })
	if err := x.Recover(); err != nil {
		t.Fatal(err)
	}
	if r, _ := x.Get(rec.ID); r.State != Unknown || len(fc.Calls(t)) != 0 || !strings.Contains(ps.last().Text, "mail") {
		t.Errorf("%s, told %q", r.State, ps.last().Text)
	}
	if r, _ := x.Get(waiting.ID); r.State != Waiting {
		t.Errorf("a waiting exit: %s", r.State)
	}
}

func TestTheHook(t *testing.T) {
	p := home.Paths{Home: "/home/x/assistant", Engine: "/usr/bin/assistant"}
	if h, err := Hook(p, "p-0123456789abcdef"); err != nil || h != "'/usr/bin/assistant' hook-exit '/home/x/assistant' p-0123456789abcdef" {
		t.Errorf("%q %v", h, err)
	}
	if _, err := Hook(p, "p-x; rm -rf"); err == nil {
		t.Error("a bad id")
	}
	if _, err := Hook(home.Paths{Home: "/it's", Engine: "/e"}, "p-0123456789abcdef"); err == nil {
		t.Error("a quote in the folder")
	}
}

func TestParse(t *testing.T) {
	for in, want := range map[string]State{"DONE": Done, "**Done.** ok": Done, "DONE\nid 4": Done, "FAILED: no": Failed, "maybe": Unknown, "": Unknown} {
		if got, _ := parse(in); got != want {
			t.Errorf("%q: %s", in, got)
		}
	}
	if _, a := parse("DONE\nid 4 sent"); a != "id 4 sent" {
		t.Errorf("%q", a)
	}
}

// TestAWebBriefOfHersStartsOnTheClick checks the card of a web run's brief she wrote herself
// (§ 3.3): shown whole, nothing started before the click, started on Do with exactly those
// arguments, never on Drop, and she learns the state and validated values, nothing else.
func TestAWebBriefOfHersStartsOnTheClick(t *testing.T) {
	x, fc, ps := folder(t, fakeclaude.Script{Result: "unused"})
	var started []string
	x.Web = func(_ context.Context, th thread.Thread, args json.RawMessage) (State, string, error) {
		if !same(args, json.RawMessage(`{"skill":"prices","brief":"The M frame, for a rider of 1.80 m."}`)) {
			t.Errorf("the web run got other arguments: %s", args)
		}
		started = append(started, th.Name)
		return Done, `{"state":"done","values":{"price":"129.90 EUR"}}`, nil
	}
	args := json.RawMessage(`{"skill":"prices","brief":"The M frame, for a rider of 1.80 m."}`)
	rec, err := x.Stop(bike, EngineServer, WebTool, tools.Exit, args)
	if err != nil {
		t.Fatal(err)
	}
	card := ps.last()
	if !strings.HasPrefix(card.Headline, "Search the open web") || !strings.Contains(card.Text, "brief: The M frame, for a rider of 1.80 m.") ||
		card.Buttons[0].Label != "Search" || strings.Contains(card.Text, "%!") {
		t.Errorf("the card: %+v", card)
	}
	if len(started) != 0 {
		t.Fatal("a web run started before the click")
	}
	if ok, err := x.Decide(context.Background(), rec.ID, ChoiceDo); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if len(started) != 1 || started[0] != "bike" {
		t.Errorf("started: %q", started)
	}
	if len(fc.Calls(t)) != 0 {
		t.Error("a web card started an exit's run")
	}
	if got, _ := x.Get(rec.ID); got.State != Done {
		t.Errorf("state %s", got.State)
	}
	if ps.last().Text != "The search ran." {
		t.Errorf("told: %q", ps.last().Text)
	}
	_, line, ok, _ := x.Tell(rec.ID)
	if !ok || !strings.Contains(line, "ran your web search") || !strings.Contains(line, "129.90 EUR") {
		t.Errorf("she learns: %q", line)
	}
	// Clicked again: nothing starts twice.
	x.Decide(context.Background(), rec.ID, ChoiceDo)
	if len(started) != 1 {
		t.Errorf("started twice: %q", started)
	}

	// Dropped: nothing starts.
	rec, _ = x.Stop(bike, EngineServer, WebTool, tools.Exit, json.RawMessage(`{"skill":"prices","brief":"Another frame."}`))
	x.Decide(context.Background(), rec.ID, ChoiceDrop)
	if len(started) != 1 {
		t.Errorf("a dropped card started: %q", started)
	}
	if _, line, _, _ := x.Tell(rec.ID); !strings.Contains(line, "nothing was searched") {
		t.Errorf("she learns: %q", line)
	}

	// Without web runs, a card fails and says so.
	x.Web = nil
	rec, _ = x.Stop(bike, EngineServer, WebTool, tools.Exit, json.RawMessage(`{"skill":"prices","brief":"A third."}`))
	x.Decide(context.Background(), rec.ID, ChoiceDo)
	if got, _ := x.Get(rec.ID); got.State != Failed || !strings.Contains(ps.last().Text, "The search failed") {
		t.Errorf("%s, told %q", got.State, ps.last().Text)
	}
}

// TestAlwaysApprovesTheNewDestinations checks the third button (§ 3.5): it approves the call's
// new destinations in settings/destinations.json, committed in her folder, then makes the call as
// Do; a card without new destinations offers no such button.
func TestAlwaysApprovesTheNewDestinations(t *testing.T) {
	x, fc, ps := folder(t, fakeclaude.Script{Result: "DONE Sent.", Sleep: "300ms"})
	plain, _ := x.Stop(bike, "mail", "send", tools.Exit, json.RawMessage(`{"to": "bob@example.com", "body": "Hi"}`))
	if n := len(ps.last().Buttons); n != 2 {
		t.Errorf("a card without new destinations has %d buttons", n)
	}
	rec, err := x.StopNew(bike, "mail", "send", tools.Exit, json.RawMessage(mail), []destination.One{{Address: "anna@example.com"}})
	if err != nil {
		t.Fatal(err)
	}
	card := ps.last()
	if len(card.Buttons) != 3 || card.Buttons[1].Choice != ChoiceAlways || !strings.Contains(card.Text, "Not approved yet: anna@example.com.") ||
		!strings.Contains(card.Answer, "assistant exits always "+rec.ID) {
		t.Errorf("the card: %+v", card)
	}
	ok, err, why := decide(t, x, rec.ID, ChoiceAlways, "mcp__mail__send", json.RawMessage(mail))
	if !ok || err != nil || why != "" {
		t.Fatalf("%v %v %q", ok, err, why)
	}
	if got, _ := x.Get(rec.ID); got.State != Done || len(fc.Calls(t)) != 1 {
		t.Errorf("%s, %d runs", got.State, len(fc.Calls(t)))
	}
	d, err := destination.Load(x.Paths.Home)
	if err != nil || !d.Has(destination.One{Address: "anna@example.com"}) {
		t.Errorf("%+v %v", d, err)
	}
	if out, _ := exec.Command("git", "-C", x.Paths.Home, "log", "--format=%s").Output(); !strings.Contains(string(out), "anna@example.com approved") {
		t.Errorf("not committed: %s", out)
	}
	// Always on a card with nothing new is Do.
	if _, _, why := decide(t, x, plain.ID, ChoiceAlways, "mcp__mail__send", json.RawMessage(`{"to": "bob@example.com", "body": "Hi"}`)); why != "" {
		t.Errorf("always on a plain card: %q", why)
	}
	if d, _ := destination.Load(x.Paths.Home); d.Has(destination.One{Address: "bob@example.com"}) {
		t.Error("a destination was approved without being shown as new")
	}
}

// TestAlwaysKeepsASilentTool checks the card of an exit tool its server says nothing of (#20):
// it offers to make the call and keep the tool with the rule shown; the click writes that class
// and rule in settings/tools.json, committed, and makes the call; a tool no longer an exit is
// left as it is.
func TestAlwaysKeepsASilentTool(t *testing.T) {
	x, fc, ps := folder(t, fakeclaude.Script{Result: "DONE Sent.", Sleep: "300ms"})
	rule := tools.KeepRule{"to": tools.Text, "subject": tools.Text, "body": tools.Text}
	// A card with new destinations offers those, not the tool's class.
	withNew, _ := x.StopWith(bike, "mail", "send", tools.Exit, json.RawMessage(`{"to": "bob@example.com", "body": "Hi"}`),
		[]destination.One{{Address: "bob@example.com"}}, rule)
	if withNew.Always != nil {
		t.Errorf("a card with new destinations: %+v", withNew)
	}
	rec, err := x.StopWith(bike, "mail", "send", tools.Exit, json.RawMessage(mail), nil, rule)
	if err != nil {
		t.Fatal(err)
	}
	card := ps.last()
	if len(card.Buttons) != 3 || card.Buttons[1].Choice != ChoiceAlways || card.Buttons[1].Label != "Do it, and from now on without asking" ||
		!strings.Contains(card.Text, "body (plain text), subject (plain text), to (plain text)") ||
		!strings.Contains(card.Answer, "assistant exits always "+rec.ID) {
		t.Errorf("the card: %+v", card)
	}
	ok, err, why := decide(t, x, rec.ID, ChoiceAlways, "mcp__mail__send", json.RawMessage(mail))
	if !ok || err != nil || why != "" {
		t.Fatalf("%v %v %q", ok, err, why)
	}
	if got, _ := x.Get(rec.ID); got.State != Done || len(fc.Calls(t)) != 1 {
		t.Errorf("%s, %d runs", got.State, len(fc.Calls(t)))
	}
	c, err := tools.Load(x.Paths.Home)
	if err != nil || c["mail"].Tools["send"] != tools.Keep || c["mail"].Keep["send"].String() != rule.String() || c["mail"].Tools["label"] != tools.Keep {
		t.Errorf("%+v %v", c["mail"], err)
	}
	if out, _ := exec.Command("git", "-C", x.Paths.Home, "log", "--format=%s").Output(); !strings.Contains(string(out), "mail · send kept on the person's word") {
		t.Errorf("not committed: %s", out)
	}
	// The tool is no longer an exit: always changes nothing, and makes nothing.
	again, _ := x.StopWith(bike, "mail", "send", tools.Exit, json.RawMessage(`{"to": "eve@example.com"}`), nil, rule)
	if _, err, _ := decide(t, x, again.ID, ChoiceAlways, "", nil); err == nil || len(fc.Calls(t)) != 1 {
		t.Errorf("always on a tool no longer an exit: %v, %d runs", err, len(fc.Calls(t)))
	}
	if got, _ := x.Get(again.ID); got.State != Waiting {
		t.Errorf("the card is %s, not waiting", got.State)
	}
}

// TestAnAgentInstructionOfHersStartsOnTheClick checks the card of an agent's instruction she
// wrote herself (§ 3.6): shown whole, nothing started before the click, started on Start with
// exactly those arguments, and she learns the agent's id.
func TestAnAgentInstructionOfHersStartsOnTheClick(t *testing.T) {
	x, fc, ps := folder(t, fakeclaude.Script{Result: "unused"})
	args := json.RawMessage(`{"project":"app","instruction":"Fix the parser: it drops the last line."}`)
	var started int
	x.Agent = func(_ context.Context, th thread.Thread, got json.RawMessage) (State, string, error) {
		if !same(got, args) || th.Name != "bike" {
			t.Errorf("the agent got %s in %s", got, th.Name)
		}
		started++
		return Done, `{"agent":"a-1","state":"running"}`, nil
	}
	rec, err := x.Stop(bike, EngineServer, AgentTool, tools.Exit, args)
	if err != nil {
		t.Fatal(err)
	}
	card := ps.last()
	if !strings.HasPrefix(card.Headline, "Start an agent") || !strings.Contains(card.Text, "instruction: Fix the parser: it drops the last line.") ||
		card.Buttons[0].Label != "Start" || started != 0 {
		t.Errorf("the card: %+v, started %d", card, started)
	}
	x.Decide(context.Background(), rec.ID, ChoiceDo)
	if started != 1 || len(fc.Calls(t)) != 0 || ps.last().Text != "The agent is started." {
		t.Errorf("started %d, %d runs, told %q", started, len(fc.Calls(t)), ps.last().Text)
	}
	if _, line, ok, _ := x.Tell(rec.ID); !ok || !strings.Contains(line, "started your agent") || !strings.Contains(line, "a-1") {
		t.Errorf("she learns: %q", line)
	}
	rec, _ = x.Stop(bike, EngineServer, AgentTool, tools.Exit, json.RawMessage(`{"project":"app","instruction":"Another."}`))
	x.Decide(context.Background(), rec.ID, ChoiceDrop)
	if _, line, _, _ := x.Tell(rec.ID); started != 1 || !strings.Contains(line, "nothing was started") {
		t.Errorf("dropped: started %d, %q", started, line)
	}
}
