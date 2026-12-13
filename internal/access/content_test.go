package access

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// token is a fake GitHub token, made here so that no file of the repository holds one.
func token() string { return "gh" + "p_" + strings.Repeat("a1", 18) }

// key is a fake private key's header.
func key() string { return "-----BEGIN " + "OPENSSH PRIVATE KEY-----\nabc\n" }

// write puts text in the file at path in dir.
func write(t *testing.T, dir, path, text string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestHoldsPatterns(t *testing.T) {
	dir := tree(t)
	held := map[string]string{
		"github.txt": "token = " + token(), "key.txt": key(), "gitlab.txt": "glpat" + "-" + strings.Repeat("x", 20),
		"slack.txt": "xox" + "b-1234567890-abc", "aws.txt": "AKIA" + strings.Repeat("Z", 16), "anthropic.txt": "sk" + "-ant-" + strings.Repeat("k", 24),
		"google.txt": "AIza" + strings.Repeat("g", 35), "stripe.txt": "sk" + "_live_" + strings.Repeat("s", 24),
	}
	clean := map[string]string{
		"notes.md": "the ghp_ prefix, a short ghp_abc, and the header -----BEGIN … PRIVATE KEY-----",
		"code.go":  "var holds = `-----BEGIN ([A-Z0-9]+ )*PRIVATE KEY-----`",
	}
	for f, text := range held {
		write(t, dir, f, text)
	}
	for f, text := range clean {
		write(t, dir, f, text)
	}
	f := FindIn(dir)
	if f.Missing || f.Stopped {
		t.Fatalf("ripgrep: %+v", f)
	}
	var want []string
	for name := range held {
		want = append(want, name)
	}
	slices.Sort(want)
	if !slices.Equal(f.Files[dir], want) {
		t.Errorf("found %v, want %v", f.Files[dir], want)
	}
}

// What ripgrep reads: the files git ignores and the hidden ones too; not the binaries, nor the
// folders the engine skips.
func TestFindIn(t *testing.T) {
	dir, other := tree(t), tree(t)
	write(t, dir, ".gitignore", "ignored.txt\n")
	write(t, dir, "ignored.txt", token())
	write(t, dir, ".hidden/notes.txt", token())
	write(t, dir, "a file.txt", "x "+token()+" y")
	write(t, dir, "clean.txt", "nothing here")
	write(t, dir, "blob.bin", "bin\x00"+token())
	write(t, dir, "node_modules/x/readme.txt", token())
	write(t, dir, "sub/.git/config", token())
	write(t, other, "notes.txt", key())
	f := FindIn(dir, other)
	if f.Missing || f.Stopped {
		t.Fatalf("ripgrep: %+v", f)
	}
	if want := []string{".hidden/notes.txt", "a file.txt", "ignored.txt"}; !slices.Equal(f.Files[dir], want) {
		t.Errorf("found %v, want %v", f.Files[dir], want)
	}
	if !slices.Equal(f.Files[other], []string{"notes.txt"}) {
		t.Errorf("in the other folder: %v", f.Files[other])
	}
	if !HoldsSecret(filepath.Join(dir, "ignored.txt")) || HoldsSecret(filepath.Join(dir, "clean.txt")) || HoldsSecret(dir) {
		t.Error("holds a secret, one file")
	}
}

// A file that holds a secret is left out like one whose name looks like a secret: listed, denied by
// its path, refused when she reads it, unless given back; one written after the look is refused.
func TestAFileThatHoldsASecret(t *testing.T) {
	dir := tree(t, "notes.md")
	write(t, dir, "bids/notes.txt", "key: "+token())
	write(t, dir, ".env", token())
	s := Scan(dir)
	if !slices.Equal(s.Secrets, []string{".env"}) || !slices.Equal(s.Held, []string{"bids/notes.txt"}) || s.Missing || s.Stopped {
		t.Fatalf("scan: %+v", s)
	}
	if byName, byContent := s.Left(nil); !slices.Equal(byName, []string{".env"}) || !slices.Equal(byContent, []string{"bids/notes.txt"}) {
		t.Errorf("left: %v %v", byName, byContent)
	}
	gs, f := Look([]Given{{Path: dir}})
	g := gs[0]
	if f.Missing || !slices.Equal(g.Held, []string{".env", "bids/notes.txt"}) {
		t.Fatalf("look: %+v %+v", g, f)
	}
	if d := g.Denies(); !slices.Contains(d, "Read(/"+dir+"/bids/notes.txt)") || !slices.Contains(d, "Read(/"+dir+"/**/.env)") {
		t.Errorf("denies: %v", d)
	}
	if !g.LeftOut(filepath.Join(dir, "bids/notes.txt")) || g.LeftOut(filepath.Join(dir, "notes.md")) {
		t.Error("left out")
	}
	// Written after the look: read when she reads it.
	write(t, dir, "later.txt", key())
	if !g.LeftOut(filepath.Join(dir, "later.txt")) {
		t.Error("a file written after the look is not left out")
	}
	// Given back.
	g.Include = []string{"bids/notes.txt"}
	if g.LeftOut(filepath.Join(dir, "bids/notes.txt")) || slices.Contains(g.Denies(), "Read(/"+dir+"/bids/notes.txt)") {
		t.Error("a file given back is still left out")
	}
	if _, byContent := s.Left(g.Include); len(byContent) != 0 {
		t.Errorf("left, given back: %v", byContent)
	}
}

// Without ripgrep nothing passes silently: the look says it read nothing. Past the deadline, it
// says it stopped.
func TestWithoutRipgrepOrTime(t *testing.T) {
	dir := tree(t)
	write(t, dir, "notes.txt", token())
	old := Ripgrep
	Ripgrep = "no-such-ripgrep"
	s, f := Scan(dir), FindIn(dir)
	held := HoldsSecret(filepath.Join(dir, "notes.txt"))
	Ripgrep = old
	if !s.Missing || len(s.Held) != 0 || !f.Missing || held {
		t.Errorf("without ripgrep: %+v %+v %v", s, f, held)
	}
	oldDeadline := ContentDeadline
	ContentDeadline = time.Nanosecond
	f = FindIn(dir)
	ContentDeadline = oldDeadline
	if !f.Stopped || f.Missing {
		t.Errorf("past the deadline: %+v", f)
	}
}
