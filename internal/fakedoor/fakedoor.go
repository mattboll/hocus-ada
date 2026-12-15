// Package fakedoor is a fake door for tests: the test binary plays it when started as
// assistant-door-fake, or as another door whose name starts with fake (InstallAs). It says it is ready, records every command it receives, and sends the
// events a test drops in its folder. A package that uses it calls Main first in its TestMain.
package fakedoor

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/door"
)

const dirEnv = "FAKE_DOOR_DIR"

// Door is a fake door put on PATH for one test.
type Door struct{ Dir string }

// Install puts the fake door, named assistant-door-fake, first on PATH for the test t.
func Install(t testing.TB) *Door { t.Helper(); return InstallAs(t, "fake") }

// InstallAs puts a fake door named assistant-door-<name> first on PATH for the test t: a second
// door beside the first. Its name starts with fake.
func InstallAs(t testing.TB, name string) *Door {
	t.Helper()
	if !strings.HasPrefix(name, "fake") {
		t.Fatalf("a fake door's name starts with fake: %q", name)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	for _, d := range []string{bin, filepath.Join(dir, "out")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(exe, filepath.Join(bin, "assistant-door-"+name)); err != nil {
		t.Fatal(err)
	}
	t.Setenv(envOf(name), dir)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	return &Door{Dir: dir}
}

// KeepsAll makes the door say, when it starts, that it keeps the whole conversation.
func (d *Door) KeepsAll(t testing.TB) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(d.Dir, "copies"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

// Send makes the door send an event.
func (d *Door) Send(t testing.TB, e door.Event) {
	t.Helper()
	b, _ := json.Marshal(e)
	name := fmt.Sprintf("%020d", time.Now().UnixNano())
	tmp := filepath.Join(d.Dir, "out", "."+name)
	os.WriteFile(tmp, b, 0o600)
	if err := os.Rename(tmp, filepath.Join(d.Dir, "out", name+".json")); err != nil {
		t.Fatal(err)
	}
}

// Kill makes the running door exit.
func (d *Door) Kill(t testing.TB) {
	os.WriteFile(filepath.Join(d.Dir, "die"), nil, 0o600)
}

// Received returns the commands the door received, in order, across its restarts.
func (d *Door) Received(t testing.TB) []door.Command {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(d.Dir, "received.jsonl"))
	var out []door.Command
	for _, l := range strings.Split(string(b), "\n") {
		var c door.Command
		if json.Unmarshal([]byte(l), &c) == nil {
			out = append(out, c)
		}
	}
	return out
}

// SetUp returns the configuration folder the door's setup was given, or "".
func (d *Door) SetUp() string {
	b, _ := os.ReadFile(filepath.Join(d.Dir, "setup"))
	return string(b)
}

// Starts returns how many times the door was started.
func (d *Door) Starts() int {
	b, _ := os.ReadFile(filepath.Join(d.Dir, "starts"))
	return len(b)
}

// WaitFor waits until cond holds on the received commands.
func (d *Door) WaitFor(t testing.TB, what string, cond func([]door.Command) bool) []door.Command {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if r := d.Received(t); cond(r) {
			return r
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s; received %+v", what, d.Received(t))
	return nil
}

// envOf is the variable that names the folder of the fake door name.
func envOf(name string) string {
	if name == "fake" {
		return dirEnv
	}
	return dirEnv + "_" + strings.ToUpper(strings.TrimPrefix(name, "fake"))
}

// Main plays a fake door when the test binary was started as one.
func Main() {
	name, ok := strings.CutPrefix(filepath.Base(os.Args[0]), "assistant-door-")
	if !ok || !strings.HasPrefix(name, "fake") {
		return
	}
	dir := os.Getenv(envOf(name))
	if len(os.Args) > 2 && os.Args[1] == "setup" {
		os.WriteFile(filepath.Join(dir, "setup"), []byte(os.Args[2]), 0o600)
		os.Exit(0)
	}
	f, _ := os.OpenFile(filepath.Join(dir, "starts"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	f.Write([]byte("x"))
	f.Close()
	os.Remove(filepath.Join(dir, "die"))
	enc := json.NewEncoder(os.Stdout)
	_, err := os.Stat(filepath.Join(dir, "copies"))
	enc.Encode(door.Event{Type: door.Ready, Copies: err == nil})
	go func() {
		rec, _ := os.OpenFile(filepath.Join(dir, "received.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		sc := bufio.NewScanner(os.Stdin)
		sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
		for sc.Scan() {
			rec.Write(append(sc.Bytes(), '\n'))
		}
		os.Exit(0)
	}()
	for {
		if _, err := os.Stat(filepath.Join(dir, "die")); err == nil {
			os.Exit(1)
		}
		names, _ := filepath.Glob(filepath.Join(dir, "out", "*.json"))
		sort.Strings(names)
		for _, n := range names {
			b, err := os.ReadFile(n)
			if err == nil {
				os.Stdout.Write(append(b, '\n'))
			}
			os.Remove(n)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
