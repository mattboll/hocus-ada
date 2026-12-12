package main

import (
	"github.com/mattboll/hocus-ada/internal/improve"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/fakeclaude"
	"github.com/mattboll/hocus-ada/internal/fakemcp"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/mcp"
	"github.com/mattboll/hocus-ada/internal/project"
	"github.com/mattboll/hocus-ada/internal/rights"
	"github.com/mattboll/hocus-ada/internal/say"
)

func TestToolsCommand(t *testing.T) {
	fakeclaude.Isolate(t)
	dir := filepath.Join(t.TempDir(), "assistant")
	if code, _, e := call("install", dir); code != 0 {
		t.Fatal(e)
	}
	p, _ := home.Open(dir)
	c, _ := home.ReadConfig(dir)
	f := fakemcp.New(t, "files", fakemcp.Spec{Tools: []mcp.Tool{fakemcp.ReadOnly("search"), fakemcp.Destructive("delete"), fakemcp.Plain("move")}})
	fakemcp.WriteConfig(t, dir, f)

	if code, out, e := call("tools", dir); code != 0 || !strings.Contains(out, "files (not classified") || !strings.Contains(out, "search") || !strings.Contains(out, "not classified") {
		t.Errorf("before: %d %q %q", code, out, e)
	}
	if code, out, e := call("tools", "propose", "files", dir); code != 0 || !strings.Contains(out, "general") {
		t.Fatalf("propose: %d %q %q", code, out, e)
	}
	if code, _, _ := call("tools", "propose", "--thread", "nowhere", "files", dir); code == 0 {
		t.Error("a proposal in a thread that does not exist")
	}
	var shown []door.Command
	door.OpenOutbox(p.State).Flush(func(cmd door.Command) bool { shown = append(shown, cmd); return true })
	if len(shown) != 1 || shown[0].Thread != door.General || !strings.Contains(shown[0].Text, say.Say(c.Lang(), "tools_class_destroy")+"\n  delete\n") {
		t.Fatalf("shown: %+v", shown)
	}
	// Your click, as the doors' service applies it.
	if ok, err := rights.New(p, c, func(door.Command) {}).Decide(shown[0].ID, "yes"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	f.Set(t, fakemcp.Spec{Tools: []mcp.Tool{fakemcp.ReadOnly("search"), fakemcp.Destructive("delete"), fakemcp.ReadOnly("export")}})
	code, out, _ := call("tools", dir)
	for _, want := range []string{"files (data)", "search                           read", "delete                           destroy",
		"export                           not classified", "move                             gone"} {
		if !strings.Contains(out, want) {
			t.Errorf("after: %d, lacks %q:\n%s", code, want, out)
		}
	}
	// Connectors: what Claude Code announces when it starts.
	os.WriteFile(filepath.Join(dir, "connectors.json"), []byte(`{"allowed": ["Shared Drive", "Notes"]}`), 0o600)
	fc := fakeclaude.Install(t, fakeclaude.Script{Raw: `{"type":"system","subtype":"init","tools":["mcp__claude_ai_Shared_Drive__search","mcp__claude_ai_Shared_Drive__share"]}` + "\n"})
	code, out, e := call("tools", "connectors", dir)
	if code != 0 || !strings.Contains(out, "claude_ai_Shared_Drive: 2 tool(s) announced") || !strings.Contains(out, "claude_ai_Notes: not announced: is it connected") {
		t.Errorf("connectors: %d %q %q", code, out, e)
	}
	// A connector not announced: Claude Code is started again, a few times.
	if n := len(fc.Calls(t)); n != announceTries {
		t.Errorf("Claude Code started %d times", n)
	}
	// Announced once, not the next time: its tools are kept.
	fc.SetScript(t, fakeclaude.Script{Raw: `{"type":"system","subtype":"init","tools":["mcp__claude_ai_Notes__read"]}` + "\n"})
	if _, out, _ := call("tools", "connectors", dir); !strings.Contains(out, "claude_ai_Notes: 1 tool(s) announced") ||
		!strings.Contains(out, "claude_ai_Shared_Drive: not announced this time; kept the 2 tool(s)") {
		t.Errorf("connectors again:\n%s", out)
	}
	if _, out, _ := call("tools", dir); !strings.Contains(out, "claude_ai_Shared_Drive (not classified") || !strings.Contains(out, "share") {
		t.Errorf("a connector:\n%s", out)
	}
	// A connector's tools come without hints: each is proposed exit, and the card says why. Never
	// read from a name (docs/architecture.md § 8).
	if code, _, e := call("tools", "propose", "claude_ai_Shared_Drive", dir); code != 0 {
		t.Fatalf("propose a connector: %q", e)
	}
	shown = nil
	door.OpenOutbox(p.State).Flush(func(cmd door.Command) bool { shown = append(shown, cmd); return true })
	if len(shown) != 1 || !strings.Contains(shown[0].Text, say.Say(c.Lang(), "tools_class_exit")+"\n  search, share\n") ||
		!strings.Contains(shown[0].Text, say.Say(c.Lang(), "tools_silent_all")) || strings.Contains(shown[0].Text, say.Say(c.Lang(), "tools_class_read")) {
		t.Errorf("a connector's proposal: %+v", shown)
	}
}

func TestProjectCommands(t *testing.T) {
	fakeclaude.Isolate(t)
	dir := filepath.Join(t.TempDir(), "assistant")
	if code, _, e := call("install", dir); code != 0 {
		t.Fatal(e)
	}
	p, _ := home.Open(dir)
	if code, _, _ := call("project", "token", "app", dir); code == 0 {
		t.Error("a token for a project that does not exist")
	}
	work := t.TempDir()
	os.MkdirAll(filepath.Join(work, ".git"), 0o700)
	ps := project.Projects{"app": {Path: work, Branch: "main", Domains: []string{"github.com"}, Allow: project.Allow{Push: true}, MaxTurns: 5, Minutes: 5, Budget: 1}}
	os.MkdirAll(filepath.Join(dir, "settings"), 0o700)
	os.WriteFile(filepath.Join(dir, project.File), []byte(ps.Text()), 0o600)
	if _, out, _ := call("projects", dir); !strings.Contains(out, "no token: assistant project token app") || !strings.Contains(out, "without asking: push") {
		t.Errorf("before:\n%s", out)
	}
	stdin = strings.NewReader("ghp_SECRET\n")
	defer func() { stdin = os.Stdin }()
	if code, out, e := call("project", "token", "app", dir); code != 0 || strings.Contains(out, "SECRET") {
		t.Fatalf("%d %q %q", code, out, e)
	}
	if tok, err := project.Token(p, "app"); err != nil || tok != "ghp_SECRET" {
		t.Errorf("%q %v", tok, err)
	}
	if _, out, _ := call("projects", dir); !strings.Contains(out, "token saved") || strings.Contains(out, "SECRET") {
		t.Errorf("after:\n%s", out)
	}
	// A token for one forge's host, for a group on several (#108).
	stdin = strings.NewReader("glpat_HOST\n")
	if code, out, e := call("project", "token", "app", "--host", "gitlab.example.org", dir); code != 0 || !strings.Contains(out, "app on gitlab.example.org") {
		t.Fatalf("--host: %d %q %q", code, out, e)
	}
	if tok, err := project.TokenFor(p, "app", "gitlab.example.org"); err != nil || tok != "glpat_HOST" {
		t.Errorf("%q %v", tok, err)
	}
	if tok, _ := project.TokenFor(p, "app", "github.com"); tok != "ghp_SECRET" {
		t.Errorf("another host falls back to the project's token: %q", tok)
	}
	if code, _, _ := call("project", "token", "app", "--host", "not a host", dir); code == 0 {
		t.Error("a host that is not one")
	}
}

func TestAgentCommandsCheckTheirArguments(t *testing.T) {
	fakeclaude.Isolate(t)
	dir := filepath.Join(t.TempDir(), "assistant")
	if code, _, e := call("install", dir); code != 0 {
		t.Fatal(e)
	}
	for _, args := range [][]string{{"run", "agent"}, {"run", "agent", "../x", dir}, {"mcp-ask", dir, "--agent", "A B"}, {"mcp-ask", dir, "--agent"}} {
		if code, _, _ := call(args...); code != 2 {
			t.Errorf("%v: %d", args, code)
		}
	}
	if code, _, e := call("run", "agent", "20260101-000000-abcdef", dir); code != 1 || !strings.Contains(e, "no agent") {
		t.Errorf("an unknown agent: %d %q", code, e)
	}
}

func TestImproveCommand(t *testing.T) {
	fakeclaude.Isolate(t)
	t.Setenv("LANG", "C")
	dir := filepath.Join(t.TempDir(), "assistant")
	if code, _, e := call("install", dir); code != 0 {
		t.Fatal(e)
	}
	if _, out, _ := call("improve", dir); !strings.Contains(out, "No draft issue") {
		t.Errorf("none: %q", out)
	}
	p, _ := home.Open(dir)
	improve.SaveIssues(p, time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), []string{`{"title": "Say it's late", "body": "b"}`})
	_, out, _ := call("improve", dir)
	if !strings.Contains(out, `gh issue create --repo mattboll/hocus-ada --title 'Say it'\''s late' --body-file`) || !strings.Contains(out, "assistant improve drop 20260102-030405-0") {
		t.Errorf("list:\n%s", out)
	}
	if code, _, _ := call("improve", "drop", "../x", dir); code != 2 {
		t.Error("an id with a path")
	}
	if code, _, e := call("improve", "drop", "20260102-030405-0", dir); code != 0 {
		t.Errorf("drop: %s", e)
	}
	if _, out, _ := call("improve", dir); !strings.Contains(out, "No draft issue") {
		t.Errorf("after drop: %q", out)
	}
	// A proposal answered without buttons, from the command line.
	prs, _ := improve.KeepProposals(p, time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), []improve.Proposal{{Axis: "helping", Title: "Say when it is late"}})
	if _, out, _ := call("improve", dir); !strings.Contains(out, "helping · Say when it is late") || !strings.Contains(out, "assistant improve keep 20260102030405-0") {
		t.Errorf("waiting: %q", out)
	}
	if code, _, _ := call("improve", "keep", "../x", dir); code != 2 {
		t.Error("an id with a path")
	}
	if code, out, e := call("improve", "refuse", prs[0].ID, dir); code != 0 || !strings.Contains(out, "will not propose it again") {
		t.Errorf("refuse: %d %q %q", code, out, e)
	}
	if code, _, e := call("improve", "keep", prs[0].ID, dir); code != 1 || !strings.Contains(e, "no proposal waiting") {
		t.Errorf("twice: %d %q", code, e)
	}
	if _, out, _ := call("improve", dir); strings.Contains(out, "Say when it is late") {
		t.Errorf("still waiting: %q", out)
	}
}
