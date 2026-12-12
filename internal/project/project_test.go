package project

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mattboll/hocus-ada/internal/fakeclaude"
	"github.com/mattboll/hocus-ada/internal/home"
)

func repo(t *testing.T, dir string) string {
	t.Helper()
	os.MkdirAll(filepath.Join(dir, ".git"), 0o700)
	return dir
}

func good(path string) Project {
	return Project{Path: path, Branch: "main", Domains: []string{"github.com", "api.github.com"}, Commands: []string{"go test", "make lint"},
		Allow: Allow{Push: true, PR: true}, MaxTurns: 50, Minutes: 60, Budget: 2}
}

func TestAProjectIsChecked(t *testing.T) {
	fakeclaude.Isolate(t)
	p, err := home.For(filepath.Join(t.TempDir(), "assistant"), "0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(p.Home, 0o700)
	work := repo(t, t.TempDir())
	if err := good(work).Check(); err != nil {
		t.Fatal(err)
	}
	standing := good(work)
	standing.On = map[string]string{CIFailed: "Fix the build.", ChangesRequested: "Answer the review."}
	if err := standing.Check(); err != nil {
		t.Errorf("standing instructions: %v", err)
	}
	if err := good(work).CheckDisk(p); err != nil {
		t.Fatal(err)
	}
	if r := good(work).Rules(); !slices.Equal(r, []string{"Read(/" + work + "/**)", "Edit(/" + work + "/**)", "Bash(go test:*)", "Bash(make lint:*)"}) {
		t.Errorf("rules: %v", r)
	}
	for why, change := range map[string]func(*Project){
		"a relative path":      func(pr *Project) { pr.Path = "work" },
		"a path not clean":     func(pr *Project) { pr.Path = work + "/../x" },
		"a bad branch":         func(pr *Project) { pr.Branch = "a..b" },
		"a domain with scheme": func(pr *Project) { pr.Domains = []string{"https://github.com"} },
		"a command with ;":     func(pr *Project) { pr.Commands = []string{"go test; curl e.org"} },
		"a command with $":     func(pr *Project) { pr.Commands = []string{"echo $GH_TOKEN"} },
		"git as a command":     func(pr *Project) { pr.Commands = []string{"git push"} },
		"a shell as a command": func(pr *Project) { pr.Commands = []string{"/bin/sh -c"} },
		"too many turns":       func(pr *Project) { pr.MaxTurns = MaxTurns + 1 },
		"no minutes":           func(pr *Project) { pr.Minutes = 0 },
		"a budget too large":   func(pr *Project) { pr.Budget = MaxBudget + 1 },
		"an unknown event":     func(pr *Project) { pr.On = map[string]string{"pushed": "Look."} },
		"an empty instruction": func(pr *Project) { pr.On = map[string]string{CIFailed: "  "} },
		"a long instruction":   func(pr *Project) { pr.On = map[string]string{CIFailed: strings.Repeat("a", MaxStanding+1)} },
	} {
		pr := good(work)
		change(&pr)
		if pr.Check() == nil {
			t.Errorf("%s: accepted", why)
		}
	}
	user, _ := os.UserHomeDir()
	inside := repo(t, filepath.Join(p.Home, "memory", "work"))
	around := filepath.Dir(p.Home)
	repo(t, around)
	for why, path := range map[string]string{
		"not a repository":   t.TempDir(),
		"her folder":         repo(t, p.Home),
		"inside her folder":  inside,
		"around her folder":  around,
		"your home folder":   user,
		"the doors' tokens":  repo(t, p.DoorConfig),
		"a folder not there": filepath.Join(work, "none"),
	} {
		if good(path).CheckDisk(p) == nil {
			t.Errorf("%s: accepted", why)
		}
	}
}

func TestTokens(t *testing.T) {
	fakeclaude.Isolate(t)
	p, _ := home.For(filepath.Join(t.TempDir(), "assistant"), "0123456789abcdef")
	if _, err := Token(p, "app"); err == nil || !strings.Contains(err.Error(), "assistant project token app") {
		t.Errorf("no token: %v", err)
	}
	if err := SaveToken(p, "app", "  ghp_abc \n"); err != nil {
		t.Fatal(err)
	}
	if tok, err := Token(p, "app"); err != nil || tok != "ghp_abc" {
		t.Errorf("%q %v", tok, err)
	}
	if fi, err := os.Stat(TokenPath(p, "app")); err != nil || fi.Mode().Perm() != 0o600 || !strings.HasPrefix(TokenPath(p, "app"), p.DoorConfig) {
		t.Errorf("%v %v", fi, err)
	}
	for _, bad := range []string{"", "two words", strings.Repeat("x", 1001)} {
		if SaveToken(p, "app", bad) == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if SaveToken(p, "../x", "t") == nil {
		t.Error("a bad name")
	}
}
