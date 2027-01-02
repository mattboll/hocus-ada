//go:build realclaude

// These tests run her turn through the real Claude Code, in a folder of their own, to check what a
// fake cannot: that her turn is a Claude conversation of the person's (docs/architecture.md § 2).
// They use the person's Claude Code login and the servers it loads everywhere, as her real turn
// does, change nothing of theirs but a file in a temporary folder, and cost a few tens of cents:
//
//	go test -tags realclaude -run Real -v ./internal/turn/
package turn

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/install"
)

// realFolder installs a folder of the test's own, with the engine built for its hooks and
// servers, and the environment of a run started by the person, not by Claude Code.
func realFolder(t *testing.T) install.Result {
	t.Helper()
	if _, err := exec.LookPath("claude"); err != nil {
		t.Skip("claude is not on PATH")
	}
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if k == "CLAUDECODE" || k == "CLAUDE_PID" || k == "ASSISTANT_RUN" ||
			strings.HasPrefix(k, "CLAUDE_CODE_") && k != "CLAUDE_CODE_OAUTH_TOKEN" {
			t.Setenv(k, "")
			os.Unsetenv(k)
		}
	}
	base := t.TempDir()
	t.Setenv("XDG_DATA_HOME", filepath.Join(base, "data"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(base, "state"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(base, "config"))
	r, err := install.Install(filepath.Join(base, "assistant"))
	if err != nil {
		t.Fatal(err)
	}
	engine := filepath.Join(base, "assistant-engine")
	if out, err := exec.Command("go", "build", "-o", engine, "../../cmd/assistant").CombinedOutput(); err != nil {
		t.Fatalf("building the engine: %v\n%s", err, out)
	}
	r.Paths.Engine = engine
	return r
}

// TestRealTurnIsAConversation checks that her turn, in auto mode, runs a shell command and writes
// a file outside her folder without any prompt or card, as the person asked, and resumes its
// session at the next message.
func TestRealTurnIsAConversation(t *testing.T) {
	r := realFolder(t)
	c, err := home.ReadConfig(r.Paths.Home)
	if err != nil {
		t.Fatal(err)
	}
	c.Language = "en"
	var said []string
	tu := New(r.Paths, c, func(cmd door.Command) { said = append(said, cmd.Text) })
	out := filepath.Join(t.TempDir(), "count.txt")
	msg := "Count the lines of /etc/hostname with the shell, then write just that number in " + out + ". Tell me when it is done."
	if err := tu.Handle(context.Background(), []Msg{{Thread: door.General, Text: msg, When: time.Now()}}, true); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out)
	if err != nil || strings.TrimSpace(string(b)) == "" {
		t.Fatalf("the file was not written: %v %q; she said %q", err, b, said)
	}
	rec, _ := tu.Store.Get(door.General)
	first := rec.Operator.ID
	if err := tu.Handle(context.Background(), []Msg{{Thread: door.General, Text: "What number did you write?", When: time.Now()}}, true); err != nil {
		t.Fatal(err)
	}
	rec, _ = tu.Store.Get(door.General)
	if rec.Operator.ID != first || !strings.Contains(said[len(said)-1], strings.TrimSpace(string(b))) {
		t.Errorf("the session was not resumed: %q", said)
	}
	t.Logf("she said: %q", said)
}
