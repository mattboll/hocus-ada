package reader

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/browser"
	"github.com/mattboll/hocus-ada/internal/fakeclaude"
	"github.com/mattboll/hocus-ada/internal/fakerclone"
	"github.com/mattboll/hocus-ada/internal/form"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/resources"
	"github.com/mattboll/hocus-ada/internal/run"
	"github.com/mattboll/hocus-ada/internal/thread"
)

const statementSkill = `description: fetch the monthly statement in a customer area (illustration)
reads: web account.example.com, *.login.example.com
browser: yes
form:
  statement: file in downloads
  total:     amount
`

func TestABrowserSkill(t *testing.T) {
	for name, text := range map[string]string{
		"no domain":  "description: d\nreads: web\nbrowser: yes\nform:\n  x: integer\n",
		"files":      "description: d\nreads: files ~/x\nbrowser: yes\nform:\n  x: integer\n",
		"not yes":    "description: d\nreads: web a.example\nbrowser: maybe\nform:\n  x: integer\n",
		"no browser": "description: d\nreads: web a.example\nform:\n  f: file in downloads\n",
	} {
		if _, err := ParseSkill("s", text); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	sk, err := ParseSkill("statement", statementSkill)
	if err != nil || !sk.Browser {
		t.Fatalf("%+v %v", sk, err)
	}
}

func TestAReaderInHerBrowser(t *testing.T) {
	rs, f, _ := setup(t, fakeclaude.Script{Result: "Downloaded.\n```form\n{\"statement\": \"s.pdf\", \"total\": 12.5}\n```"},
		map[string]string{"statement": statementSkill})
	out, err := rs.Read(context.Background(), bike, Request{Skill: "statement"})
	if err != nil {
		t.Fatal(err)
	}
	c := f.Calls(t)[0]
	path, _ := c.Flag("--mcp-config")
	b, _ := os.ReadFile(path)
	var cfg struct {
		MCPServers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}
	json.Unmarshal(b, &cfg)
	srv, ok := cfg.MCPServers[browser.Server]
	if len(cfg.MCPServers) != 1 || !ok || srv.Command != "npx" {
		t.Fatalf("her servers: %s", b)
	}
	args := strings.Join(srv.Args, " ")
	if !strings.Contains(args, "--user-data-dir "+browser.Profile(rs.Paths)) || !strings.Contains(args, "--proxy-server http://127.0.0.1:") ||
		!strings.Contains(args, "--output-dir "+filepath.Join(rs.Paths.State, "downloads")) || strings.Contains(args, "{") {
		t.Errorf("the browser's command: %s", args)
	}
	s := settingsOf(t, c)
	if !slices.Contains(s.Permissions.Allow, "mcp__browser__browser_navigate") || slices.Contains(s.Permissions.Allow, "mcp__browser__browser_evaluate") {
		t.Errorf("allow: %v", s.Permissions.Allow)
	}
	for _, d := range []string{"mcp__browser__browser_evaluate", "mcp__browser__browser_run_code_unsafe"} {
		if !slices.Contains(s.Permissions.Deny, d) {
			t.Errorf("%s is not denied: %v", d, s.Permissions.Deny)
		}
	}
	if !strings.Contains(c.Stdin, "# Your browser") || !strings.Contains(c.Stdin, "account.example.com, *.login.example.com") {
		t.Errorf("her prompt:\n%s", c.Stdin)
	}
	// The fake downloaded nothing: the file is refused, not taken from elsewhere.
	if out.Rejected["statement"] == "" || out.Values["total"] == nil {
		t.Errorf("outcome: %+v", out)
	}
	// Her browser is free again.
	if unlock, err := browser.Lock(rs.Paths); err != nil {
		t.Errorf("the profile is still held: %v", err)
	} else {
		unlock()
	}
	// While another run holds it, a reader with a browser does not start.
	unlock, _ := browser.Lock(rs.Paths)
	out, _ = rs.Read(context.Background(), bike, Request{Skill: "statement"})
	unlock()
	if out.State != Failed || !strings.Contains(out.Why, "in use") || len(f.Calls(t)) != 1 {
		t.Errorf("busy: %+v, %d calls", out, len(f.Calls(t)))
	}
}

func TestADownloadGoesToTheInbox(t *testing.T) {
	rs, _, ps := setup(t, fakeclaude.Script{}, map[string]string{"statement": statementSkill})
	sk, _ := LoadSkill(rs.Paths.Home, "statement")
	rd := thread.Reader{Session: thread.Session{ID: thread.NewID()}, Label: "statement", Skill: "statement"}
	dl := browser.Downloads(rs.Paths, rd.Session.ID)
	os.MkdirAll(dl, 0o700)
	os.WriteFile(filepath.Join(dl, "s.pdf"), []byte("%PDF"), 0o600)
	os.WriteFile(filepath.Join(rs.Paths.Home, "elsewhere.pdf"), []byte("%PDF"), 0o600)
	out, err := rs.deliver(context.Background(), bike, rd, &sk, "Done.\n```form\n{\"statement\": \"s.pdf\", \"total\": 3}\n```", false)
	inbox := filepath.Join(rs.Paths.Home, run.Inbox, "s.pdf")
	if err != nil || out.Values["statement"] != inbox {
		t.Fatalf("%+v %v", out, err)
	}
	if _, err := os.Stat(inbox); err != nil {
		t.Errorf("not in the inbox: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dl, "s.pdf")); err == nil {
		t.Error("still in the downloads")
	}
	// A path outside the run's downloads is refused.
	out, _ = rs.deliver(context.Background(), bike, rd, &sk, "Done.\n```form\n{\"statement\": \""+filepath.Join(rs.Paths.Home, "elsewhere.pdf")+"\", \"total\": 3}\n```", false)
	if out.Rejected["statement"] == "" {
		t.Errorf("a file elsewhere: %+v", out)
	}
	rs.tellRefused(bike, sk, []string{"cdn.example.net"})
	if last := ps.all[len(ps.all)-1]; !strings.Contains(last.Text, "cdn.example.net") {
		t.Errorf("refused hosts not told: %+v", last)
	}
}

func TestASkillThatDeposits(t *testing.T) {
	for name, text := range map[string]string{
		"no file":    "description: d\nreads: web a.example\ndeposits: box\nform:\n  x: integer\n",
		"two files":  "description: d\nreads: files ~/x\ndeposits: box\nform:\n  a: file\n  b: file\n",
		"a bad name": "description: d\nreads: files ~/x\ndeposits: Box!\nform:\n  a: file\n",
	} {
		if _, err := ParseSkill("s", text); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	text := strings.Replace(statementSkill, "browser: yes\n", "browser: yes\ndeposits: drop-box\n", 1)
	sk, err := ParseSkill("statement", text)
	if err != nil || sk.Deposits != "drop-box" || DepositField(sk) != "statement" {
		t.Fatalf("%+v %v", sk, err)
	}
	rs, f, ps := setup(t, fakeclaude.Script{Result: "DEPOSITED"}, map[string]string{"statement": text})
	if _, err := LoadSkill(rs.Paths.Home, "statement"); err == nil || !strings.Contains(err.Error(), "not a resource") {
		t.Errorf("a resource that does not exist: %v", err)
	}
	os.WriteFile(filepath.Join(rs.Paths.Home, resources.File), []byte(`{"drop-box": {"server": "claude_ai_Drive", "id": "folder-1", "read": "outside", "write": "click"}}`), 0o600)
	if _, err := LoadSkill(rs.Paths.Home, "statement"); err == nil || !strings.Contains(err.Error(), "no tool") {
		t.Errorf("a resource without a tool: %v", err)
	}
	os.WriteFile(filepath.Join(rs.Paths.Home, resources.File), []byte(`{"drop-box": {"server": "claude_ai_Drive", "id": "folder-1", "read": "outside", "write": "free", "tool": "create_file"}}`), 0o600)
	sk, err = LoadSkill(rs.Paths.Home, "statement")
	if err != nil {
		t.Fatal(err)
	}
	// A validated form: the engine deposits its file, the reader never.
	rd := thread.Reader{Session: thread.Session{ID: thread.NewID()}, Label: "statement", Skill: "statement"}
	dl := browser.Downloads(rs.Paths, rd.Session.ID)
	os.MkdirAll(dl, 0o700)
	os.WriteFile(filepath.Join(dl, "s.pdf"), []byte("%PDF"), 0o600)
	if _, err := rs.deliver(context.Background(), bike, rd, &sk, "Done.\n```form\n{\"statement\": \"s.pdf\", \"total\": 3}\n```", false); err != nil {
		t.Fatal(err)
	}
	calls := f.Calls(t)
	inbox := filepath.Join(rs.Paths.Home, run.Inbox, "s.pdf")
	if len(calls) != 1 || !strings.Contains(calls[0].Stdin, inbox) || !strings.Contains(calls[0].Stdin, "mcp__claude_ai_Drive__create_file") {
		t.Fatalf("the deposit's run: %+v", calls)
	}
	if last := ps.all[len(ps.all)-1]; last.Text != "I put s.pdf in drop-box." {
		t.Errorf("told: %+v", last)
	}
	// A form whose file was refused deposits nothing.
	rs.deliver(context.Background(), bike, rd, &sk, "Done.\n```form\n{\"statement\": \"gone.pdf\", \"total\": 3}\n```", false)
	if n := len(f.Calls(t)); n != 1 {
		t.Errorf("%d runs", n)
	}
}

// A browser of the person's own, giving up her profile and the proxy by name (§ 3.8).
func ownBrowser(downloads string) home.Browser {
	return home.Browser{Command: []string{"browser-mcp", "--quiet"}, Tools: []string{"navigate", "click"},
		Deny: []string{"evaluate", "get-tabs"}, Without: []string{home.WithoutProxy, home.WithoutProfile}, Downloads: downloads}
}

func TestAReaderInThePersonsBrowser(t *testing.T) {
	rs, f, _ := setup(t, fakeclaude.Script{Result: "Nothing to download.\n```form\n{\"total\": 12.5}\n```"},
		map[string]string{"statement": statementSkill})
	dl := t.TempDir()
	rs.Config.Browser = ownBrowser(dl)
	if err := rs.Config.Validate(); err != nil {
		t.Fatal(err)
	}
	if _, err := rs.Read(context.Background(), bike, Request{Skill: "statement"}); err != nil {
		t.Fatal(err)
	}
	c := f.Calls(t)[0]
	path, _ := c.Flag("--mcp-config")
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), `"browser-mcp"`) || !strings.Contains(string(b), `"--quiet"`) || strings.Contains(string(b), "127.0.0.1") {
		t.Errorf("her servers: %s", b)
	}
	if _, err := os.Stat(browser.Profile(rs.Paths)); err == nil {
		t.Error("a profile was made for a browser without one")
	}
	s := settingsOf(t, c)
	if !slices.Contains(s.Permissions.Allow, "mcp__browser__navigate") || !slices.Contains(s.Permissions.Deny, "mcp__browser__get-tabs") ||
		slices.Contains(s.Permissions.Deny, "mcp__browser__browser_evaluate") {
		t.Errorf("permissions: %+v", s.Permissions)
	}
	for _, want := range []string{"the person's own browser", "Go only to: account.example.com, *.login.example.com", "log in again in their browser"} {
		if !strings.Contains(c.Stdin, want) {
			t.Errorf("her prompt has no %q:\n%s", want, c.Stdin)
		}
	}
	if strings.Contains(c.Stdin, "anything else is refused") {
		t.Errorf("her prompt claims a proxy:\n%s", c.Stdin)
	}
	// No folder for downloads at all: a skill that takes one fails before its run.
	rs.Config.Browser.Downloads = ""
	out, _ := rs.Read(context.Background(), bike, Request{Skill: "statement"})
	if out.State != Failed || !strings.Contains(out.Why, "downloads") || len(f.Calls(t)) != 1 {
		t.Errorf("no downloads: %+v, %d calls", out, len(f.Calls(t)))
	}
}

func TestADownloadInTheFolderOfThePerson(t *testing.T) {
	rs, _, _ := setup(t, fakeclaude.Script{}, map[string]string{"statement": statementSkill})
	dl := t.TempDir()
	rs.Config.Browser = ownBrowser(dl)
	sk, _ := LoadSkill(rs.Paths.Home, "statement")
	rd := thread.Reader{Session: thread.Session{ID: thread.NewID()}, Label: "statement", Skill: "statement"}
	// The person's own file, there before her run.
	os.WriteFile(filepath.Join(dl, "mine.pdf"), []byte("%PDF"), 0o600)
	time.Sleep(20 * time.Millisecond)
	if err := browser.Mark(rs.Paths, rd.Session.ID); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	os.WriteFile(filepath.Join(dl, "s.pdf"), []byte("%PDF"), 0o600)
	out, err := rs.deliver(context.Background(), bike, rd, &sk, "Done.\n```form\n{\"statement\": \"mine.pdf\", \"total\": 3}\n```", false)
	if err != nil || out.Rejected["statement"] != form.BeforeTheRun {
		t.Errorf("a file there before: %+v %v", out, err)
	}
	if _, err := os.Stat(filepath.Join(dl, "mine.pdf")); err != nil {
		t.Errorf("the person's file moved: %v", err)
	}
	out, err = rs.deliver(context.Background(), bike, rd, &sk, "Done.\n```form\n{\"statement\": \"s.pdf\", \"total\": 3}\n```", false)
	inbox := filepath.Join(rs.Paths.Home, run.Inbox, "s.pdf")
	if err != nil || out.Values["statement"] != inbox {
		t.Fatalf("a download: %+v %v", out, err)
	}
	// A second run of the same session keeps its start.
	since, _ := browser.Since(rs.Paths, rd.Session.ID)
	browser.Mark(rs.Paths, rd.Session.ID)
	if again, _ := browser.Since(rs.Paths, rd.Session.ID); !again.Equal(since) {
		t.Errorf("the start moved: %v %v", since, again)
	}
}

// A mission's file into a folder of the drive, sorted by its form's month: the engine deposits
// it with rclone, no run (#64).
func TestAMissionDepositsWithRclone(t *testing.T) {
	text := "description: d\nreads: web account.example.com\nbrowser: yes\ndeposits: statements\nform:\n  statement: file in downloads\n  month: month\n"
	rs, f, ps := setup(t, fakeclaude.Script{Result: "DEPOSITED"}, map[string]string{"statement": text})
	root := fakerclone.Install(t)
	os.WriteFile(filepath.Join(rs.Paths.Home, resources.File), []byte(`{"statements": {"rclone": "drive:Statements", "write": "free", "sort": "{field:total}"}}`), 0o600)
	if _, err := LoadSkill(rs.Paths.Home, "statement"); err == nil || !strings.Contains(err.Error(), "sorts by the field total") {
		t.Errorf("a sort by a field the form lacks: %v", err)
	}
	os.WriteFile(filepath.Join(rs.Paths.Home, resources.File), []byte(`{"statements": {"rclone": "drive:Statements", "write": "free", "sort": "{field:month}"}}`), 0o600)
	sk, err := LoadSkill(rs.Paths.Home, "statement")
	if err != nil {
		t.Fatal(err)
	}
	rd := thread.Reader{Session: thread.Session{ID: thread.NewID()}, Label: "statement", Skill: "statement"}
	dl := browser.Downloads(rs.Paths, rd.Session.ID)
	os.MkdirAll(dl, 0o700)
	os.WriteFile(filepath.Join(dl, "s.pdf"), []byte("%PDF"), 0o600)
	if _, err := rs.deliver(context.Background(), bike, rd, &sk, "Done.\n```form\n{\"statement\": \"s.pdf\", \"month\": \"2026-11\"}\n```", false); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(root, "Statements", "2026-11", "s.pdf")); err != nil || string(b) != "%PDF" {
		t.Errorf("on the drive: %q %v; said %q", b, err, ps.all[len(ps.all)-1].Text)
	}
	if n := len(f.Calls(t)); n != 0 {
		t.Errorf("%d runs", n)
	}
}
