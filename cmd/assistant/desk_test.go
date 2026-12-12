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

func TestTheDeskHook(t *testing.T) {
	dir := desktopFolder(t)
	defer func() { stdin = os.Stdin }()
	for in, want := range map[string]int{
		`{"tool_name": "mcp__screen__click", "tool_input": {"x": 1}}`:  0,
		`{"tool_name": "mcp__screen__close_window", "tool_input": {}}`: 2,
		`{"tool_name": "mcp__screen__run_command", "tool_input": {}}`:  2,
		`{"tool_name": "mcp__mail__send", "tool_input": {}}`:           2,
		`{"tool_name": "Bash", "tool_input": {"command": "xdotool"}}`:  2,
		`{"tool_name": "mcp__assistant__desk", "tool_input": {}}`:      2,
		`garbage`: 2,
	} {
		stdin = strings.NewReader(in)
		if code, _, e := call("hook-desk", dir); code != want || code == 2 && e == "" {
			t.Errorf("%s: %d %q", in, code, e)
		}
	}
	if code, _, _ := call("hook-desk"); code != 2 {
		t.Error("no folder")
	}
}

// Calling the desk marks her conversation: what it saw on the screen comes back to her.
func TestTheDeskMarksHerConversation(t *testing.T) {
	dir, p, _ := answerFolder(t)
	defer func() { stdin = os.Stdin }()
	store := thread.OpenStore(p.State)
	sess, _, _ := store.OperatorSession("general", time.Now(), t.TempDir())
	stdin = strings.NewReader(`{"tool_name": "mcp__assistant__desk", "tool_input": {}}`)
	if code, _, e := call("hook-mark", dir, "operator", "general", sess.ID); code != 0 {
		t.Fatalf("%d %q", code, e)
	}
	if touched, _ := store.Touched("general", sess.ID); !touched {
		t.Error("not marked")
	}
	// Marked, she may still call it: it takes no word of hers.
	stdin = strings.NewReader(`{"tool_name": "mcp__assistant__desk", "tool_input": {}}`)
	if code, _, e := call("hook-mark", dir, "operator", "general", sess.ID); code != 0 {
		t.Errorf("marked: %d %q", code, e)
	}
}
