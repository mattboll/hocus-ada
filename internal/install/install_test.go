package install

import (
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/fakeclaude"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/run"
)

// tree lists every file and folder under dir, except .git, with each file's content and time.
func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			t.Fatal(err)
		}
		rel, _ := filepath.Rel(dir, p)
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		if d.IsDir() {
			out[rel+"/"] = ""
			return nil
		}
		b, _ := os.ReadFile(p)
		info, _ := d.Info()
		out[rel] = string(b) + "@" + info.ModTime().Format(time.RFC3339Nano)
		return nil
	})
	return out
}

func names(m map[string]string) []string {
	var n []string
	for k := range m {
		n = append(n, k)
	}
	sort.Strings(n)
	return n
}

func TestInstallLayout(t *testing.T) {
	fakeclaude.Isolate(t)
	dir := filepath.Join(t.TempDir(), "assistant")
	r, err := Install(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Created {
		t.Fatal("not created")
	}
	want := []string{
		"./", ".assistant", ".claude/", ".claude/settings.json", ".gitignore", "config.json",
		"connectors.json", "inbox/", "journal/", "mcp.json", "memory/", "memory/MAP.md", "memory/leads.md",
		"memory/lists/", "memory/notes/", "memory/notes/organizations/", "memory/notes/people/",
		"memory/notes/places/", "memory/notes/projects/", "memory/notes/things/",
		"memory/notes/topics/", "memory/notes/you.md", "memory/questions.md",
		"memory/reminders.md", "memory/skills/", "memory/sources.md", "memory/style.md",
		"memory/threads.md", "memory/to-tell.md", "registry/", "settings/",
	}
	if got := names(tree(t, dir)); !slices.Equal(got, want) {
		t.Errorf("layout:\n%v\nwant:\n%v", got, want)
	}
	info, _ := os.Stat(dir)
	if info.Mode().Perm() != 0o700 {
		t.Errorf("her folder is %v", info.Mode().Perm())
	}
	p, err := home.Open(dir)
	if err != nil || p != r.Paths {
		t.Fatalf("Open after install: %+v, %v", p, err)
	}
	if _, err := home.ReadConfig(dir); err != nil {
		t.Errorf("config.json: %v", err)
	}
	// Two repositories, one commit each; the outside journal is outside her folder.
	for _, repo := range []string{dir, p.Outside} {
		out, err := exec.Command("git", "-C", repo, "rev-list", "--count", "HEAD").Output()
		if err != nil || strings.TrimSpace(string(out)) != "1" {
			t.Errorf("%s: commits %q, %v", repo, out, err)
		}
		status, _ := exec.Command("git", "-C", repo, "status", "--porcelain").Output()
		if len(status) != 0 {
			t.Errorf("%s: uncommitted %q", repo, status)
		}
	}
	if strings.HasPrefix(p.Outside, dir+"/") {
		t.Errorf("outside journal %s inside her folder", p.Outside)
	}
	for _, d := range []string{p.Outside, p.Transcripts, p.State} {
		if info, err := os.Stat(d); err != nil || info.Mode().Perm() != 0o700 {
			t.Errorf("%s: %v", d, err)
		}
	}
}

func TestFolderSettingsStandOnTheFloor(t *testing.T) {
	fakeclaude.Isolate(t)
	dir := filepath.Join(t.TempDir(), "assistant")
	r, err := Install(dir)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, ".claude", "settings.json"))
	var s run.Settings
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"Read(/" + r.Paths.Outside + "/**)", "Edit(/" + dir + "/journal/**)", "SendMessage", "Agent"} {
		if !slices.Contains(s.Permissions.Deny, d) {
			t.Errorf("her folder's settings do not deny %s", d)
		}
	}
}

func TestInstallAgainChangesNothing(t *testing.T) {
	fakeclaude.Isolate(t)
	dir := filepath.Join(t.TempDir(), "assistant")
	first, err := Install(dir)
	if err != nil {
		t.Fatal(err)
	}
	before, outside := tree(t, dir), tree(t, first.Paths.Outside)
	head, _ := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	r, err := Install(dir)
	if err != nil || r.Created || r.Paths != first.Paths {
		t.Fatalf("again: %+v, %v", r, err)
	}
	after, _ := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	if string(head) != string(after) {
		t.Error("a commit was made")
	}
	if a, o := tree(t, dir), tree(t, first.Paths.Outside); len(a) != len(before) || len(o) != len(outside) {
		t.Error("files changed")
	} else {
		for k, v := range before {
			if a[k] != v {
				t.Errorf("%s changed", k)
			}
		}
	}
}

func TestInstallRefusesAFolderNotHers(t *testing.T) {
	fakeclaude.Isolate(t)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "thesis.md"), []byte("someone's work"), 0o600)
	if _, err := Install(dir); err == nil {
		t.Fatal("installed into a foreign folder")
	}
	if got := names(tree(t, dir)); !slices.Equal(got, []string{"./", "thesis.md"}) {
		t.Errorf("the foreign folder was changed: %v", got)
	}
	old := t.TempDir()
	os.WriteFile(filepath.Join(old, home.Marker), []byte(`{"version": 1}`), 0o600)
	if _, err := Install(old); err == nil || !strings.Contains(err.Error(), "previous engine") {
		t.Errorf("a folder of the previous engine: %v", err)
	}
}

func TestEmptyFolderIsAccepted(t *testing.T) {
	fakeclaude.Isolate(t)
	if _, err := Install(t.TempDir()); err != nil {
		t.Fatal(err)
	}
}
