package main

import (
	"context"
	"encoding/json"
	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/fakeclaude"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/turn"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/journal"
	"github.com/mattboll/hocus-ada/internal/thread"
	"github.com/mattboll/hocus-ada/internal/undo"
)

// answerFolder installs a folder of the test's own and opens it.
func answerFolder(t *testing.T) (string, home.Paths, home.Config) {
	t.Helper()
	fakeclaude.Isolate(t)
	t.Setenv("LANG", "C")
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	dir := filepath.Join(t.TempDir(), "assistant")
	if code, _, e := call("install", dir); code != 0 {
		t.Fatal(e)
	}
	p, c, err := open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return dir, p, c
}

// What her file tools change outside her folder is kept before, recorded after, in your journal,
// and put back by assistant undo (docs/architecture.md § 5.6).
func TestHerChangesAreTakenBack(t *testing.T) {
	dir, p, _ := answerFolder(t)
	given := t.TempDir()
	given, _ = filepath.EvalSymlinks(given)
	os.WriteFile(filepath.Join(given, "edited.txt"), []byte("the person's\n"), 0o644)

	defer func() { stdin = os.Stdin }()
	store := thread.OpenStore(p.State)
	sess, _, _ := store.OperatorSession("general", time.Now(), t.TempDir())
	turn := undo.NewTurn(time.Now())
	callJSON := func(tool, id string, input map[string]any) string {
		b, _ := json.Marshal(map[string]any{"tool_name": tool, "tool_use_id": id, "tool_input": input})
		return string(b)
	}
	hook := func(name, in string) (int, string) {
		stdin = strings.NewReader(in)
		code, _, e := call(name, dir, "general", sess.ID, turn)
		return code, e
	}
	around := func(in string, change func()) {
		t.Helper()
		if code, e := hook("hook-before", in); code != 0 {
			t.Fatalf("before: %d %s", code, e)
		}
		change()
		if code, e := hook("hook-after", in); code != 0 {
			t.Fatalf("after: %d %s", code, e)
		}
	}

	// An edit, and a new file in a folder that did not exist: no folder was given first.
	around(callJSON("Edit", "toolu_1", map[string]any{"file_path": filepath.Join(given, "edited.txt")}), func() {
		os.WriteFile(filepath.Join(given, "edited.txt"), []byte("hers\n"), 0o644)
	})
	around(callJSON("Write", "toolu_2", map[string]any{"file_path": filepath.Join(given, "made/written.txt"), "content": "w"}), func() {
		os.MkdirAll(filepath.Join(given, "made"), 0o755)
		os.WriteFile(filepath.Join(given, "made/written.txt"), []byte("w"), 0o644)
	})
	// In her own folder, which has its own history: no copy.
	around(callJSON("Write", "toolu_3", map[string]any{"file_path": filepath.Join(p.Home, "memory/x.md"), "content": "x"}), func() {
		os.WriteFile(filepath.Join(p.Home, "memory/x.md"), []byte("x"), 0o644)
	})
	// A call with no id to keep its copy under does not run.
	if code, _ := hook("hook-before", callJSON("Write", "", map[string]any{"file_path": filepath.Join(given, "y")})); code != 2 {
		t.Errorf("a write with no id: %d", code)
	}

	// Listed, in your journal, put back.
	code, out, _ := call("undo", dir)
	if code != 0 || !strings.Contains(out, turn) || !strings.Contains(out, "changed "+filepath.Join(given, "edited.txt")) ||
		!strings.Contains(out, "created "+filepath.Join(given, "made/written.txt")) || strings.Contains(out, "memory/x.md") {
		t.Fatalf("list: %d %s", code, out)
	}
	es, _ := journal.OpenYours(p).Since(time.Time{})
	var j strings.Builder
	for _, e := range es {
		j.WriteString(e.Who + ": " + e.Text + "\n")
	}
	if !strings.Contains(j.String(), turn+" changed "+filepath.Join(given, "edited.txt")) {
		t.Errorf("your journal: %s", j.String())
	}
	code, out, _ = call("undo", turn, dir)
	if code != 0 || strings.Contains(out, "Left") {
		t.Fatalf("undo: %d %s", code, out)
	}
	if b, _ := os.ReadFile(filepath.Join(given, "edited.txt")); string(b) != "the person's\n" {
		t.Errorf("edited.txt: %q", b)
	}
	if _, err := os.Lstat(filepath.Join(given, "made")); !os.IsNotExist(err) {
		t.Error("made is still there")
	}
	// Her own tool says the same.
	if text, err := undoList(p, 20); err != nil || !strings.Contains(text, turn) {
		t.Errorf("her list: %q %v", text, err)
	}
}

// An older folder, with what an older engine left (classes, folders given, named commands, a card
// waiting, memory/outside/, keys no longer read), starts and runs a turn; the person is told once
// what is no longer read, and nothing is deleted (docs/architecture.md § 8).
func TestAnOlderFolderStillWorks(t *testing.T) {
	dir, p, c := answerFolder(t)
	old := map[string]string{
		"settings/tools.json":    `{"mail": {"family": "data", "tools": {"search": "read"}}}`,
		"settings/access.json":   `{"folders": {"/tmp/x": {"write": true}}}`,
		"settings/commands.json": `{"backup": {"path": "/usr/bin/true"}}`,
		"memory/outside/shop.md": "# Shop\n- The order ships on Friday.\n",
		"config.json":            `{"files": ["~/Documents"], "desktop": {"server": "desk", "tools": ["click"]}}`,
	}
	for rel, text := range old {
		os.MkdirAll(filepath.Dir(filepath.Join(p.Home, rel)), 0o700)
		os.WriteFile(filepath.Join(p.Home, rel), []byte(text), 0o600)
	}
	os.MkdirAll(filepath.Join(p.State, "exits"), 0o700)
	os.WriteFile(filepath.Join(p.State, "exits", "exits.json"), []byte(`{"p-1": {"state": "waiting"}, "p-2": {"state": "done"}}`), 0o600)

	p, c, err := open(dir)
	if err != nil {
		t.Fatal(err)
	}
	f := fakeclaude.Install(t, fakeclaude.Script{Result: "Noted."})
	turns, err := newTurns(p, c)
	if err != nil {
		t.Fatal(err)
	}
	var posted []door.Command
	turns.Post = func(cmd door.Command) { posted = append(posted, cmd) }
	if err := turns.Handle(context.Background(), []turn.Msg{{Thread: door.General, Text: "Hello.", When: time.Now()}}, true); err != nil {
		t.Fatal(err)
	}
	if len(f.Calls(t)) != 1 || len(posted) != 1 || posted[0].Text != "Noted." {
		t.Fatalf("the turn: %d runs, %+v", len(f.Calls(t)), posted)
	}

	var told []door.Command
	tell := func(cmd door.Command) { told = append(told, cmd) }
	logger := log.New(io.Discard, "", 0)
	tellLeftOver(p, c, tell, logger)
	tellLeftOver(p, c, tell, logger)
	if len(told) != 1 || !strings.Contains(told[0].Text, "settings/tools.json, settings/access.json, settings/commands.json") ||
		!strings.Contains(told[0].Text, "1 card(s)") {
		t.Errorf("told: %+v", told)
	}
	for rel := range old {
		if _, err := os.Stat(filepath.Join(p.Home, rel)); err != nil {
			t.Errorf("%s was deleted", rel)
		}
	}
}
