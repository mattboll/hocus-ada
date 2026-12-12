package home

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFolders(t *testing.T) {
	user := t.TempDir()
	t.Setenv("HOME", user)
	p := Paths{Home: filepath.Join(user, "assistant"), DoorConfig: filepath.Join(user, ".config", "assistant"),
		State: filepath.Join(user, ".local", "state", "assistant", "id"), Outside: filepath.Join(user, ".local", "share", "assistant", "outside", "id")}
	os.MkdirAll(p.Home, 0o700)
	os.MkdirAll(p.DoorConfig, 0o700)
	for _, d := range []string{"Documents/taxes", "Pictures", ".ssh", ".local/share/assistant", "work/.claude"} {
		os.MkdirAll(filepath.Join(user, d), 0o700)
	}
	os.MkdirAll(filepath.Join(user, ".claude"), 0o700)
	os.Symlink(filepath.Join(user, ".ssh"), filepath.Join(user, "Documents", "keys"))
	got, err := Config{Files: []string{"~/Documents/taxes", filepath.Join(user, "Pictures"), "~/Music"}}.Folders(p)
	if err != nil || len(got) != 2 || got[0] != filepath.Join(user, "Documents", "taxes") || got[1] != filepath.Join(user, "Pictures") {
		t.Fatalf("%v %v", got, err)
	}
	for _, bad := range []string{"~", "~/assistant", "~/assistant/memory", "~/.config", "~/.ssh", "~/Documents/keys", "~/.local/share",
		"~/.local/share/assistant/outside", "/", "Documents"} {
		if _, err := (Config{Files: []string{bad}}).Folders(p); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
	c := Defaults()
	c.Files = []string{"Documents"}
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "absolute") {
		t.Errorf("validate: %v", err)
	}
}
