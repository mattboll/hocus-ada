package access

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/project"
)

func TestSecret(t *testing.T) {
	for _, n := range []string{".env", ".env.local", "deploy.pem", "id_rsa", "id_ed25519.pub", "store.jks", "export.sql", "base.sql.gz", "prod.tfstate"} {
		if !Secret(n) {
			t.Errorf("%s does not look like a secret", n)
		}
	}
	for _, n := range []string{"main.go", "README.md", "environment.md", "keys.txt", "sql.md"} {
		if Secret(n) {
			t.Errorf("%s looks like a secret", n)
		}
	}
}

func TestParse(t *testing.T) {
	a, err := Parse([]byte(`{"folders": {"~/docs": {}, "/srv/work": {"include": ["conf/.env"]}}}`))
	if err != nil || len(a.Folders) != 2 || a.Folders["/srv/work"].Include[0] != "conf/.env" {
		t.Fatalf("%+v %v", a, err)
	}
	if b, err := Parse([]byte(a.Text())); err != nil || len(b.Folders) != 2 {
		t.Errorf("again: %+v %v", b, err)
	}
	for _, bad := range []string{`{"folders": {"docs": {}}}`, `{"folders": {"/a/../b": {}}}`, `{"folders": {"/a": {"include": ["../x/.env"]}}}`,
		`{"folders": {"/a": {"include": ["notes.md"]}}}`, `{"folders": {"/a": {"include": ["/abs/.env"]}}}`, `{"other": 1}`} {
		if _, err := Parse([]byte(bad)); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}

// tree makes a folder holding files at the given paths.
func tree(t *testing.T, files ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, f := range files {
		p := filepath.Join(dir, filepath.FromSlash(f))
		os.MkdirAll(filepath.Dir(p), 0o700)
		os.WriteFile(p, []byte("x"), 0o600)
	}
	real, _ := filepath.EvalSymlinks(dir)
	return real
}

func TestWhatAFolderLeavesOut(t *testing.T) {
	dir := tree(t, "notes.md", ".env", "app/conf/.env", "keys/deploy.pem", "app/.git/HEAD", "app/node_modules/x/.env", "data/export.sql")
	s := Scan(dir)
	if s.Files != 5 || s.Repos != 1 || !slices.Equal(s.Secrets, []string{".env", "app/conf/.env", "data/export.sql", "keys/deploy.pem"}) {
		t.Errorf("scan: %+v", s)
	}
	g := Given{Path: dir}
	if !g.LeftOut(filepath.Join(dir, "app/conf/.env")) || g.LeftOut(filepath.Join(dir, "notes.md")) || g.LeftOut("/elsewhere/.env") {
		t.Error("left out")
	}
	d := g.Denies()
	if !slices.Contains(d, "Read(/"+dir+"/**/.env)") || !slices.Contains(d, "Read(/"+dir+"/**/*.pem)") {
		t.Errorf("denies: %v", d)
	}
	// A file given back: the others of its kind are denied one by one, it is not.
	g.Include = []string{"app/conf/.env"}
	d = g.Denies()
	if slices.Contains(d, "Read(/"+dir+"/**/.env)") || slices.Contains(d, "Read(/"+dir+"/app/conf/.env)") ||
		!slices.Contains(d, "Read(/"+dir+"/.env)") || !slices.Contains(d, "Read(/"+dir+"/**/*.pem)") {
		t.Errorf("denies with a file given back: %v", d)
	}
	if g.LeftOut(filepath.Join(dir, "app/conf/.env")) || !g.LeftOut(filepath.Join(dir, ".env")) {
		t.Error("a file given back is still left out")
	}
}

func TestOf(t *testing.T) {
	user := t.TempDir()
	t.Setenv("HOME", user)
	p := home.Paths{Home: filepath.Join(user, "assistant"), DoorConfig: filepath.Join(user, ".config", "assistant"),
		State: filepath.Join(user, ".local", "state", "assistant", "id"), Outside: filepath.Join(user, ".local", "share", "assistant", "outside", "id")}
	for _, d := range []string{"assistant/settings", "docs", "work", ".ssh"} {
		os.MkdirAll(filepath.Join(user, d), 0o700)
	}
	a := Access{}.With("~/work", Folder{}).With("~/.ssh", Folder{}).With("~/gone", Folder{})
	os.WriteFile(filepath.Join(p.Home, File), []byte(a.Text()), 0o600)
	// A project's folder: she reads it too (#108).
	os.MkdirAll(filepath.Join(user, "code", ".git"), 0o700)
	ps := project.Projects{"app": {Path: filepath.Join(user, "code"), Branch: "main", MaxTurns: 5, Minutes: 5, Budget: 1}}
	os.WriteFile(filepath.Join(p.Home, project.File), []byte(ps.Text()), 0o600)
	c := home.Config{Files: []string{"~/docs", "~/work"}}
	given, refused, err := Of(p, c)
	if err != nil || len(given) != 3 || given[2].Project != "app" || !given[0].Legacy || given[0].As != "~/docs" || given[1].Path != filepath.Join(user, "work") {
		t.Fatalf("given %+v %v", given, err)
	}
	if len(refused) != 1 || refused[0].As != "~/.ssh" || !strings.Contains(refused[0].Why, "never reads") {
		t.Errorf("refused %+v", refused)
	}
}
