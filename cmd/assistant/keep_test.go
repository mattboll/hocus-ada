package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/exit"
	"github.com/mattboll/hocus-ada/internal/fakemcp"
	"github.com/mattboll/hocus-ada/internal/journal"
	"github.com/mattboll/hocus-ada/internal/mcp"
	"github.com/mattboll/hocus-ada/internal/resources"
	"github.com/mattboll/hocus-ada/internal/thread"
	"github.com/mattboll/hocus-ada/internal/tools"
)

// A keep call its rule covers goes without a click and leaves its line in the outside journal; on
// one of the person's own resources it does not mark her, while a read of another one does. Any
// other keep call is stopped, as an exit (§ 3.5).
func TestTheMarkHookLetsAKeepCallItsRuleCovers(t *testing.T) {
	dir, p, c := answerFolder(t)
	f := fakemcp.New(t, "sheets", fakemcp.Spec{Tools: []mcp.Tool{fakemcp.Plain("update_values"), fakemcp.Plain("label"), fakemcp.ReadOnly("get_values")}})
	fakemcp.WriteConfig(t, p.Home, f)
	cl := tools.Classification{"sheets": {Family: tools.Data,
		Tools: map[string]tools.Class{"update_values": tools.Keep, "label": tools.Keep, "get_values": tools.Read},
		Keep:  map[string]tools.KeepRule{"update_values": {"sheet": tools.Resource, "range": tools.Value, "values": tools.Value}}}}
	os.MkdirAll(filepath.Join(p.Home, "settings"), 0o700)
	os.WriteFile(filepath.Join(p.Home, tools.File), []byte(cl.Text()), 0o600)
	res := resources.Resources{"budget": {Server: "sheets", ID: "sheet-1", Read: resources.ReadYou, Write: resources.WriteClick}}
	os.WriteFile(filepath.Join(p.Home, resources.File), []byte(res.Text()), 0o600)
	defer func() { stdin = os.Stdin }()
	store := thread.OpenStore(p.State)
	sess, _, _ := store.OperatorSession("general", time.Now(), t.TempDir())
	hook := func(input string) (int, string) {
		stdin = strings.NewReader(input)
		code, _, e := call("hook-mark", dir, "operator", "general", sess.ID)
		return code, e
	}
	x := exit.New(p, c, func(door.Command) {})

	covered := `{"tool_name": "mcp__sheets__update_values", "tool_input": {"sheet": "sheet-1", "range": "A1", "values": [["Bell", 12]]}}`
	if code, e := hook(covered); code != 0 {
		t.Fatalf("covered: %d %q", code, e)
	}
	if w, _ := x.Waiting(); len(w) != 0 {
		t.Errorf("a card for a covered call: %+v", w)
	}
	if touched, _ := store.Touched("general", sess.ID); touched {
		t.Error("a keep call on the person's own sheet marked her")
	}
	if code, e := hook(`{"tool_name": "mcp__sheets__get_values", "tool_input": {"sheet": "sheet-1"}}`); code != 0 {
		t.Fatalf("a read of the person's own sheet: %d %q", code, e)
	}
	if touched, _ := store.Touched("general", sess.ID); touched {
		t.Error("a read of the person's own sheet marked her")
	}
	if code, e := hook(`{"tool_name": "mcp__sheets__get_values", "tool_input": {"sheet": "sheet-9"}}`); code != 0 {
		t.Fatalf("a read of another sheet: %d %q", code, e)
	}
	if touched, _ := store.Touched("general", sess.ID); !touched {
		t.Error("a read of another sheet did not mark her")
	}
	entries, _ := journal.Yours(journal.OpenOutside(p)).Since(time.Now().Add(-time.Hour))
	if len(entries) != 1 || !strings.Contains(entries[0].Text, `sheets · update_values {"sheet":"sheet-1","range":"A1","values":[["Bell",12]]}`) ||
		!strings.Contains(entries[0].Who, "keep · general") {
		t.Errorf("outside journal: %+v", entries)
	}

	for in, want := range map[string]string{
		`{"tool_name": "mcp__sheets__update_values", "tool_input": {"sheet": "sheet-1", "values": [["=IMAGE(\"https://x/1\")"]]}}`: "values: a formula",
		`{"tool_name": "mcp__sheets__update_values", "tool_input": {"sheet": "sheet-9", "values": [["Bell"]]}}`:                    "sheet: not one of her resources",
		`{"tool_name": "mcp__sheets__update_values", "tool_input": {"sheet": "sheet-1", "share": "anna@example.com"}}`:             "share: the rule does not name",
		`{"tool_name": "mcp__sheets__label", "tool_input": {"id": "m-1"}}`:                                                         "it has no keep rule",
	} {
		code, e := hook(in)
		if code != 2 || !strings.Contains(e, "stopped") || !strings.Contains(e, "its rule does not cover this call ("+want) {
			t.Errorf("%s: %d %q", in, code, e)
		}
	}
	if w, _ := x.Waiting(); len(w) != 4 {
		t.Errorf("%d cards, want 4", len(w))
	}
}
