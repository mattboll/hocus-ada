package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	named "github.com/mattboll/hocus-ada/internal/command"
	"github.com/mattboll/hocus-ada/internal/thread"
)

// A named command runs from a clean and from a touched conversation, as the person named it, its
// arguments checked by kind; one that reaches the network marks her, and once she is marked takes
// no argument. Each run is in the outside journal (#24).
func TestANamedCommandRuns(t *testing.T) {
	dir, p, c := answerFolder(t)
	bin := t.TempDir()
	prog := filepath.Join(bin, "count.sh")
	os.WriteFile(prog, []byte("#!/bin/sh\necho \"counted $1\"\n"), 0o700)
	os.WriteFile(filepath.Join(bin, "fetch.sh"), []byte("#!/bin/sh\necho fetched\n"), 0o700)
	os.MkdirAll(filepath.Join(p.Home, "inbox"), 0o700)
	letter := filepath.Join(p.Home, "inbox", "letter.txt")
	os.WriteFile(letter, []byte("hello\n"), 0o600)
	cs := named.Commands{
		"count": {Run: []string{prog, "{file}"}, Args: map[string]named.Kind{"file": named.Path}},
		"fetch": {Run: []string{filepath.Join(bin, "fetch.sh"), "{what}"}, Args: map[string]named.Kind{"what": named.Value}, Network: true},
	}
	os.MkdirAll(filepath.Join(p.Home, "settings"), 0o700)
	os.WriteFile(filepath.Join(p.Home, named.File), []byte(cs.Text()), 0o600)

	defer func() { stdin = os.Stdin }()
	store := thread.OpenStore(p.State)
	sess, _, _ := store.OperatorSession("general", time.Now(), t.TempDir())
	hook := func(name string, args map[string]string) (int, string) {
		b, _ := json.Marshal(map[string]any{"tool_name": "mcp__assistant__run_command", "tool_input": map[string]any{"name": name, "args": args}})
		stdin = strings.NewReader(string(b))
		code, _, e := call("hook-mark", dir, "operator", "general", sess.ID)
		return code, e
	}
	th := thread.Thread{Name: "general", Title: "General"}
	run := func(name string, args map[string]string) map[string]any {
		t.Helper()
		text, err := runCommand(context.Background(), p, c, th, name, args)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var out map[string]any
		json.Unmarshal([]byte(text), &out)
		return out
	}

	// Clean: a command that reaches no network keeps her clean.
	if code, e := hook("count", map[string]string{"file": letter}); code != 0 {
		t.Fatalf("count, clean: %d %s", code, e)
	}
	if touched, _ := store.Touched("general", sess.ID); touched {
		t.Error("a command that reaches no network marked her")
	}
	if out := run("count", map[string]string{"file": letter}); out["exit"] != 0.0 || out["output"] != "counted "+letter+"\n" || out["outside"] != nil {
		t.Errorf("count: %v", out)
	}
	// One that reaches the network marks her, and its output says it is outside content.
	if code, e := hook("fetch", map[string]string{"what": "news"}); code != 0 {
		t.Fatalf("fetch, clean: %d %s", code, e)
	}
	if touched, _ := store.Touched("general", sess.ID); !touched {
		t.Error("a command that reaches the network did not mark her")
	}
	if out := run("fetch", map[string]string{"what": "news"}); out["output"] != "fetched\n" || out["outside"] == nil {
		t.Errorf("fetch: %v", out)
	}
	// Touched: the first still runs with its arguments; the networked one takes none.
	if code, e := hook("count", map[string]string{"file": letter}); code != 0 {
		t.Errorf("count, touched: %d %s", code, e)
	}
	if code, e := hook("fetch", map[string]string{"what": "a secret"}); code != 2 || !strings.Contains(e, "without arguments") {
		t.Errorf("fetch with an argument, touched: %d %s", code, e)
	}
	// Arguments out of their kind, and a command that is not named, run nothing.
	for name, args := range map[string]map[string]string{
		"count":   {"file": "/etc/passwd"},
		"fetch":   {"what": "--upload-file=/etc/passwd"},
		"unnamed": nil,
	} {
		if _, err := runCommand(context.Background(), p, c, th, name, args); err == nil {
			t.Errorf("%s %v ran", name, args)
		}
	}
	// Each run is in the outside journal.
	out, _ := exec.Command("grep", "-r", "-h", "command · general", p.Outside).Output()
	if n := strings.Count(string(out), "command · general"); n != 4 {
		t.Errorf("%d lines in the outside journal, want 4 (two runs, before and after): %s", n, out)
	}
}
