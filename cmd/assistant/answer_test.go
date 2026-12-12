package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/browser"
	"github.com/mattboll/hocus-ada/internal/deposit"
	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/fakeclaude"
	"github.com/mattboll/hocus-ada/internal/fakemcp"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/mcp"
	"github.com/mattboll/hocus-ada/internal/reader"
	"github.com/mattboll/hocus-ada/internal/resources"
	"github.com/mattboll/hocus-ada/internal/rights"
	"github.com/mattboll/hocus-ada/internal/thread"
)

func answerFolder(t *testing.T) (string, home.Paths, home.Config) {
	t.Helper()
	fakeclaude.Isolate(t)
	t.Setenv("LANG", "C")
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	dir := filepath.Join(t.TempDir(), "assistant")
	if code, _, e := call("install", dir); code != 0 {
		t.Fatal(e)
	}
	p, c, err := open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return dir, p, c
}

func TestDepositsFromTheCommandLine(t *testing.T) {
	dir, p, c := answerFolder(t)
	fc := fakeclaude.Install(t, fakeclaude.Script{Result: "DEPOSITED"})
	rs := resources.Resources{"shelf": {Server: "claude_ai_Drive", ID: "folder-1", Read: resources.ReadOutside, Write: resources.WriteClick, Tool: "create_file"}}
	os.WriteFile(filepath.Join(p.Home, resources.File), []byte(rs.Text()), 0o600)
	os.MkdirAll(filepath.Join(p.Home, "inbox"), 0o700)
	var ids []string
	d := deposit.New(p, c, func(cmd door.Command) { ids = append(ids, cmd.ID) })
	th := thread.Thread{Name: door.General, Title: "General"}
	for _, name := range []string{"a.pdf", "b.pdf"} {
		file := filepath.Join(p.Home, "inbox", name)
		os.WriteFile(file, []byte(name), 0o600)
		if err := d.Start(context.Background(), th, "s", "s", "shelf", file, nil); err != nil {
			t.Fatal(err)
		}
	}
	if _, out, _ := call("deposits", dir); !strings.Contains(out, "Put a.pdf in shelf?") || !strings.Contains(out, "assistant deposits deposit "+ids[0]) || !strings.Contains(out, "b.pdf") {
		t.Errorf("list:\n%s", out)
	}
	for _, bad := range [][]string{{"deposits", "deposit", "../x", dir}, {"deposits", "send", ids[0], dir}} {
		if code, _, _ := call(bad...); code != 2 {
			t.Errorf("%v: %d", bad, code)
		}
	}
	if code, out, e := call("deposits", "deposit", ids[0], dir); code != 0 || !strings.Contains(out, "done") {
		t.Errorf("deposit: %d %q %q", code, out, e)
	}
	if code, _, e := call("deposits", "deposit", ids[0], dir); code != 1 || !strings.Contains(e, "no deposit waiting") {
		t.Errorf("twice: %d %q", code, e)
	}
	if code, out, _ := call("deposits", "drop", ids[1], dir); code != 0 || !strings.Contains(out, "dropped") {
		t.Errorf("drop: %q", out)
	}
	if n := len(fc.Calls(t)); n != 1 {
		t.Errorf("%d runs", n)
	}
	if _, out, _ := call("deposits", dir); !strings.Contains(out, "No deposit waiting") {
		t.Errorf("after: %q", out)
	}
}

func TestRightsFromTheCommandLine(t *testing.T) {
	dir, p, c := answerFolder(t)
	fc := fakeclaude.Install(t, fakeclaude.Script{Result: "Noted, I write shorter now."})
	r := rights.New(p, c, func(door.Command) {})
	th := thread.Thread{Name: door.General, Title: "General"}
	yes, err := r.Propose(th, rights.Proposal{Kind: rights.Style, Content: "Short and warm."})
	if err != nil {
		t.Fatal(err)
	}
	if _, out, _ := call("rights", dir); !strings.Contains(out, "+ Short and warm.") || !strings.Contains(out, "assistant rights yes "+yes.ID) {
		t.Errorf("list:\n%s", out)
	}
	if code, out, e := call("rights", "yes", yes.ID, dir); code != 0 || !strings.Contains(out, "accepted") {
		t.Errorf("yes: %d %q %q", code, out, e)
	}
	if b, _ := os.ReadFile(filepath.Join(p.Home, reader.StyleFile)); !strings.Contains(string(b), "Short and warm.") {
		t.Errorf("not written: %q", b)
	}
	if code, _, _ := call("rights", "no", yes.ID, dir); code != 1 {
		t.Error("answered twice")
	}
	// The file changes after it was shown: a yes writes nothing.
	later, _ := r.Propose(th, rights.Proposal{Kind: rights.Style, Content: "Formal."})
	os.WriteFile(filepath.Join(p.Home, reader.StyleFile), []byte("By hand.\n"), 0o600)
	if code, out, _ := call("rights", "yes", later.ID, dir); code != 0 || !strings.Contains(out, "outdated") {
		t.Errorf("outdated: %q", out)
	}
	if b, _ := os.ReadFile(filepath.Join(p.Home, reader.StyleFile)); string(b) != "By hand.\n" {
		t.Errorf("an outdated proposal was written: %q", b)
	}
	if code, _, _ := call("rights", "yes", "../x", dir); code != 2 {
		t.Error("an id with a path")
	}
	// A proposal in words; its exact difference on demand, and in the JSON (#72).
	dest, err := r.Propose(th, rights.Proposal{Kind: rights.Destination, Content: `{"address": "accountant@firm.example"}`})
	if err != nil {
		t.Fatal(err)
	}
	if _, out, _ := call("rights", dir); !strings.Contains(out, "accountant@firm.example") || strings.Contains(out, `"addresses"`) ||
		!strings.Contains(out, "assistant rights show "+dest.ID) {
		t.Errorf("list in words:\n%s", out)
	}
	if code, out, e := call("rights", "show", dest.ID, dir); code != 0 || !strings.Contains(out, "settings/destinations.json") ||
		!strings.Contains(out, `+   "addresses": [`) || !strings.Contains(out, `+     "accountant@firm.example"`) {
		t.Errorf("show: %d %q %q", code, out, e)
	}
	if code, _, _ := call("rights", "show", "p-0000000000000000", dir); code != 1 {
		t.Error("show of a proposal that does not exist")
	}
	if code, _, _ := call("rights", "show", "../x", dir); code != 2 {
		t.Error("show of an id with a path")
	}
	code, out, _ := call("rights", "--json", dir)
	var listed []struct{ ID, Kind, Text, Diff string }
	if err := json.Unmarshal([]byte(out), &listed); code != 0 || err != nil || len(listed) != 1 || listed[0].ID != dest.ID ||
		listed[0].Kind != "destination" || !strings.Contains(listed[0].Diff, `+   "addresses": [`) || strings.Contains(listed[0].Text, `"addresses"`) {
		t.Errorf("json: %d %v %s", code, err, out)
	}
	// Each answer is hers to learn at once: one turn of hers after each, in the proposal's thread (#76).
	calls := fc.Calls(t)
	if len(calls) != 2 || !strings.Contains(calls[0].Stdin, "The person accepted your proposal") ||
		!strings.Contains(calls[1].Stdin, "the file had changed since you proposed it") {
		t.Errorf("her turns: %d", len(calls))
	}
}

func TestApproveFromTheCommandLine(t *testing.T) {
	dir, p, c := answerFolder(t)
	if code, _, e := call("approve", dir); code != 1 || !strings.Contains(e, "not running") {
		t.Errorf("without the service: %d %q", code, e)
	}
	svc := &door.Service{Paths: p, Config: c, Outbox: door.OpenOutbox(p.State), Notify: func(door.Command) bool { return true }}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go svc.Run(ctx)
	go svc.ServeAsks(ctx, 5*time.Second)
	time.Sleep(100 * time.Millisecond)
	if _, out, _ := call("approve", dir); !strings.Contains(out, "No approval waiting") {
		t.Errorf("none: %q", out)
	}
	var wg sync.WaitGroup
	var decision map[string]any
	wg.Add(1)
	go func() {
		defer wg.Done()
		decision = askThroughMCP(t, door.AskSocket(p), map[string]any{"tool_name": "Bash", "input": map[string]any{"command": "make build"}})
	}()
	var id string
	for i := 0; i < 100 && id == ""; i++ {
		time.Sleep(20 * time.Millisecond)
		if asks, _ := door.WaitingAsks(door.AskSocket(p)); len(asks) == 1 {
			id = asks[0].ID
		}
	}
	if _, out, _ := call("approve", dir); !strings.Contains(out, "make build") || !strings.Contains(out, id) {
		t.Errorf("list: %q", out)
	}
	if code, _, _ := call("approve", "yes", "x", dir); code != 2 {
		t.Error("a bad id")
	}
	if code, out, e := call("approve", "no", id, dir); code != 0 || !strings.Contains(out, "no") {
		t.Errorf("no: %d %q %q", code, out, e)
	}
	wg.Wait()
	if decision["behavior"] != "deny" {
		t.Errorf("decision: %v", decision)
	}
	if code, _, e := call("approve", "yes", id, dir); code != 1 || !strings.Contains(e, "no approval waiting") {
		t.Errorf("twice: %d %q", code, e)
	}
}

// askThroughMCP calls the approval tool of the engine's MCP server, as Claude Code does.
func askThroughMCP(t *testing.T, socket string, args map[string]any) map[string]any {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	go door.MCPAsk(inR, outW, socket, "")
	enc := json.NewEncoder(inW)
	sc := bufio.NewScanner(outR)
	enc.Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"protocolVersion": "2025-06-18"}})
	sc.Scan()
	enc.Encode(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
	enc.Encode(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": map[string]any{"name": "ask", "arguments": args}})
	sc.Scan()
	inW.Close()
	var r struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	json.Unmarshal(sc.Bytes(), &r)
	var d map[string]any
	if len(r.Result.Content) > 0 {
		json.Unmarshal([]byte(r.Result.Content[0].Text), &d)
	}
	return d
}

func TestBrowserLogin(t *testing.T) {
	dir, p, _ := answerFolder(t)
	var ran []string
	runBrowser = func(args []string, _, _ io.Writer) error { ran = args; return nil }
	defer func() { runBrowser = func([]string, io.Writer, io.Writer) error { return nil } }()
	if code, _, _ := call("browser", "login", "file:///etc/passwd", dir); code != 2 {
		t.Error("not a site")
	}
	if code, _, e := call("browser", "login", "https://account.example.com/login", dir); code != 0 {
		t.Fatalf("login: %d %q", code, e)
	}
	profile := filepath.Join(p.Browser, p.ID)
	if strings.Join(ran, " ") != "npx playwright open --browser chromium --user-data-dir "+profile+" https://account.example.com/login" {
		t.Errorf("ran: %v", ran)
	}
	if info, err := os.Stat(profile); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("profile: %v %v", info, err)
	}
	if _, out, _ := call("browser", dir); !strings.Contains(out, profile+" (free)") || !strings.Contains(out, "browser_navigate") ||
		!strings.Contains(out, "Refused by name: browser_evaluate") || strings.Contains(out, "engine's proxy") {
		t.Errorf("status: %q", out)
	}
}

// writeBrowser sets the browser of config.json in the folder dir.
func writeBrowser(t *testing.T, dir string, b home.Browser) {
	t.Helper()
	data, _ := json.Marshal(map[string]any{"browser": b})
	if err := os.WriteFile(filepath.Join(dir, "config.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := home.ReadConfig(dir); err != nil {
		t.Fatal(err)
	}
}

func TestThePersonsOwnBrowser(t *testing.T) {
	dir, p, _ := answerFolder(t)
	ran := false
	runBrowser = func([]string, io.Writer, io.Writer) error { ran = true; return nil }
	defer func() { runBrowser = func([]string, io.Writer, io.Writer) error { return nil } }()
	writeBrowser(t, p.Home, home.Browser{Command: []string{"browser-mcp"}, Tools: []string{"navigate"}, Deny: []string{"evaluate"},
		Without: []string{home.WithoutProxy, home.WithoutProfile}, Downloads: "/srv/downloads"})
	code, out, e := call("browser", "login", "https://account.example.com/", dir)
	if code != 0 || ran || !strings.Contains(out, "in your own browser") {
		t.Errorf("login: %d %q %q, ran %v", code, out, e, ran)
	}
	if _, err := os.Stat(filepath.Join(p.Browser, p.ID)); err == nil {
		t.Error("a profile was made")
	}
	_, out, _ = call("browser", dir)
	for _, want := range []string{"yours, no profile", "Refused by name: evaluate", "Downloads: /srv/downloads", "without the engine's proxy", "Her browser is yours"} {
		if !strings.Contains(out, want) {
			t.Errorf("status lacks %q: %q", want, out)
		}
	}
}

func TestBrowserCheck(t *testing.T) {
	dir, p, _ := answerFolder(t)
	f := fakemcp.New(t, "browser", fakemcp.Spec{Tools: []mcp.Tool{fakemcp.Plain("navigate"), fakemcp.Plain("evaluate"), fakemcp.Plain("get-tabs")}})
	for k, v := range f.Server.Env {
		t.Setenv(k, v)
	}
	writeBrowser(t, p.Home, home.Browser{Command: []string{f.Server.Command, "--proxy", "{proxy}", "--out", "{downloads}", "--profile", "{profile}"},
		Login: []string{"open", "{profile}"}, Tools: []string{"navigate", "click"}, Deny: []string{"evaluate"}})
	code, out, e := call("browser", "check", dir)
	if code != 0 {
		t.Fatalf("%d %q", code, e)
	}
	for _, want := range []string{"allowed   navigate", "refused   evaluate", "neither   get-tabs", "missing   click", "1 tool(s) neither"} {
		if !strings.Contains(out, want) {
			t.Errorf("check lacks %q:\n%s", want, out)
		}
	}
	// Its browser freed, its temporary folder gone.
	if unlock, err := browser.Lock(p); err != nil {
		t.Errorf("still held: %v", err)
	} else {
		unlock()
	}
	if m, _ := filepath.Glob(filepath.Join(p.State, "browser-check-*")); len(m) != 0 {
		t.Errorf("left: %v", m)
	}
}

// The drafts and the uses an older engine left waiting are told once, in the general thread;
// nothing is deleted.
func TestTheOldCardsAreToldOnce(t *testing.T) {
	_, p, c := answerFolder(t)
	write := func(path, text string) {
		os.MkdirAll(filepath.Dir(path), 0o700)
		os.WriteFile(path, []byte(text), 0o600)
	}
	drafts := filepath.Join(p.State, "drafts", "drafts.json")
	write(drafts, `{"p-1": {"state": "waiting", "draft": {"subject": "SECRET"}}, "p-2": {"state": "sent"}}`)
	write(filepath.Join(p.State, "uses", "uses.json"), `{"p-3": {"state": "waiting"}, "p-4": {"state": "waiting"}}`)
	var posts []door.Command
	logger := log.New(io.Discard, "", 0)
	tellCardsDropped(p, c, func(cmd door.Command) { posts = append(posts, cmd) }, logger)
	if len(posts) != 1 || posts[0].Thread != door.General || !strings.Contains(posts[0].Text, "1 draft(s) and 2 change(s)") || strings.Contains(posts[0].Text, "SECRET") {
		t.Fatalf("posts: %+v", posts)
	}
	tellCardsDropped(p, c, func(cmd door.Command) { posts = append(posts, cmd) }, logger)
	if len(posts) != 1 {
		t.Errorf("told twice: %+v", posts)
	}
	if _, err := os.Stat(drafts); err != nil {
		t.Errorf("the drafts were deleted: %v", err)
	}
}
