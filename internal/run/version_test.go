package run

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/fakeclaude"
)

func TestCheckVersion(t *testing.T) {
	for out, want := range map[string]string{
		MinClaude + " (Claude Code)": "",
		"2.1.347 (Claude Code)\n":    "",
		"2.1.1000":                   "",
		"2.2.0":                      "",
		"3.0.0":                      "",
		"2.1.321 (Claude Code)":      "old",
		"2.1.163":                    "old",
		"2.0.999":                    "old",
		"1.9.400":                    "old",
		"Claude Code":                "unreadable",
		"":                           "unreadable",
	} {
		err := checkVersion(out)
		_, old := IsTooOld(err)
		got := ""
		switch {
		case old:
			got = "old"
		case err != nil:
			got = "unreadable"
		}
		if got != want {
			t.Errorf("%q: %v, want %q", out, err, want)
		}
	}
	if err := checkVersion("2.1.100 (Claude Code)"); err == nil || err.Error() != "Claude Code 2.1.100 is older than "+MinClaude+", the oldest version tested: run `claude update`" {
		t.Errorf("the reason: %v", err)
	}
}

func TestAnOldClaudeStartsNoRun(t *testing.T) {
	r, f := runner(t, fakeclaude.Script{Result: "done", Version: "2.1.100 (Claude Code)"})
	_, err := r.Start(context.Background(), spec())
	if e, ok := IsTooOld(err); !ok || e.Have != "2.1.100" {
		t.Fatalf("an old Claude Code was started: %v", err)
	}
	if _, err := r.Announced(context.Background()); err == nil {
		t.Error("the connectors were asked of an old Claude Code")
	}
	if calls := f.Calls(t); len(calls) != 0 {
		t.Errorf("%d runs started", len(calls))
	}

	r2, f2 := runner(t, fakeclaude.Script{Result: "done", Version: "no version here"})
	if _, err := r2.Start(context.Background(), spec()); err == nil {
		t.Error("a Claude Code whose version is unreadable was started")
	}
	if calls := f2.Calls(t); len(calls) != 0 {
		t.Errorf("%d runs started", len(calls))
	}
}

// An update replaces the executable: its version is asked again.
func TestTheVersionIsAskedAgainAfterAnUpdate(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "claude")
	write := func(version string, at time.Time) {
		t.Helper()
		if err := os.WriteFile(bin, []byte("#!/bin/sh\necho '"+version+" (Claude Code)'\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(bin, at, at); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Now().Add(-time.Hour)
	write("2.1.100", at)
	r := &Runner{Claude: bin}
	if _, err := r.claude(context.Background()); err == nil {
		t.Fatal("an old Claude Code was accepted")
	}
	write("2.1.400", at.Add(time.Minute))
	if _, err := r.claude(context.Background()); err != nil {
		t.Fatalf("the update was not seen: %v", err)
	}
	// Asked once: the same file, unchanged, is not asked again.
	before, _ := os.ReadFile(bin)
	broken := "#!/bin/sh\nexit 1\n"
	broken += string(make([]byte, len(before)-len(broken)))
	if err := os.WriteFile(bin, []byte(broken), 0o700); err != nil {
		t.Fatal(err)
	}
	os.Chtimes(bin, at.Add(time.Minute), at.Add(time.Minute))
	if _, err := r.claude(context.Background()); err != nil {
		t.Errorf("asked again: %v", err)
	}
}
