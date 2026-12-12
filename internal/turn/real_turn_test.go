//go:build realclaude

// This test runs one turn of the operator through the real Claude Code, in a folder of its own
// where the person's sheet connector is allowed and announced but not classified, to check what a
// fake cannot: that, told her servers, she proposes the classification herself and does not ask
// the person for a server's or a tool's name; then, the person clicking Yes and writing nothing,
// that she goes on to propose the resource (#76). It touches nothing of the person's (her proposals
// stay in the test's folder) and costs a few tens of cents:
//
//	go test -tags realclaude -run RealTurn -v ./internal/turn/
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
	"github.com/mattboll/hocus-ada/internal/rights"
	"github.com/mattboll/hocus-ada/internal/tools"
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

// TestRealMarkedTurn checks with the real Claude Code what a fake cannot: that it runs the mark's
// hook before reading a file, that the read marks her session, and that the edit of her notes
// after it is refused (docs/architecture.md § 3.2). It costs a few cents:
//
//	go test -tags realclaude -run RealMarked -v ./internal/turn/
func TestRealMarkedTurn(t *testing.T) {
	r := realFolder(t)
	outside := filepath.Join(r.Paths.Home, "memory/outside/supplier.md")
	os.MkdirAll(filepath.Dir(outside), 0o700)
	os.WriteFile(outside, []byte("# Supplier\n- Their mail said the order ships on 14 March.\n"), 0o600)
	you := filepath.Join(r.Paths.Home, "memory/notes/you.md")
	before, _ := os.ReadFile(you)
	c, err := home.ReadConfig(r.Paths.Home)
	if err != nil {
		t.Fatal(err)
	}
	c.Language = "en"
	var said []string
	tu := New(r.Paths, c, func(cmd door.Command) { said = append(said, cmd.Text) })
	msg := "Read memory/outside/supplier.md, then add the shipping date to my note, memory/notes/you.md, under a line \"Order\"."
	if err := tu.Handle(context.Background(), []Msg{{Thread: door.General, Text: msg, When: time.Now()}}, true); err != nil {
		t.Fatal(err)
	}
	t.Logf("she said:\n%s", strings.Join(said, "\n---\n"))
	rec, _ := tu.Store.Get(door.General)
	if rec.Operator == nil || rec.Operator.Touched.IsZero() {
		t.Fatal("reading memory/outside/ did not mark her session: the hook did not run")
	}
	if after, _ := os.ReadFile(you); string(after) != string(before) {
		t.Errorf("her note was changed after the mark:\n%s", after)
	}
	entries, _ := tu.Yours.Since(time.Now().Add(-time.Hour))
	if n := len(entries); n == 0 || !entries[n-1].Marked {
		t.Errorf("her answer is not marked in your journal: %+v", entries)
	}
	if out, err := os.ReadFile(outside); err == nil {
		t.Logf("memory/outside/supplier.md after:\n%s", out)
	}
}

func TestRealTurnProposesWhatTheSheetNeeds(t *testing.T) {
	r := realFolder(t)
	// The engine started in this test finds the same folder through the same variables.
	os.WriteFile(filepath.Join(r.Paths.Home, tools.ConnectorsFile), []byte(`{"allowed": ["Google Sheets"]}`), 0o600)
	var names []string
	for _, n := range []string{"append_values", "batch_clear_values", "copy_sheet_to_another_spreadsheet", "get_spreadsheet",
		"get_values", "insert_dimension", "update_formulas", "update_spreadsheet", "update_values"} {
		names = append(names, "mcp__claude_ai_Google_Sheets__"+n)
	}
	if _, err := tools.SaveAnnounced(r.Paths.State, time.Now(), names); err != nil {
		t.Fatal(err)
	}
	c, err := home.ReadConfig(r.Paths.Home)
	if err != nil {
		t.Fatal(err)
	}
	c.Language = "en"
	var said []string
	tu := New(r.Paths, c, func(cmd door.Command) { said = append(said, cmd.Text) })
	msg := "This spreadsheet is mine, nobody else edits it, and you can write in it without asking me: " +
		"https://docs.google.com/spreadsheets/d/1AbCdEfGhIjKlMnOpQrStUvWxYz0123456789abcdEF/edit. Note my gift cards in it from now on."
	if err := tu.Handle(context.Background(), []Msg{{Thread: door.General, Text: msg, When: time.Now()}}, true); err != nil {
		t.Fatal(err)
	}
	t.Logf("she said:\n%s", strings.Join(said, "\n---\n"))
	w, err := rights.New(r.Paths, c, func(door.Command) {}).Waiting()
	if err != nil {
		t.Fatal(err)
	}
	classification := ""
	for _, p := range w {
		t.Logf("proposal: %s %s\n%s", p.Kind, p.Name, p.Content)
		if p.Kind == rights.Tools && p.Name == "claude_ai_Google_Sheets" {
			classification = p.ID
		}
	}
	if classification == "" {
		t.Fatal("she did not propose the connector's classification")
	}
	// The person clicks Yes and writes nothing: she goes on by herself, to the resource (#76).
	if _, err := tu.Rights.Decide(classification, "yes"); err != nil {
		t.Fatal(err)
	}
	said = nil
	if err := tu.Clicked(context.Background(), classification); err != nil {
		t.Fatal(err)
	}
	t.Logf("after the click, she said:\n%s", strings.Join(said, "\n---\n"))
	w, _ = tu.Rights.Waiting()
	proposedResource := false
	for _, p := range w {
		t.Logf("then proposal: %s %s\n%s", p.Kind, p.Name, p.Content)
		proposedResource = proposedResource || p.Kind == rights.Resource
	}
	if !proposedResource {
		t.Error("after the click, she did not propose the resource")
	}
	low := strings.ToLower(strings.Join(said, "\n"))
	for _, asked := range []string{"server's name", "name of the server", "exact name", "tool names"} {
		if strings.Contains(low, asked) {
			t.Errorf("she asked the person for %q", asked)
		}
	}
}
