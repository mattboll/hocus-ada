package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/fakemcp"
	"github.com/mattboll/hocus-ada/internal/mcp"
	"github.com/mattboll/hocus-ada/internal/thread"
)

// desktopFolder is her folder with a desktop server set in config.json.
func desktopFolder(t *testing.T) string {
	t.Helper()
	dir, p, _ := answerFolder(t)
	f := fakemcp.New(t, "screen", fakemcp.Spec{Tools: []mcp.Tool{fakemcp.ReadOnly("list_windows"), fakemcp.Plain("click"),
		fakemcp.Plain("close_window"), fakemcp.Plain("run_command")}})
	fakemcp.WriteConfig(t, p.Home, f)
	cfg := map[string]any{}
	if b, err := os.ReadFile(filepath.Join(p.Home, "config.json")); err == nil {
		json.Unmarshal(b, &cfg)
	}
	cfg["desktop"] = map[string]any{"server": "screen", "tools": []string{"list_windows", "click", "type"}, "deny": []string{"close_window"}}
	b, _ := json.Marshal(cfg)
	if err := os.WriteFile(filepath.Join(p.Home, "config.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestTheDesktopCommand(t *testing.T) {
	dir := desktopFolder(t)
	if code, out, e := call("desktop", dir); code != 0 || !strings.Contains(out, "screen") || !strings.Contains(out, "list_windows, click, type") ||
		!strings.Contains(out, "Refused by name: close_window") {
		t.Errorf("show: %d %q %q", code, out, e)
	}
	code, out, e := call("desktop", "check", dir)
	for _, want := range []string{"allowed   click", "allowed   list_windows", "refused   close_window", "neither   run_command", "missing   type", "1 tool(s) neither"} {
		if !strings.Contains(out, want) {
			t.Errorf("check lacks %q:\n%s", want, out)
		}
	}
	if code != 0 {
		t.Errorf("check: %d %q", code, e)
	}
	if code, _, _ := call("desktop", "check", dir, "more"); code != 2 {
		t.Error("too many arguments")
	}
	// No desktop set: said, not guessed.
	other, _, _ := answerFolder(t)
	if code, _, e := call("desktop", other); code != 1 || !strings.Contains(e, "no desktop server is set") {
		t.Errorf("none: %d %q", code, e)
	}
}

// Her own calls of the desktop (#25): its allowed tools go without a card, at any mark, and each
// marks her conversation; one denied by name is refused; another of its tools is decided by its
// class, a tool not classified refused.
func TestHerDesktopCalls(t *testing.T) {
	dir := desktopFolder(t)
	p, _, err := open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { stdin = os.Stdin }()
	store := thread.OpenStore(p.State)
	sess, _, _ := store.OperatorSession("general", time.Now(), t.TempDir())
	hook := func(in string) (int, string) {
		stdin = strings.NewReader(in)
		code, _, e := call("hook-mark", dir, "operator", "general", sess.ID)
		return code, e
	}
	if code, e := hook(`{"tool_name": "mcp__screen__list_windows", "tool_input": {}}`); code != 0 {
		t.Fatalf("list_windows: %d %q", code, e)
	}
	if touched, _ := store.Touched("general", sess.ID); !touched {
		t.Error("what she saw on the screen did not mark her")
	}
	// Marked, she still drives it.
	if code, e := hook(`{"tool_name": "mcp__screen__click", "tool_input": {"window": 3, "label": "Print"}}`); code != 0 {
		t.Errorf("a click once marked: %d %q", code, e)
	}
	for in, want := range map[string]string{
		`{"tool_name": "mcp__screen__close_window", "tool_input": {}}`: "denied",
		`{"tool_name": "mcp__screen__run_command", "tool_input": {}}`:  "not classified",
	} {
		if code, e := hook(in); code != 2 || !strings.Contains(e, want) {
			t.Errorf("%s: %d %q", in, code, e)
		}
	}
}
