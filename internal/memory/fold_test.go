package memory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFoldOutside(t *testing.T) {
	home := t.TempDir()
	if n, err := FoldOutside(home, time.Now()); n != 0 || err != nil {
		t.Fatalf("nothing to fold: %d %v", n, err)
	}
	write := func(rel, text string) {
		os.MkdirAll(filepath.Dir(filepath.Join(home, rel)), 0o700)
		os.WriteFile(filepath.Join(home, rel), []byte(text), 0o600)
	}
	write("memory/notes/people/sam.md", "# Sam\n\n- Plays the cello.\n")
	write("memory/outside/notes/people/sam.md", "- The school mail says the show is on Friday.\n")
	write("memory/outside/supplier.md", "# Supplier\n\n- The order ships on 14 March.\n")
	n, err := FoldOutside(home, time.Date(2027, 1, 2, 9, 0, 0, 0, time.Local))
	if n != 2 || err != nil {
		t.Fatalf("%d %v", n, err)
	}
	sam, _ := os.ReadFile(filepath.Join(home, "memory/notes/people/sam.md"))
	if !strings.Contains(string(sam), "- Plays the cello.") || !strings.Contains(string(sam), "## From memory/outside/ (folded in on 2027-01-02)\n\n- The school mail says the show is on Friday.") {
		t.Errorf("merged note:\n%s", sam)
	}
	if b, err := os.ReadFile(filepath.Join(home, "memory/supplier.md")); err != nil || !strings.Contains(string(b), "14 March") {
		t.Errorf("moved note: %q %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(home, OutsideDir)); !os.IsNotExist(err) {
		t.Errorf("memory/outside/ is still there: %v", err)
	}
}
