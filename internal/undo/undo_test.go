package undo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		return "<" + err.Error() + ">"
	}
	return string(b)
}

func gone(path string) bool {
	_, err := os.Lstat(path)
	return os.IsNotExist(err)
}

func TestTurns(t *testing.T) {
	if !ValidTurn(NewTurn(time.Now())) || ValidTurn("../x") || ValidTurn("") {
		t.Fatal("a turn's name")
	}
}

// A command of her shell edits, creates and deletes: taken back, the folder is as it was.
func TestAShellCommandIsTakenBack(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "given")
	s := Open(filepath.Join(dir, "state"))
	write(t, filepath.Join(folder, "a.txt"), "the person's a")
	write(t, filepath.Join(folder, "old/b.txt"), "the person's b")
	turn := NewTurn(time.Now())
	if _, err := s.BeforeShell([]string{folder}, turn, "general", nil); err != nil {
		t.Fatal(err)
	}
	// What the command does.
	write(t, filepath.Join(folder, "a.txt"), "hers")
	os.RemoveAll(filepath.Join(folder, "old"))
	write(t, filepath.Join(folder, "new/c.txt"), "new")
	cs, err := s.AfterShell([]string{folder}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 5 {
		t.Fatalf("changes: %+v", cs)
	}
	ts, err := s.Turns()
	if err != nil || len(ts) != 1 || ts[0].ID != turn || ts[0].Thread != "general" {
		t.Fatalf("turns: %+v %v", ts, err)
	}
	back := NewTurn(time.Now())
	o, err := s.Undo(turn, back, "general", nil)
	if err != nil || len(o.Left) > 0 {
		t.Fatalf("undo: %+v %v", o, err)
	}
	if read(t, filepath.Join(folder, "a.txt")) != "the person's a" || read(t, filepath.Join(folder, "old/b.txt")) != "the person's b" ||
		!gone(filepath.Join(folder, "new")) {
		t.Fatal("the folder is not as it was")
	}
	// What was put back can be taken back too.
	if o, err := s.Undo(back, NewTurn(time.Now()), "general", nil); err != nil || len(o.Left) > 0 ||
		read(t, filepath.Join(folder, "a.txt")) != "hers" || read(t, filepath.Join(folder, "new/c.txt")) != "new" {
		t.Fatalf("undo of the undo: %+v %v", o, err)
	}
}

// What the person changed since stays theirs; what they changed before her command is not hers.
func TestThePersonsChangesStayTheirs(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "given")
	s := Open(filepath.Join(dir, "state"))
	write(t, filepath.Join(folder, "a.txt"), "1")
	write(t, filepath.Join(folder, "b.txt"), "1")
	if _, err := s.BeforeShell([]string{folder}, NewTurn(time.Now()), "general", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AfterShell([]string{folder}, nil); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(folder, "b.txt"), "the person's 2") // between two commands: theirs
	turn := NewTurn(time.Now())
	if _, err := s.BeforeShell([]string{folder}, turn, "general", nil); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(folder, "a.txt"), "hers")
	write(t, filepath.Join(folder, "b.txt"), "hers too")
	if _, err := s.AfterShell([]string{folder}, nil); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(folder, "a.txt"), "the person's 3") // after her: theirs
	o, err := s.Undo(turn, NewTurn(time.Now()), "general", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(o.Left) != 1 || !strings.Contains(o.Left[0], "a.txt: changed since") {
		t.Fatalf("left: %v", o.Left)
	}
	if read(t, filepath.Join(folder, "a.txt")) != "the person's 3" || read(t, filepath.Join(folder, "b.txt")) != "the person's 2" {
		t.Fatal("the person's changes")
	}
}

// A command whose end was never seen is recorded at the next command.
func TestACommandCutShortIsRecorded(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "given")
	s := Open(filepath.Join(dir, "state"))
	write(t, filepath.Join(folder, "a.txt"), "1")
	turn := NewTurn(time.Now())
	if _, err := s.BeforeShell([]string{folder}, turn, "general", nil); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(folder, "a.txt"), "hers")
	cs, err := s.BeforeShell([]string{folder}, NewTurn(time.Now()), "general", nil)
	if err != nil || len(cs) != 1 || cs[0].Turn != turn {
		t.Fatalf("recovered: %+v %v", cs, err)
	}
}

// Her file tools: one file kept before, the folders the call made included.
func TestAFileCallIsTakenBack(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "given")
	s := Open(filepath.Join(dir, "state"))
	write(t, filepath.Join(folder, "a.txt"), "theirs")
	turn := NewTurn(time.Now())
	edit := filepath.Join(folder, "a.txt")
	made := filepath.Join(folder, "x/y/z.txt")
	if err := s.BeforeFile("call-1", folder, edit, turn, "general"); err != nil {
		t.Fatal(err)
	}
	write(t, edit, "hers")
	if cs, err := s.AfterFile("call-1"); err != nil || len(cs) != 1 || cs[0].What() != "changed" {
		t.Fatalf("edit: %+v %v", cs, err)
	}
	if err := s.BeforeFile("call-2", folder, made, turn, "general"); err != nil {
		t.Fatal(err)
	}
	write(t, made, "new")
	if cs, err := s.AfterFile("call-2"); err != nil || len(cs) != 3 || cs[0].Path != filepath.Join(folder, "x") {
		t.Fatalf("create: %+v %v", cs, err)
	}
	// A call that failed leaves nothing.
	if err := s.BeforeFile("call-3", folder, edit, turn, "general"); err != nil {
		t.Fatal(err)
	}
	if cs, err := s.AfterFile("call-3"); err != nil || len(cs) != 0 {
		t.Fatalf("nothing: %+v %v", cs, err)
	}
	if cs, err := s.AfterFile("never"); err != nil || cs != nil {
		t.Fatal("a call never seen")
	}
	o, err := s.Undo(turn, NewTurn(time.Now()), "general", nil)
	if err != nil || len(o.Left) > 0 || len(o.Back) != 4 {
		t.Fatalf("undo: %+v %v", o, err)
	}
	if read(t, edit) != "theirs" || !gone(filepath.Join(folder, "x")) {
		t.Fatal("not as it was")
	}
}

// A file deleted by her comes back with its mode.
func TestADeletedFileComesBack(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "given")
	s := Open(filepath.Join(dir, "state"))
	path := filepath.Join(folder, "run.sh")
	write(t, path, "#!/bin/sh\n")
	os.Chmod(path, 0o750)
	os.Symlink("run.sh", filepath.Join(folder, "link"))
	turn := NewTurn(time.Now())
	s.BeforeShell([]string{folder}, turn, "general", nil)
	os.Remove(path)
	os.Remove(filepath.Join(folder, "link"))
	s.AfterShell([]string{folder}, nil)
	if _, err := s.Undo(turn, NewTurn(time.Now()), "general", nil); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o750 || read(t, path) != "#!/bin/sh\n" {
		t.Fatalf("mode: %v %v", info, err)
	}
	if target, err := os.Readlink(filepath.Join(folder, "link")); err != nil || target != "run.sh" {
		t.Fatal("the link")
	}
}

// What may not be written now is left, and said.
func TestUndoWritesOnlyWhereItMay(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "given")
	s := Open(filepath.Join(dir, "state"))
	write(t, filepath.Join(folder, "a.txt"), "1")
	turn := NewTurn(time.Now())
	s.BeforeShell([]string{folder}, turn, "general", nil)
	write(t, filepath.Join(folder, "a.txt"), "2")
	s.AfterShell([]string{folder}, nil)
	o, err := s.Undo(turn, NewTurn(time.Now()), "general", func(string) bool { return false })
	if err != nil || len(o.Left) != 1 || read(t, filepath.Join(folder, "a.txt")) != "2" {
		t.Fatalf("%+v %v", o, err)
	}
	if _, err := s.Undo("20270101-000000-abcdef", NewTurn(time.Now()), "general", nil); err == nil {
		t.Fatal("a turn with nothing kept")
	}
}

// Too big a folder is said, and left out of the shell; the paths she cannot change are not copied.
func TestSizeAndSkip(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "given")
	write(t, filepath.Join(folder, "a.txt"), "1")
	write(t, filepath.Join(folder, ".env"), "SECRET=1")
	if err := Fits(folder, nil); err != nil {
		t.Fatal(err)
	}
	big, _ := os.Create(filepath.Join(folder, "big"))
	big.Truncate(MaxFolder + 1)
	big.Close()
	if err := Fits(folder, nil); err != ErrTooBig {
		t.Fatalf("fits: %v", err)
	}
	skip := func(p string) bool { return filepath.Base(p) == ".env" || filepath.Base(p) == "big" }
	if err := Fits(folder, skip); err != nil {
		t.Fatal(err)
	}
	s := Open(filepath.Join(dir, "state"))
	if _, err := s.BeforeShell([]string{folder}, NewTurn(time.Now()), "general", nil); err == nil {
		t.Fatal("a folder too big is copied")
	}
	if _, err := s.BeforeShell([]string{folder}, NewTurn(time.Now()), "general", skip); err != nil {
		t.Fatal(err)
	}
	m, _ := s.loadManifest(folder)
	if _, ok := m.Files[".env"]; ok || len(m.Files) != 1 {
		t.Fatalf("copied: %v", m.Files)
	}
}

// Thirty days after, a turn and the copies only it kept are gone.
func TestOldTurnsAreForgotten(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "given")
	s := Open(filepath.Join(dir, "state"))
	now := time.Now()
	s.now = func() time.Time { return now }
	write(t, filepath.Join(folder, "a.txt"), "old")
	turn := NewTurn(now)
	s.BeforeShell([]string{folder}, turn, "general", nil)
	write(t, filepath.Join(folder, "a.txt"), "new")
	s.AfterShell([]string{folder}, nil)
	tt, _ := s.Load(turn)
	old := s.object(tt.Changes[0].Before.Sum)
	if gone(old) {
		t.Fatal("no copy")
	}
	now = now.Add(Keep + time.Hour)
	if ts, _ := s.Turns(); len(ts) != 0 {
		t.Fatal("an old turn is listed")
	}
	if err := s.Forget([]string{folder}); err != nil {
		t.Fatal(err)
	}
	unlock, _ := s.lock()
	s.prune()
	unlock()
	if !gone(s.turnPath(turn)) || !gone(old) {
		t.Fatal("not forgotten")
	}
	if gone(s.object(tt.Changes[0].After.Sum)) {
		t.Fatal("the last look's copy is gone")
	}
}
