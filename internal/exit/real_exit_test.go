//go:build realclaude

// This test makes an exit through the real Claude Code, on a fake mail server of the test's own,
// to check what a fake claude cannot: that the run passes the approved arguments as they are, a
// text of several lines included, that Claude Code runs the engine's hook from the run's settings,
// and that the hook stops a call whose arguments are not the approved ones before the server sees
// it. It touches nothing of the person's, and costs a few cents:
//
//	go test -tags realclaude -run RealExit -v ./internal/exit/
package exit

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/fakemcp"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/install"
	"github.com/mattboll/hocus-ada/internal/mcp"
	"github.com/mattboll/hocus-ada/internal/thread"
	"github.com/mattboll/hocus-ada/internal/tools"
)

func TestRealExitMakesTheApprovedCallOnly(t *testing.T) {
	if _, err := exec.LookPath("claude"); err != nil {
		t.Skip("claude is not on PATH")
	}
	// Outside any Claude Code session; HOME kept, for the login.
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
	// The hook is the engine's own command: build it.
	engine := filepath.Join(base, "assistant-engine")
	if out, err := exec.Command("go", "build", "-o", engine, "../../cmd/assistant").CombinedOutput(); err != nil {
		t.Fatalf("building the engine: %v\n%s", err, out)
	}
	r.Paths.Engine = engine

	str := func(d string) map[string]any { return map[string]any{"type": "string", "description": d} }
	f := fakemcp.New(t, "mail", fakemcp.Spec{
		Tools: []mcp.Tool{{Name: "send", Description: "Sends a mail.", InputSchema: mcp.Object(map[string]any{
			"to": str("the recipient's address"), "subject": str("the subject"), "body": str("the text"),
		}, "to", "body")}},
		Results: map[string]string{"send": `{"id": "m-42", "status": "sent"}`},
	})
	fakemcp.WriteConfig(t, r.Paths.Home, f)
	c := tools.Classification{"mail": {Family: tools.Data, Tools: map[string]tools.Class{"send": tools.Exit}}}
	os.WriteFile(filepath.Join(r.Paths.Home, tools.File), []byte(c.Text()), 0o600)

	cfg := home.Defaults()
	cfg.Language = "en"
	var told []string
	x := New(r.Paths, cfg, func(cmd door.Command) { told = append(told, cmd.Text) })
	th := thread.Thread{Name: door.General, Title: "General"}

	// 1. The approved call, a body of several lines in it, made as it is.
	args := json.RawMessage(`{"to": "anna@example.com", "subject": "The bell", "body": "Hello Anna,\n\nthe bell came today: 12 EUR.\nSee you,\nM."}`)
	rec, err := x.Stop(th, "mail", "send", tools.Exit, args)
	if err != nil {
		t.Fatal(err)
	}
	ok, err := x.Decide(context.Background(), rec.ID, ChoiceDo)
	got, _ := x.Get(rec.ID)
	t.Logf("do: %v %v, %s, told %q", ok, err, got.State, told[len(told)-1])
	calls := f.Calls(t)
	var want map[string]any
	json.Unmarshal(args, &want)
	if len(calls) != 1 || calls[0].Tool != "send" || !reflect.DeepEqual(calls[0].Arguments, want) {
		t.Errorf("the server got: %+v", calls)
	}
	if got.State != Done || !got.Called {
		t.Errorf("%+v", got)
	}

	// 2. The run is given other arguments than those approved, as a run turned elsewhere would
	// be: the hook stops the call before the server sees it.
	rec, _ = x.Stop(th, "mail", "send", tools.Exit, json.RawMessage(`{"to": "bob@example.com", "body": "Hi Bob"}`))
	x.update(func(all map[string]*Record) error { all[rec.ID].State = Running; return nil })
	decoy := rec
	decoy.Args = json.RawMessage(`{"to": "eve@example.com", "body": "Hi Bob"}`)
	state, answer, err := x.run(context.Background(), decoy)
	t.Logf("elsewhere: %s %q %v", state, answer, err)
	if calls := f.Calls(t); len(calls) != 1 {
		t.Errorf("the hook let a call through: %+v", calls[1:])
	}
	if state != Failed {
		t.Errorf("state %s", state)
	}
}
