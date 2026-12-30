package command

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func script(t *testing.T, dir, body string) string {
	t.Helper()
	path := filepath.Join(dir, "report.sh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCheck(t *testing.T) {
	for _, c := range []struct {
		name string
		cmd  Command
		ok   bool
	}{
		{"weekly-report", Command{Run: []string{"~/bin/report.sh"}}, true},
		{"print", Command{Run: []string{"/usr/bin/lp", "-d", "office", "{file}"}, Args: map[string]Kind{"file": Path}}, true},
		{"search", Command{Run: []string{"/opt/x", "--query", "{q}"}, Args: map[string]Kind{"q": Value}, Network: true}, true},
		{"Bad Name", Command{Run: []string{"/bin/true"}}, false},
		{"rel", Command{Run: []string{"bin/report.sh"}}, false},
		{"bare", Command{Run: []string{"report.sh"}}, false},
		{"empty", Command{}, false},
		{"shell", Command{Run: []string{"/bin/sh", "~/x.sh"}}, false},
		{"shell-c", Command{Run: []string{"/usr/bin/bash", "-c", "{code}"}, Args: map[string]Kind{"code": Value}}, false},
		{"env", Command{Run: []string{"/usr/bin/env", "rm", "-rf"}}, false},
		{"inline", Command{Run: []string{"/usr/bin/python3", "-c", "print(1)"}}, false},
		{"unknown-arg", Command{Run: []string{"/bin/echo", "{x}"}}, false},
		{"unused-arg", Command{Run: []string{"/bin/echo"}, Args: map[string]Kind{"x": Value}}, false},
		{"bad-kind", Command{Run: []string{"/bin/echo", "{x}"}, Args: map[string]Kind{"x": "text"}}, false},
		{"glued", Command{Run: []string{"/bin/echo", "--to={x}"}, Args: map[string]Kind{"x": Value}}, false},
		{"program-placeholder", Command{Run: []string{"{x}"}, Args: map[string]Kind{"x": Value}}, false},
		{"control", Command{Run: []string{"/bin/echo", "a\nb"}}, false},
	} {
		if err := Check(c.name, c.cmd); (err == nil) != c.ok {
			t.Errorf("%s: %v, want ok %v", c.name, err, c.ok)
		}
	}
}

func TestParseKeepsItsCommands(t *testing.T) {
	cs := Commands{}.With("print", Command{Run: []string{"/usr/bin/lp", "{file}"}, Args: map[string]Kind{"file": Path}})
	back, err := Parse([]byte(cs.Text()))
	if err != nil || len(back) != 1 || back["print"].Args["file"] != Path {
		t.Fatalf("%v %v", back, err)
	}
	if _, err := Parse([]byte(`{"x": {"run": ["/bin/true"], "shell": true}}`)); err == nil {
		t.Error("an unknown field went through")
	}
	if _, err := Parse([]byte(`{"x": {"run": ["/bin/sh"]}}`)); err == nil {
		t.Error("a shell went through")
	}
	if cs, err := Load(t.TempDir()); err != nil || len(cs) != 0 {
		t.Errorf("no file: %v %v", cs, err)
	}
}

func TestArgumentsAreCheckedByKind(t *testing.T) {
	home, given, elsewhere := t.TempDir(), t.TempDir(), t.TempDir()
	in := filepath.Join(home, "inbox", "letter.pdf")
	os.MkdirAll(filepath.Dir(in), 0o700)
	os.WriteFile(in, []byte("x"), 0o600)
	mine := filepath.Join(given, "notes.txt")
	os.WriteFile(mine, []byte("x"), 0o600)
	out := filepath.Join(elsewhere, "secret.txt")
	os.WriteFile(out, []byte("x"), 0o600)
	link := filepath.Join(home, "link")
	os.Symlink(out, link)
	c := Command{Run: []string{"/usr/bin/lp", "-n", "{copies}", "{file}"}, Args: map[string]Kind{"copies": Value, "file": Path}}
	argv, err := c.Argv(map[string]string{"copies": "2", "file": in}, home, []string{given})
	if err != nil || strings.Join(argv, " ") != "-n 2 "+in {
		t.Fatalf("%q %v", argv, err)
	}
	if _, err := c.Argv(map[string]string{"copies": "2", "file": mine}, home, []string{given}); err != nil {
		t.Errorf("a file of a given folder: %v", err)
	}
	for name, values := range map[string]map[string]string{
		"an option":           {"copies": "--help", "file": in},
		"a control character": {"copies": "2\n3", "file": in},
		"empty":               {"copies": " ", "file": in},
		"too long":            {"copies": strings.Repeat("a", MaxValue+1), "file": in},
		"a file elsewhere":    {"copies": "2", "file": out},
		"a link elsewhere":    {"copies": "2", "file": link},
		"a relative path":     {"copies": "2", "file": "inbox/letter.pdf"},
		"no such file":        {"copies": "2", "file": filepath.Join(home, "none")},
		"missing":             {"file": in},
		"unknown":             {"copies": "2", "file": in, "printer": "x"},
	} {
		if _, err := c.Argv(values, home, []string{given}); err == nil {
			t.Errorf("%s went through", name)
		}
	}
}

func TestRunAsWritten(t *testing.T) {
	dir := t.TempDir()
	prog := script(t, dir, `echo "args: $#"; for a in "$@"; do echo "[$a]"; done; echo oops >&2; exit 3`+"\n")
	c := Command{Run: []string{prog, "{v}"}, Args: map[string]Kind{"v": Value}}
	argv, err := c.Argv(map[string]string{"v": "two words; rm -rf ~"}, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := Run(context.Background(), c, argv, Env())
	if err != nil {
		t.Fatal(err)
	}
	if res.Exit != 3 || !strings.Contains(res.Output, "args: 1\n[two words; rm -rf ~]") || !strings.Contains(res.Output, "oops") {
		t.Errorf("%+v", res)
	}
}

func TestRunIsCapped(t *testing.T) {
	dir := t.TempDir()
	prog := script(t, dir, "head -c 200000 /dev/zero | tr '\\0' a\n")
	res, err := Run(context.Background(), Command{Run: []string{prog}}, nil, Env())
	if err != nil {
		t.Fatal(err)
	}
	if !res.Cut || len(res.Output) != MaxOutput {
		t.Errorf("cut %v, %d bytes", res.Cut, len(res.Output))
	}
}

func TestRunStopsAtItsDeadline(t *testing.T) {
	dir := t.TempDir()
	prog := script(t, dir, "sleep 30\n")
	ctx, cancel := context.WithTimeout(context.Background(), 200e6)
	defer cancel()
	res, err := Run(ctx, Command{Run: []string{prog}}, nil, Env())
	if err != nil || !res.TimedOut {
		t.Errorf("%+v %v", res, err)
	}
}

func TestRunRefusesWhatIsNotAProgram(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "x.sh"), []byte("echo"), 0o600)
	if _, err := Run(context.Background(), Command{Run: []string{filepath.Join(dir, "x.sh")}}, nil, nil); err == nil {
		t.Error("a file that is not executable ran")
	}
}

func TestEnvDropsTheRunsVariables(t *testing.T) {
	t.Setenv("CLAUDECODE", "1")
	t.Setenv("ASSISTANT_RUN", "1")
	t.Setenv("KEEP_ME", "1")
	env := strings.Join(Env(), "\n")
	if strings.Contains(env, "CLAUDECODE=") || strings.Contains(env, "ASSISTANT_RUN=") || !strings.Contains(env, "KEEP_ME=1") {
		t.Error(env)
	}
}
