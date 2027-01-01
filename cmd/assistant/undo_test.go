package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/access"
	"github.com/mattboll/hocus-ada/internal/journal"
	"github.com/mattboll/hocus-ada/internal/mark"
	"github.com/mattboll/hocus-ada/internal/thread"
	"github.com/mattboll/hocus-ada/internal/undo"
)

// giveForWriting gives her a folder for writing, as a click on its card would.
func giveForWriting(t *testing.T, home, folder string) {
	t.Helper()
	a := access.Access{Folders: map[string]access.Folder{folder: {Write: true}}}
	os.MkdirAll(filepath.Join(home, "settings"), 0o700)
	if err := os.WriteFile(filepath.Join(home, access.File), []byte(a.Text()), 0o600); err != nil {
		t.Fatal(err)
	}
}

// What her shell and her file tools change in a folder given for writing is kept before, recorded
// after, in the outside journal, and put back by assistant undo (#22).
func TestHerChangesAreTakenBack(t *testing.T) {
	dir, p, c := answerFolder(t)
	given := t.TempDir()
	given, _ = filepath.EvalSymlinks(given)
	os.WriteFile(filepath.Join(given, "edited.txt"), []byte("the person's\n"), 0o644)
	os.WriteFile(filepath.Join(given, "deleted.txt"), []byte("kept\n"), 0o644)
	os.WriteFile(filepath.Join(given, ".env"), []byte("TOKEN=1\n"), 0o600)
	giveForWriting(t, p.Home, given)

	defer func() { stdin = os.Stdin }()
	store := thread.OpenStore(p.State)
	sess, _, _ := store.OperatorSession("general", time.Now(), t.TempDir())
	turn := undo.NewTurn(time.Now())
	if err := undoStore(p).SetShell(turn, []string{given}); err != nil {
		t.Fatal(err)
	}
	callJSON := func(tool, id string, input map[string]any) string {
		b, _ := json.Marshal(map[string]any{"tool_name": tool, "tool_use_id": id, "tool_input": input})
		return string(b)
	}
	before := func(in string) (int, string) {
		stdin = strings.NewReader(in)
		code, _, e := call("hook-mark", dir, "operator", "general", sess.ID, turn)
		return code, e
	}
	after := func(in string) {
		t.Helper()
		stdin = strings.NewReader(in)
		if code, _, e := call("hook-after", dir, "general", sess.ID, turn); code != 0 {
			t.Fatalf("after: %d %s", code, e)
		}
	}

	// Her shell: a command that edits, creates and deletes.
	sh := callJSON("Bash", "toolu_1", map[string]any{"command": "work"})
	if code, e := before(sh); code != 0 {
		t.Fatalf("before the command: %d %s", code, e)
	}
	os.WriteFile(filepath.Join(given, "edited.txt"), []byte("hers\n"), 0o644)
	os.Remove(filepath.Join(given, "deleted.txt"))
	os.MkdirAll(filepath.Join(given, "made"), 0o755)
	os.WriteFile(filepath.Join(given, "made/new.txt"), []byte("new\n"), 0o644)
	after(sh)

	// Her file tool: the engine keeps the file before the call (the call itself is hers to make
	// from #23), and records it after.
	wr := callJSON("Write", "toolu_2", map[string]any{"file_path": filepath.Join(given, "written.txt"), "content": "w"})
	wc, _ := mark.ParseCall([]byte(wr))
	if why := undoBefore(p, c, "general", turn, wc); why != "" {
		t.Fatal(why)
	}
	os.WriteFile(filepath.Join(given, "written.txt"), []byte("w"), 0o644)
	after(wr)

	// A call with no turn to keep its copy under does not run.
	if why := undoBefore(p, c, "general", "", wc); why == "" {
		t.Error("a write with no turn")
	}

	// Listed, in the outside journal, put back.
	code, out, _ := call("undo", dir)
	if code != 0 || !strings.Contains(out, turn) || !strings.Contains(out, "deleted "+filepath.Join(given, "deleted.txt")) ||
		!strings.Contains(out, "created "+filepath.Join(given, "written.txt")) || strings.Contains(out, ".env") {
		t.Fatalf("list: %d %s", code, out)
	}
	es, _ := journal.OpenOutside(p).ForPerson(time.Time{})
	var j strings.Builder
	for _, e := range es {
		j.WriteString(e.Who + ": " + e.Text + "\n")
	}
	if !strings.Contains(j.String(), turn+" changed "+filepath.Join(given, "edited.txt")) {
		t.Errorf("outside journal: %s", j.String())
	}
	code, out, _ = call("undo", turn, dir)
	if code != 0 || strings.Contains(out, "Left") {
		t.Fatalf("undo: %d %s", code, out)
	}
	for name, want := range map[string]string{"edited.txt": "the person's\n", "deleted.txt": "kept\n", ".env": "TOKEN=1\n"} {
		if b, _ := os.ReadFile(filepath.Join(given, name)); string(b) != want {
			t.Errorf("%s: %q", name, b)
		}
	}
	for _, name := range []string{"made", "written.txt"} {
		if _, err := os.Lstat(filepath.Join(given, name)); !os.IsNotExist(err) {
			t.Errorf("%s is still there", name)
		}
	}
	// Her own tool says the same.
	if text, err := undoList(p, 20); err != nil || !strings.Contains(text, turn) {
		t.Errorf("her list: %q %v", text, err)
	}
	// A folder no longer given for writing is not written by undo.
	os.Remove(filepath.Join(p.Home, access.File))
	ts, _ := undoStore(p).Turns()
	text, err := undoTurn(p, c, ts[0].ID, "general")
	if err != nil || !strings.Contains(text, "not in a folder given for writing now") {
		t.Errorf("not given: %q %v", text, err)
	}
}

// A folder given for writing that grew too big during a turn: her shell is refused, said why.
func TestAFolderTooBigRefusesTheShell(t *testing.T) {
	dir, p, _ := answerFolder(t)
	given := t.TempDir()
	big, _ := os.Create(filepath.Join(given, "big"))
	big.Truncate(undo.MaxFolder + 1)
	big.Close()
	giveForWriting(t, p.Home, given)
	defer func() { stdin = os.Stdin }()
	sess, _, _ := thread.OpenStore(p.State).OperatorSession("general", time.Now(), t.TempDir())
	turn := undo.NewTurn(time.Now())
	undoStore(p).SetShell(turn, []string{given})
	stdin = strings.NewReader(`{"tool_name": "Bash", "tool_use_id": "toolu_1", "tool_input": {"command": "ls"}}`)
	if code, _, e := call("hook-mark", dir, "operator", "general", sess.ID, turn); code != 2 || !strings.Contains(e, "too big") {
		t.Fatalf("%d %s", code, e)
	}
	// A turn whose shell writes no folder given for writing is not slowed.
	stdin = strings.NewReader(`{"tool_name": "Bash", "tool_use_id": "toolu_2", "tool_input": {"command": "ls"}}`)
	if code, _, e := call("hook-mark", dir, "operator", "general", sess.ID, undo.NewTurn(time.Now())); code != 0 {
		t.Fatalf("%d %s", code, e)
	}
}

// A folder given for writing is written by a clean and by a marked conversation, another never,
// and undo covers it (#23).
func TestAFolderGivenForWriting(t *testing.T) {
	dir, p, _ := answerFolder(t)
	given, _ := filepath.EvalSymlinks(t.TempDir())
	other, _ := filepath.EvalSymlinks(t.TempDir())
	giveForWriting(t, p.Home, given)
	defer func() { stdin = os.Stdin }()
	store := thread.OpenStore(p.State)
	sess, _, _ := store.OperatorSession("general", time.Now(), t.TempDir())
	turn := undo.NewTurn(time.Now())
	n := 0
	write := func(path string) (int, string) {
		n++
		b, _ := json.Marshal(map[string]any{"tool_name": "Write", "tool_use_id": "toolu_" + string(rune('a'+n)),
			"tool_input": map[string]any{"file_path": path, "content": "x"}})
		stdin = strings.NewReader(string(b))
		code, _, e := call("hook-mark", dir, "operator", "general", sess.ID, turn)
		if code == 0 {
			os.WriteFile(path, []byte("x"), 0o644)
			stdin = strings.NewReader(string(b))
			call("hook-after", dir, "general", sess.ID, turn)
		}
		return code, e
	}
	if code, e := write(filepath.Join(given, "clean.md")); code != 0 {
		t.Fatalf("clean: %d %s", code, e)
	}
	if code, _ := write(filepath.Join(other, "x.md")); code != 2 {
		t.Fatal("another folder written")
	}
	store.Touch("general", sess.ID, time.Now())
	if code, e := write(filepath.Join(given, "marked.md")); code != 0 {
		t.Fatalf("marked: %d %s", code, e)
	}
	if code, _ := write(filepath.Join(p.Home, "memory", "notes.md")); code != 2 {
		t.Fatal("a marked conversation wrote her memory")
	}
	if code, _ := write(filepath.Join(given, ".env")); code != 2 {
		t.Fatal("a file that looks like a secret written")
	}
	code, out, _ := call("undo", turn, dir)
	if code != 0 || !strings.Contains(out, filepath.Join(given, "clean.md")) || !strings.Contains(out, filepath.Join(given, "marked.md")) {
		t.Fatalf("undo: %d %s", code, out)
	}
	for _, name := range []string{"clean.md", "marked.md"} {
		if _, err := os.Stat(filepath.Join(given, name)); !os.IsNotExist(err) {
			t.Errorf("%s is still there", name)
		}
	}
}
