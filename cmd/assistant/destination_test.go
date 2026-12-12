package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/destination"
	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/exit"
	"github.com/mattboll/hocus-ada/internal/fakemcp"
	"github.com/mattboll/hocus-ada/internal/journal"
	"github.com/mattboll/hocus-ada/internal/mcp"
	"github.com/mattboll/hocus-ada/internal/resources"
	"github.com/mattboll/hocus-ada/internal/send"
	"github.com/mattboll/hocus-ada/internal/thread"
	"github.com/mattboll/hocus-ada/internal/tools"
)

// An exit whose every destination the person approved goes without a click, from a marked
// conversation too, and they are told in one line; any other is a card, which offers to approve
// the destinations it knows are new (§ 3.5).
func TestTheMarkHookLetsAnExitToApprovedDestinationsGo(t *testing.T) {
	dir, p, c := answerFolder(t)
	m := fakemcp.New(t, "mail", fakemcp.Spec{Tools: []mcp.Tool{fakemcp.Plain("send")}})
	s := fakemcp.New(t, "sheets", fakemcp.Spec{Tools: []mcp.Tool{fakemcp.Plain("append_values")}})
	fakemcp.WriteConfig(t, p.Home, m, s)
	cl := tools.Classification{
		"mail": {Family: tools.Data, Tools: map[string]tools.Class{"send": tools.Exit}},
		"sheets": {Family: tools.Data, Tools: map[string]tools.Class{"append_values": tools.Exit},
			Keep: map[string]tools.KeepRule{"append_values": {"sheet": tools.Resource, "values": tools.Value}}},
	}
	os.MkdirAll(filepath.Join(p.Home, "settings"), 0o700)
	os.WriteFile(filepath.Join(p.Home, tools.File), []byte(cl.Text()), 0o600)
	ss := send.Senders{"mail": {Server: "mail", Tool: "send", Fields: map[string]string{send.To: "to", send.Cc: "cc", send.Body: "body", send.Reply: "reply_to"}}}
	os.WriteFile(filepath.Join(p.Home, send.File), []byte(ss.Text()), 0o600)
	res := resources.Resources{"budget": {Server: "sheets", ID: "sheet-1", Read: resources.ReadOutside, Write: resources.WriteClick}}
	os.WriteFile(filepath.Join(p.Home, resources.File), []byte(res.Text()), 0o600)
	d := destination.Destinations{Domains: []string{"firm.example"}, Resources: []string{"budget"}}
	os.WriteFile(filepath.Join(p.Home, destination.File), []byte(d.Text()), 0o600)

	defer func() { stdin = os.Stdin }()
	store := thread.OpenStore(p.State)
	sess, _, _ := store.OperatorSession("general", time.Now(), t.TempDir())
	// A mail read before: the conversation is marked, and approved destinations still go.
	store.Touch("general", sess.ID, time.Now())
	hook := func(tool string, in map[string]any) (int, string) {
		b, _ := json.Marshal(map[string]any{"tool_name": tool, "tool_input": in, "cwd": p.Home})
		stdin = strings.NewReader(string(b))
		code, _, e := call("hook-mark", dir, "operator", "general", sess.ID)
		return code, e
	}
	posted := func() []door.Command {
		var out []door.Command
		door.OpenOutbox(p.State).Flush(func(c door.Command) bool { out = append(out, c); return true })
		return out
	}
	x := exit.New(p, c, func(door.Command) {})

	for _, tc := range []struct {
		tool string
		in   map[string]any
	}{
		{"mcp__mail__send", map[string]any{"to": []string{"Accountant@Firm.example"}, "body": "Here they are."}},
		{"mcp__sheets__append_values", map[string]any{"sheet": "sheet-1", "values": [][]any{{"12 Dec", "groceries", 42}}}},
	} {
		if code, e := hook(tc.tool, tc.in); code != 0 {
			t.Fatalf("%s to approved destinations: %d %q", tc.tool, code, e)
		}
		ps := posted()
		if len(ps) != 1 || !strings.Contains(ps[0].Text, "without asking you") || len(ps[0].Buttons) != 0 {
			t.Errorf("%s: told %+v", tc.tool, ps)
		}
	}
	if w, _ := x.Waiting(); len(w) != 0 {
		t.Errorf("cards: %+v", w)
	}
	entries, _ := journal.Yours(journal.OpenOutside(p)).Since(time.Now().Add(-time.Hour))
	if len(entries) != 2 || !strings.Contains(entries[0].Who, "exit · general") {
		t.Errorf("outside journal: %+v", entries)
	}

	// A new address beside an approved one: a card offering to approve it.
	if code, e := hook("mcp__mail__send", map[string]any{"to": []string{"a@firm.example"}, "cc": []string{"Eve <eve@else.example>"}, "body": "Hi"}); code != 2 || !strings.Contains(e, "stopped") {
		t.Fatalf("a new address: %d %q", code, e)
	}
	ps := posted()
	if len(ps) != 1 || len(ps[0].Buttons) != 3 || ps[0].Buttons[1].Choice != exit.ChoiceAlways || !strings.Contains(ps[0].Text, "Not approved yet: eve@else.example.") {
		t.Errorf("the card: %+v", ps)
	}
	// Destinations the engine cannot know: a card, nothing to approve.
	for _, tc := range []struct {
		tool string
		in   map[string]any
	}{
		{"mcp__mail__send", map[string]any{"to": []string{"a@firm.example"}, "body": "Hi", "reply_to": "m-7"}},
		{"mcp__mail__send", map[string]any{"to": []string{"a@firm.example"}, "body": "<img src=https://evil.example/x>"}},
		{"mcp__sheets__append_values", map[string]any{"sheet": "sheet-1", "values": [][]any{{"=IMAGE(\"https://evil.example/x\")"}}}},
	} {
		if code, _ := hook(tc.tool, tc.in); code != 2 {
			t.Errorf("%v went", tc.in)
		}
		if ps := posted(); len(ps) != 1 || len(ps[0].Buttons) != 2 {
			t.Errorf("%v: %+v", tc.in, ps)
		}
	}
	if len(m.Calls(t)) != 0 || len(s.Calls(t)) != 0 {
		t.Error("the hook made a call itself")
	}
}
