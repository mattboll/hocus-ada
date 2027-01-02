package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/exit"
	"github.com/mattboll/hocus-ada/internal/fakeclaude"
	"github.com/mattboll/hocus-ada/internal/fakemcp"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/mcp"
	"github.com/mattboll/hocus-ada/internal/thread"
	"github.com/mattboll/hocus-ada/internal/tools"
)

// mailServer gives her folder a mail server, its tools classified, but one.
func mailServer(t *testing.T, p home.Paths) {
	t.Helper()
	f := fakemcp.New(t, "mail", fakemcp.Spec{Tools: []mcp.Tool{fakemcp.ReadOnly("search"), fakemcp.Plain("send"), fakemcp.Plain("pay"), fakemcp.Plain("forward")}})
	fakemcp.WriteConfig(t, p.Home, f)
	cl := tools.Classification{"mail": {Family: tools.Data, Tools: map[string]tools.Class{"search": tools.Read, "send": tools.Exit, "pay": tools.Commit}}}
	os.MkdirAll(filepath.Join(p.Home, "settings"), 0o700)
	if err := os.WriteFile(filepath.Join(p.Home, tools.File), []byte(cl.Text()), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Her call that would carry something out is not made: it waits for the person, whole, on a card;
// a read goes through and marks her; a payment and a tool not classified are refused (§ 3.5).
func TestTheMarkHookStopsWhatGoesOut(t *testing.T) {
	dir, p, c := answerFolder(t)
	mailServer(t, p)
	defer func() { stdin = os.Stdin }()
	store := thread.OpenStore(p.State)
	sess, _, _ := store.OperatorSession("general", time.Now(), t.TempDir())
	hook := func(input string) (int, string) {
		stdin = strings.NewReader(input)
		code, _, e := call("hook-mark", dir, "operator", "general", sess.ID)
		return code, e
	}
	send := `{"tool_name": "mcp__mail__send", "tool_input": {"to": "anna@example.com", "body": "Hello"}}`
	code, e := hook(send)
	if code != 2 || !strings.Contains(e, "stopped") || !strings.Contains(e, "do not make the call again") {
		t.Fatalf("send: %d %q", code, e)
	}
	x := exit.New(p, c, func(door.Command) {})
	w, _ := x.Waiting()
	if len(w) != 1 || w[0].Server != "mail" || w[0].Tool != "send" || w[0].Class != tools.Exit || w[0].Thread != "general" ||
		!strings.Contains(e, w[0].ID) {
		t.Fatalf("waiting: %+v", w)
	}
	var args map[string]string
	if json.Unmarshal(w[0].Args, &args); args["to"] != "anna@example.com" || args["body"] != "Hello" {
		t.Errorf("args: %s", w[0].Args)
	}
	// Stopping it is not reading outside content.
	if touched, _ := store.Touched("general", sess.ID); touched {
		t.Error("marked by a stopped call")
	}
	// The same call again is the same card.
	if code, _ := hook(send); code != 2 {
		t.Error("the second call went through")
	}
	if w, _ := x.Waiting(); len(w) != 1 {
		t.Errorf("%d waiting", len(w))
	}
	for in, want := range map[string]string{
		`{"tool_name": "mcp__mail__pay", "tool_input": {}}`:     "pays, confirms or cancels",
		`{"tool_name": "mcp__mail__forward", "tool_input": {}}`: "not classified",
		`{"tool_name": "mcp__other__send", "tool_input": {}}`:   "not classified",
	} {
		if code, e := hook(in); code != 2 || !strings.Contains(e, want) {
			t.Errorf("%s: %d %q", in, code, e)
		}
	}
	// The engine's own servers are not stopped; a read goes through, and marks her.
	if code, e := hook(`{"tool_name": "mcp__assistant__propose", "tool_input": {}}`); code != 0 {
		t.Errorf("propose: %d %q", code, e)
	}
	if code, e := hook(`{"tool_name": "mcp__mail__search", "tool_input": {"q": "bell"}}`); code != 0 {
		t.Errorf("search: %d %q", code, e)
	}
	if touched, _ := store.Touched("general", sess.ID); !touched {
		t.Error("a read did not mark her")
	}
	// Marked, what goes out is still stopped, not refused for the mark.
	if code, e := hook(`{"tool_name": "mcp__mail__send", "tool_input": {"to": "bob@example.com", "body": "Hi"}}`); code != 2 || !strings.Contains(e, "stopped") {
		t.Errorf("marked send: %d %q", code, e)
	}
	// A clean run is refused any server, as before.
	stdin = strings.NewReader(send)
	if code, _, _ := call("hook-mark", dir, "clean"); code != 2 {
		t.Error("the dream reached a server")
	}
	if w, _ := x.Waiting(); len(w) != 2 {
		t.Errorf("%d waiting", len(w))
	}
}

// The card of an exit tool its server says nothing of offers "always" with the rule drawn from
// the server's schema, once the engine has a copy of the server's listing (#20).
func TestASilentToolsCardOffersAlways(t *testing.T) {
	dir, p, c := answerFolder(t)
	mailServer(t, p)
	schema := map[string]any{"type": "object", "properties": map[string]any{"to": map[string]any{"type": "string"}, "n": map[string]any{"type": "number"}}}
	f := fakemcp.New(t, "mail", fakemcp.Spec{Tools: []mcp.Tool{fakemcp.ReadOnly("search"), {Name: "send", InputSchema: schema}, fakemcp.Plain("pay")}})
	fakemcp.WriteConfig(t, p.Home, f)
	defer func() { stdin = os.Stdin }()
	store := thread.OpenStore(p.State)
	sess, _, _ := store.OperatorSession("general", time.Now(), t.TempDir())
	hook := func(input string) {
		stdin = strings.NewReader(input)
		if code, _, e := call("hook-mark", dir, "operator", "general", sess.ID); code != 2 || !strings.Contains(e, "stopped") {
			t.Fatalf("%s: %d %q", input, code, e)
		}
	}
	x := exit.New(p, c, func(door.Command) {})
	hook(`{"tool_name": "mcp__mail__send", "tool_input": {"to": "anna@example.com"}}`)
	if w, _ := x.Waiting(); len(w) != 1 || w[0].Always != nil {
		t.Fatalf("without a copy of the listing: %+v", w)
	}
	if _, err := (tools.Lister{Home: p.Home, State: p.State}).List(context.Background(), "mail"); err != nil {
		t.Fatal(err)
	}
	hook(`{"tool_name": "mcp__mail__send", "tool_input": {"to": "bob@example.com"}}`)
	w, _ := x.Waiting()
	var got *exit.Record
	for i := range w {
		if strings.Contains(string(w[i].Args), "bob@") {
			got = &w[i]
		}
	}
	if len(w) != 2 || got == nil || got.Always.String() != "n: value, to: text" {
		t.Fatalf("with a copy: %+v", w)
	}
	// A call its rule would not cover gets no "always": an argument the schema does not have.
	hook(`{"tool_name": "mcp__mail__send", "tool_input": {"to": "eve@example.com", "cc": "x"}}`)
	for _, r := range func() []exit.Record { w, _ := x.Waiting(); return w }() {
		if strings.Contains(string(r.Args), "eve@") && r.Always != nil {
			t.Errorf("an uncovered call: %+v", r)
		}
	}
}

// The run that makes an exit is let through only that call, once.
func TestTheExitHook(t *testing.T) {
	dir, p, c := answerFolder(t)
	mailServer(t, p)
	fakeclaude.Install(t, fakeclaude.Script{Result: "DONE", Sleep: "500ms"})
	defer func() { stdin = os.Stdin }()
	x := exit.New(p, c, func(door.Command) {})
	args := json.RawMessage(`{"to": "anna@example.com", "body": "Hello"}`)
	rec, err := x.Stop(thread.Thread{Name: door.General}, "mail", "send", tools.Exit, args)
	if err != nil {
		t.Fatal(err)
	}
	hook := func(input string, a ...string) (int, string) {
		stdin = strings.NewReader(input)
		code, _, e := call(append([]string{"hook-exit", dir}, a...)...)
		return code, e
	}
	approved := `{"tool_name": "mcp__mail__send", "tool_input": {"body": "Hello", "to": "anna@example.com"}}`
	if code, _ := hook(approved, rec.ID); code != 2 {
		t.Fatal("let through before the click")
	}
	done := make(chan struct{})
	go func() { x.Decide(context.Background(), rec.ID, exit.ChoiceDo); close(done) }()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if r, _ := x.Get(rec.ID); r.State == exit.Running {
			break
		}
	}
	for _, in := range []string{
		`{"tool_name": "mcp__mail__send", "tool_input": {"to": "eve@example.com", "body": "Hello"}}`,
		`{"tool_name": "mcp__mail__pay", "tool_input": {"to": "anna@example.com", "body": "Hello"}}`,
		`{"tool_name": "Bash", "tool_input": {"command": "curl"}}`,
		`garbage`,
	} {
		if code, e := hook(in, rec.ID); code != 2 || e == "" {
			t.Errorf("%s: %d", in, code)
		}
	}
	if code, e := hook(approved, rec.ID); code != 0 {
		t.Errorf("the approved call: %d %q", code, e)
	}
	if code, e := hook(approved, rec.ID); code != 2 || !strings.Contains(e, "once") {
		t.Errorf("twice: %d %q", code, e)
	}
	<-done
	if r, _ := x.Get(rec.ID); r.State != exit.Done {
		t.Errorf("%s", r.State)
	}
	for _, a := range [][]string{{}, {"../x"}, {rec.ID, "more"}} {
		if code, _ := hook(approved, a...); code != 2 {
			t.Errorf("%v: %d", a, code)
		}
	}
}

func TestExitsFromTheCommandLine(t *testing.T) {
	dir, p, c := answerFolder(t)
	mailServer(t, p)
	fc := fakeclaude.Install(t, fakeclaude.Script{Result: "DONE"})
	x := exit.New(p, c, func(door.Command) {})
	th := thread.Thread{Name: door.General, Title: "General"}
	var ids []string
	for _, to := range []string{"anna@example.com", "bob@example.com"} {
		rec, err := x.Stop(th, "mail", "send", tools.Exit, json.RawMessage(`{"to": "`+to+`", "body": "Hello"}`))
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, rec.ID)
	}
	if _, out, _ := call("exits", dir); !strings.Contains(out, "to: anna@example.com") || !strings.Contains(out, "assistant exits do "+ids[0]) ||
		!strings.Contains(out, "bob@example.com") || !strings.Contains(out, "mail · send (exit)") {
		t.Errorf("list:\n%s", out)
	}
	// The exact call, as the server gets it (#72).
	if code, out, _ := call("exits", "show", ids[0], dir); code != 0 || !strings.Contains(out, "server: mail") ||
		!strings.Contains(out, "mcp__mail__send") || !strings.Contains(out, `"to": "anna@example.com"`) {
		t.Errorf("show: %d\n%s", code, out)
	}
	for _, bad := range [][]string{{"exits", "do", "../x", dir}, {"exits", "make", ids[0], dir}, {"exits", "show", "../x", dir}} {
		if code, _, _ := call(bad...); code != 2 {
			t.Errorf("%v: %d", bad, code)
		}
	}
	// The fake run calls no tool, so the engine does not believe it made the call: what is checked
	// here is that it ran once, on the click.
	if code, out, e := call("exits", "do", ids[0], dir); code != 0 || !strings.Contains(out, "It is now failed") {
		t.Errorf("do: %d %q %q", code, out, e)
	}
	if code, _, e := call("exits", "do", ids[0], dir); code != 1 || !strings.Contains(e, "nothing waiting") {
		t.Errorf("twice: %d %q", code, e)
	}
	if code, out, _ := call("exits", "drop", ids[1], dir); code != 0 || !strings.Contains(out, "dropped") {
		t.Errorf("drop: %q", out)
	}
	// One run for the call, and a turn of hers after each decision, in the engine's words (#76).
	calls := fc.Calls(t)
	if len(calls) != 3 || !strings.Contains(calls[1].Stdin, "your call mail · send failed") ||
		!strings.Contains(calls[2].Stdin, "The person said no to your call mail · send") {
		for _, c := range calls {
			t.Logf("%s", c.Stdin)
		}
		t.Errorf("%d runs", len(calls))
	}
	if _, out, _ := call("exits", dir); !strings.Contains(out, "Nothing waiting") {
		t.Errorf("after: %q", out)
	}
}
