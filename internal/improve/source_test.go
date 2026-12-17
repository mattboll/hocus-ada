package improve

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/fakeclaude"
)

// repository makes a git repository holding one file, tagged v1.2.3, then changed on its branch.
func repository(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := filepath.Join(t.TempDir(), "engine")
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.org", "-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	os.MkdirAll(filepath.Join(dir, "internal", "run"), 0o700)
	git("init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "internal", "run", "run.go"), []byte("package run // released\n"), 0o600)
	git("add", "-A")
	git("commit", "-q", "-m", "one")
	git("tag", "v1.2.3")
	os.WriteFile(filepath.Join(dir, "internal", "run", "run.go"), []byte("package run // next\n"), 0o600)
	git("commit", "-q", "-am", "two")
	return dir
}

func read(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "internal", "run", "run.go"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestTheCodeIsFetchedAtTheInstalledVersion(t *testing.T) {
	repo := repository(t)
	dir := filepath.Join(t.TempDir(), "data", "source")
	src := fetchSource(context.Background(), repo, dir, "1.2.3")
	if src.Dir != dir || src.Ref != "v1.2.3" || !strings.Contains(read(t, dir), "released") {
		t.Fatalf("the release: %+v", src)
	}
	// Kept: the repository can be gone, the copy of that version is read.
	os.Rename(repo, repo+".gone")
	if src := fetchSource(context.Background(), repo, dir, "1.2.3"); src.Dir != dir {
		t.Errorf("fetched again: %+v", src)
	}
	// Another version that cannot be fetched: said, and no other version's code is read as it.
	if src := fetchSource(context.Background(), repo, dir, "1.2.4"); src.Dir != "" || src.Why == "" {
		t.Errorf("a version that is not there: %+v", src)
	}
	os.Rename(repo+".gone", repo)
	// A build that is not a release reads the default branch, fetched again after a day.
	src = fetchSource(context.Background(), repo, dir, "dev")
	if src.Dir != dir || src.Ref != "the default branch" || !strings.Contains(read(t, dir), "next") {
		t.Fatalf("the default branch: %+v", src)
	}
	old := time.Now().Add(-2 * sourceAge)
	os.Chtimes(filepath.Join(dir, ".git", "assistant-ref"), old, old)
	os.Rename(repo, repo+".gone")
	if src := fetchSource(context.Background(), repo, dir, "dev"); src.Dir != dir || src.Why == "" {
		t.Errorf("a failed fetch of the default branch does not leave the last copy: %+v", src)
	}
	if !strings.Contains(src.view(repo), dir) || !strings.Contains(Source{Why: "no network"}.view(repo), "could not be fetched this time (no network)") {
		t.Error("what she is told")
	}
}

func TestImprovingReadsTheCodeInItsFolder(t *testing.T) {
	im, f, _ := setup(t, fakeclaude.Script{Result: "Nothing.\n```form\n{\"proposals\": 0}\n```"})
	im.Repository, im.Version = repository(t), "1.2.3"
	if _, err := im.Run(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	calls := f.Calls(t)
	if len(calls) != 1 {
		t.Fatalf("%d runs", len(calls))
	}
	c := calls[0]
	src := im.Paths.Source
	if c.Dir != src || !strings.Contains(read(t, src), "released") {
		t.Errorf("the run works in %s, not in the code (%s)", c.Dir, src)
	}
	if tools, _ := c.Flag("--tools"); tools != "WebSearch,WebFetch,Read,Grep,Glob" {
		t.Errorf("tools: %q", tools)
	}
	for _, want := range []string{`"Read(/` + src + `/**)"`, `"Read(/` + im.Paths.Home + `/**)"`, `"Read(/` + im.Paths.State + `/**)"`} {
		if !strings.Contains(c.Settings, want) {
			t.Errorf("the settings lack %s:\n%s", want, c.Settings)
		}
	}
	// Her folder and the state are denied, not allowed.
	allow, deny, _ := strings.Cut(c.Settings, `"deny"`)
	if strings.Contains(allow, im.Paths.Home+"/**") || !strings.Contains(deny, im.Paths.Home+"/**") {
		t.Errorf("her folder is not denied:\n%s", c.Settings)
	}
	if !strings.Contains(c.Stdin, "v1.2.3") || !strings.Contains(c.Stdin, "is in the folder you work in, "+src) {
		t.Errorf("the task does not say where the code is")
	}
	// Without the code: the web only, as before.
	im.Repository, im.Version = filepath.Join(t.TempDir(), "none"), "9.9.9"
	if _, err := im.Run(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	c = f.Calls(t)[1]
	if tools, _ := c.Flag("--tools"); tools != "WebSearch,WebFetch" || c.Dir == src || !strings.Contains(c.Stdin, "could not be fetched this time") {
		t.Errorf("without the code: tools %q, in %s", tools, c.Dir)
	}
}
