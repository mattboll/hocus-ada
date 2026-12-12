package anticheat

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The engine: the Go sources, the embedded prompts (under internal/) and what Claude Code loads.
var engine = []string{"cmd", "internal", "doors"}

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found")
		}
		dir = parent
	}
}

// words reads the forbidden words from outside the repository; without them the test is skipped,
// with a notice.
func words(t *testing.T) []string {
	t.Helper()
	path := os.Getenv(Env)
	if path == "" {
		t.Skipf("the forbidden words are kept outside the repository: set %s to their file to check the engine", Env)
	}
	if !filepath.IsAbs(path) {
		t.Fatalf("%s: an absolute path, outside the repository", Env)
	}
	if rel, err := filepath.Rel(repoRoot(t), path); err == nil && !strings.HasPrefix(rel, "..") {
		t.Fatalf("%s is inside the repository, which would publish it", Env)
	}
	w, err := Words(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(w) < 36 {
		t.Fatalf("the word list has %d words: words are added, never removed", len(w))
	}
	return w
}

func TestEngineHasNothingSpecific(t *testing.T) {
	faults, err := Scan(repoRoot(t), engine, words(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range faults {
		t.Error("the engine holds something specific to someone: " + f)
	}
}

// The repository is public: nothing it tracks holds a word either, the docs and their examples
// included (#94). The license names its author.
func TestTheRepositoryHasNothingSpecific(t *testing.T) {
	w := words(t)
	root := repoRoot(t)
	out, err := exec.Command("git", "-C", root, "ls-files").Output()
	if err != nil {
		t.Skipf("git ls-files: %v", err)
	}
	var files []string
	for _, f := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if f != "" && f != "LICENSE" {
			files = append(files, f)
		}
	}
	faults, err := Scan(root, files, w)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range faults {
		t.Error("the repository holds something specific to someone: " + f)
	}
}

// A test of the test, on words of its own: a forbidden word inserted in a source file is found,
// and named by its place in the list only; a word inside a longer one is not.
func TestScanFindsAnInsertedWord(t *testing.T) {
	w := []string{"heron", "zebrafish"}
	root := t.TempDir()
	src := filepath.Join(root, "internal", "x")
	if err := os.MkdirAll(src, 0o700); err != nil {
		t.Fatal(err)
	}
	clean := "package x\n// a word inside another: x" + w[0] + "x, " + w[0] + "-y\n"
	if err := os.WriteFile(filepath.Join(src, "x.go"), []byte(clean), 0o600); err != nil {
		t.Fatal(err)
	}
	faults, err := Scan(root, engine, w)
	if err != nil {
		t.Fatal(err)
	}
	if len(faults) != 0 {
		t.Fatalf("words inside longer words were reported: %v", faults)
	}
	dirty := clean + "var s = \"(" + strings.ToUpper(w[0][:1]) + w[0][1:] + ")\"\n"
	if err := os.WriteFile(filepath.Join(src, "x.go"), []byte(dirty), 0o600); err != nil {
		t.Fatal(err)
	}
	faults, err = Scan(root, engine, w)
	if err != nil {
		t.Fatal(err)
	}
	if len(faults) != 1 || faults[0] != filepath.Join("internal", "x", "x.go")+":3: word 1 of the list" {
		t.Fatalf("the inserted word was not found exactly once: %v", faults)
	}
}
