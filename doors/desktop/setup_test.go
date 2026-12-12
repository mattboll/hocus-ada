package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The package's desktop entry is Setup's, with the program and the icon by name: a person's own
// entry, of the same name, replaces it rather than adding a second window at login.
func TestThePackagesEntryIsSetups(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "packaging", "assistant-desktop.desktop"))
	if err != nil {
		t.Fatal(err)
	}
	if want := Entry("assistant-door-desktop", "assistant-desktop"); string(b) != want {
		t.Errorf("packaging/assistant-desktop.desktop:\n%s\nwant:\n%s", b, want)
	}
	if got := Entry("/home/a b/bin/door", "/x/icon.svg"); !strings.Contains(got, "Exec=\"/home/a b/bin/door\"\n") {
		t.Errorf("not quoted: %s", got)
	}
}

func TestSetupLeavesThePackagesWindowAlone(t *testing.T) {
	defer func(e, b string) { SystemEntry, SystemBin = e, b }(SystemEntry, SystemBin)
	base := t.TempDir()
	t.Setenv("XDG_DATA_HOME", filepath.Join(base, "data"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(base, "config"))
	SystemBin = filepath.Join(base, "usr", "bin")
	SystemEntry = filepath.Join(base, "assistant-desktop.desktop")
	os.WriteFile(SystemEntry, []byte(Entry("assistant-door-desktop", "assistant-desktop")), 0o644)
	launcher := filepath.Join(base, "data", "applications", "assistant-desktop.desktop")
	autostart := filepath.Join(base, "config", "autostart", "assistant-desktop.desktop")
	// The package's program: nothing of the person's.
	if err := Setup(filepath.Join(SystemBin, "assistant-door-desktop"), []byte("<svg/>")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{launcher, autostart} {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("%s written", p)
		}
	}
	// A program built by hand: its own entries, by its path.
	own := filepath.Join(base, "go", "bin", "assistant-door-desktop")
	if err := Setup(own, []byte("<svg/>")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{launcher, autostart} {
		if b, err := os.ReadFile(p); err != nil || !strings.Contains(string(b), "Exec="+own+"\n") {
			t.Errorf("%s: %s %v", p, b, err)
		}
	}
}
