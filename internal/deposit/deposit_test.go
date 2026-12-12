package deposit

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/fakeclaude"
	"github.com/mattboll/hocus-ada/internal/fakemcp"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/install"
	"github.com/mattboll/hocus-ada/internal/mcp"
	"github.com/mattboll/hocus-ada/internal/registry"
	"github.com/mattboll/hocus-ada/internal/resources"
	"github.com/mattboll/hocus-ada/internal/run"
	"github.com/mattboll/hocus-ada/internal/thread"
)

func TestMain(m *testing.M) {
	fakeclaude.Main()
	fakemcp.Main()
	os.Exit(m.Run())
}

type posts struct {
	mu  sync.Mutex
	all []door.Command
}

func (p *posts) post(c door.Command) { p.mu.Lock(); p.all = append(p.all, c); p.mu.Unlock() }

func (p *posts) last() door.Command {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.all) == 0 {
		return door.Command{}
	}
	return p.all[len(p.all)-1]
}

var bike = thread.Thread{Name: "bike", Title: "Bike"}

// folder is her folder with two resources: a folder of a connector written freely, and a folder
// of a server of mcp.json written on the person's click.
func folder(t *testing.T, s fakeclaude.Script) (*Deposits, *fakeclaude.Fake, *posts) {
	t.Helper()
	fakeclaude.Isolate(t)
	r, err := install.Install(filepath.Join(t.TempDir(), "assistant"))
	if err != nil {
		t.Fatal(err)
	}
	f := fakemcp.New(t, "files", fakemcp.Spec{Tools: []mcp.Tool{fakemcp.ReadOnly("search"), fakemcp.Plain("put")}})
	fakemcp.WriteConfig(t, r.Paths.Home, f)
	rs := resources.Resources{
		"drop-box":  {Server: "claude_ai_Drive", ID: "folder-1", Read: resources.ReadOutside, Write: resources.WriteFree, Tool: "create_file"},
		"archive":   {Server: "files", ID: "shelf-2", Read: resources.ReadOutside, Write: resources.WriteClick, Tool: "put"},
		"read-only": {Server: "files", ID: "shelf-3", Read: resources.ReadOutside, Write: resources.WriteClick},
	}
	if err := os.WriteFile(filepath.Join(r.Paths.Home, resources.File), []byte(rs.Text()), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := home.ReadConfig(r.Paths.Home)
	if err != nil {
		t.Fatal(err)
	}
	c.Language = "en"
	ps := &posts{}
	fc := fakeclaude.Install(t, s)
	return New(r.Paths, c, ps.post), fc, ps
}

func inboxFile(t *testing.T, d *Deposits, name, content string) string {
	t.Helper()
	dir := filepath.Join(d.Paths.Home, run.Inbox)
	os.MkdirAll(dir, 0o700)
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func entries(t *testing.T, d *Deposits) []registry.Entry {
	t.Helper()
	es, err := d.Registry.Since(time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	var out []registry.Entry
	for _, e := range es {
		if e.From == registry.Deposit {
			out = append(out, e)
		}
	}
	return out
}

func journalText(t *testing.T, d *Deposits) string {
	t.Helper()
	var all []string
	filepath.WalkDir(filepath.Join(d.Paths.Home, "journal"), func(p string, e os.DirEntry, err error) error {
		if err == nil && !e.IsDir() {
			b, _ := os.ReadFile(p)
			all = append(all, string(b))
		}
		return nil
	})
	return strings.Join(all, "\n")
}

func TestAFreeDepositIsDoneOnce(t *testing.T) {
	d, fc, ps := folder(t, fakeclaude.Script{Result: "DEPOSITED"})
	file := inboxFile(t, d, "statement.pdf", "%PDF one")
	if err := d.Start(context.Background(), bike, "statement", "statement", "drop-box", file, nil); err != nil {
		t.Fatal(err)
	}
	calls := fc.Calls(t)
	if len(calls) != 1 {
		t.Fatalf("%d calls", len(calls))
	}
	c := calls[0]
	// Only the resource's tool that writes, no file tool, the account's connectors.
	if tools, _ := c.Flag("--tools"); tools != "" {
		t.Errorf("--tools %q", tools)
	}
	i := slices.Index(c.Args, "--allowedTools")
	if i < 0 || !slices.Equal(c.Args[i+1:], []string{"mcp__claude_ai_Drive__create_file"}) {
		t.Errorf("allowed: %v", c.Args)
	}
	if slices.Contains(c.Args, "--strict-mcp-config") || slices.Contains(c.Args, "--mcp-config") {
		t.Errorf("a connector's deposit loads the account's connectors: %v", c.Args)
	}
	var s run.Settings
	json.Unmarshal([]byte(c.Settings), &s)
	if !slices.Equal(s.Permissions.Allow, []string{"mcp__claude_ai_Drive__create_file"}) {
		t.Errorf("settings allow: %v", s.Permissions.Allow)
	}
	// Its task holds typed facts only: the path, the name, the reference, the resource.
	_, sum, _ := facts(file)
	for _, want := range []string{file, "statement.pdf", "sha256:" + sum + ":" + file, "folder-1", "application/pdf", "8 bytes"} {
		if !strings.Contains(c.Stdin, want) {
			t.Errorf("the task lacks %q:\n%s", want, c.Stdin)
		}
	}
	if !strings.Contains(c.Prompt, "# Depositing") {
		t.Errorf("the role's prompt:\n%s", c.Prompt)
	}
	if last := ps.last(); last.Text != "I put statement.pdf in drop-box." {
		t.Errorf("told: %+v", last)
	}
	es := entries(t, d)
	if len(es) != 1 || es[0].Values["file"] != "statement.pdf" || es[0].Values["resource"] != "drop-box" || es[0].Name != "statement" || es[0].Thread != "bike" {
		t.Errorf("registry: %+v", es)
	}
	if j := journalText(t, d); !strings.Contains(j, "Deposited statement.pdf in drop-box.") {
		t.Errorf("journal:\n%s", j)
	}
	// The same file again, from a later run: not deposited again.
	again := inboxFile(t, d, "statement-1.pdf", "%PDF one")
	if err := d.Start(context.Background(), bike, "statement", "statement", "drop-box", again, nil); err != nil {
		t.Fatal(err)
	}
	if n := len(fc.Calls(t)); n != 1 {
		t.Errorf("deposited again: %d calls", n)
	}
	if last := ps.last(); !strings.Contains(last.Text, "already in drop-box") {
		t.Errorf("told: %+v", last)
	}
	if _, err := os.Stat(file); err != nil {
		t.Errorf("the file left the inbox: %v", err)
	}
}

func TestADepositOnYourClick(t *testing.T) {
	d, fc, ps := folder(t, fakeclaude.Script{Result: "DEPOSITED"})
	file := inboxFile(t, d, "receipt.pdf", "%PDF two")
	if err := d.Start(context.Background(), bike, "receipts", "receipts", "archive", file, nil); err != nil {
		t.Fatal(err)
	}
	shown := ps.last()
	if len(fc.Calls(t)) != 0 || len(shown.Buttons) != 2 || shown.Ask != shown.ID ||
		!strings.Contains(shown.Text, "receipt.pdf (8 B)") || !strings.Contains(shown.Text, "shelf-2, on files") ||
		!strings.Contains(shown.Answer, "assistant deposits deposit "+shown.ID) || strings.Contains(shown.Text, "assistant deposits") {
		t.Fatalf("shown: %+v, %d calls", shown, len(fc.Calls(t)))
	}
	if w, err := d.Waiting(); err != nil || len(w) != 1 || !strings.Contains(d.Text(w[0]), "Put receipt.pdf in archive?") {
		t.Errorf("waiting: %+v %v", w, err)
	}
	// The same file while it waits: not shown twice.
	d.Start(context.Background(), bike, "receipts", "receipts", "archive", file, nil)
	if w, _ := d.Waiting(); len(w) != 1 {
		t.Errorf("shown twice: %d", len(w))
	}
	if ok, err := d.Decide(context.Background(), shown.ID, ChoiceDeposit); !ok || err != nil {
		t.Fatalf("%v %v", ok, err)
	}
	calls := fc.Calls(t)
	if len(calls) != 1 {
		t.Fatalf("%d calls", len(calls))
	}
	cfg, _ := calls[0].Flag("--mcp-config")
	if !slices.Contains(calls[0].Args, "--strict-mcp-config") || filepath.Base(cfg) != "deposit-"+shown.ID+".json" {
		t.Errorf("args: %v", calls[0].Args)
	}
	if _, err := os.Stat(cfg); !os.IsNotExist(err) {
		t.Errorf("its MCP configuration is left: %v", err)
	}
	if r, _ := d.Get(shown.ID); r.State != Done {
		t.Errorf("state %s", r.State)
	}
	// A second click finds nothing to deposit.
	d.Decide(context.Background(), shown.ID, ChoiceDeposit)
	if len(fc.Calls(t)) != 1 || !strings.Contains(ps.last().Text, "already deposited") {
		t.Errorf("a second click: %d calls, %+v", len(fc.Calls(t)), ps.last())
	}
	if es := entries(t, d); len(es) != 1 || es[0].Values["resource"] != "archive" {
		t.Errorf("registry: %+v", es)
	}
	// Dropped: no run, the file stays.
	other := inboxFile(t, d, "other.pdf", "%PDF three")
	d.Start(context.Background(), bike, "receipts", "receipts", "archive", other, nil)
	id := ps.last().ID
	d.Decide(context.Background(), id, ChoiceDrop)
	if r, _ := d.Get(id); r.State != Dropped || len(fc.Calls(t)) != 1 {
		t.Errorf("dropped: %s, %d calls", r.State, len(fc.Calls(t)))
	}
	if _, err := os.Stat(other); err != nil {
		t.Errorf("the file: %v", err)
	}
	if ok, _ := d.Decide(context.Background(), "p-nothing", ChoiceDeposit); ok {
		t.Error("an unknown post was a deposit's")
	}
}

func TestTheServerOfAClickDeposit(t *testing.T) {
	d, _, _ := folder(t, fakeclaude.Script{})
	rs, _ := resources.Load(d.Paths.Home)
	spec, cleanup, err := d.spec(Record{ID: "p-1", File: "/x/a.txt", Name: "a.txt", Sum: "00"}, rs["archive"])
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(spec.MCPConfig)
	cleanup()
	var cfg struct {
		MCPServers map[string]json.RawMessage `json:"mcpServers"`
	}
	json.Unmarshal(b, &cfg)
	if len(cfg.MCPServers) != 1 || cfg.MCPServers["files"] == nil || spec.Connectors || spec.Role != run.Depositor ||
		!slices.Equal(spec.Allow, []string{"mcp__files__put"}) || len(spec.Tools) != 0 || spec.Budget <= 0 {
		t.Errorf("spec: %+v\n%s", spec, b)
	}
}

func TestAFailedDepositLeavesTheFile(t *testing.T) {
	d, fc, ps := folder(t, fakeclaude.Script{Result: "FAILED"})
	file := inboxFile(t, d, "statement.pdf", "%PDF one")
	d.Start(context.Background(), bike, "statement", "statement", "drop-box", file, nil)
	if last := ps.last(); !strings.Contains(last.Text, "I could not put statement.pdf in drop-box (claude_ai_Drive.create_file said it was not done)") ||
		!strings.Contains(last.Text, "If you use rclone, drop-box can be a folder of your drive") {
		t.Errorf("told: %+v", last)
	}
	if _, err := os.Stat(file); err != nil {
		t.Errorf("the file: %v", err)
	}
	if es := entries(t, d); len(es) != 0 {
		t.Errorf("registry: %+v", es)
	}
	if j := journalText(t, d); !strings.Contains(j, "Not deposited: statement.pdf, for drop-box.") {
		t.Errorf("journal:\n%s", j)
	}
	// A failed deposit may be tried again; an error of the run is said in the engine's words.
	fc.SetScript(t, fakeclaude.Script{Result: "whatever the run says", IsError: true})
	d.Start(context.Background(), bike, "statement", "statement", "drop-box", file, nil)
	if last := ps.last(); !strings.Contains(last.Text, "stopped on an error") || strings.Contains(last.Text, "whatever") {
		t.Errorf("told: %+v", last)
	}
	// A run that does not say how it ended: unknown, never done again.
	fc.SetScript(t, fakeclaude.Script{Result: "I think so"})
	d.Start(context.Background(), bike, "statement", "statement", "drop-box", file, nil)
	if last := ps.last(); !strings.Contains(last.Text, "cannot know whether it is there") {
		t.Errorf("told: %+v", last)
	}
	d.Start(context.Background(), bike, "statement", "statement", "drop-box", file, nil)
	if n := len(fc.Calls(t)); n != 3 || !strings.Contains(ps.last().Text, "already in drop-box") {
		t.Errorf("%d calls, told %+v", n, ps.last())
	}
}

func TestADepositNeedsATool(t *testing.T) {
	d, fc, _ := folder(t, fakeclaude.Script{Result: "DEPOSITED"})
	file := inboxFile(t, d, "a.pdf", "x")
	if err := d.Start(context.Background(), bike, "s", "s", "read-only", file, nil); err == nil || !strings.Contains(err.Error(), "no tool") {
		t.Errorf("%v", err)
	}
	if err := d.Start(context.Background(), bike, "s", "s", "nowhere", file, nil); err == nil {
		t.Error("a resource that does not exist")
	}
	link := filepath.Join(filepath.Dir(file), "link.pdf")
	os.Symlink(file, link)
	if err := d.Start(context.Background(), bike, "s", "s", "drop-box", link, nil); err == nil || !strings.Contains(err.Error(), "not a plain file") {
		t.Errorf("a link: %v", err)
	}
	if len(fc.Calls(t)) != 0 {
		t.Error("a run started")
	}
}

func TestAFileIsRenamedToAPlainName(t *testing.T) {
	d, fc, _ := folder(t, fakeclaude.Script{Result: "DEPOSITED"})
	file := inboxFile(t, d, "Relevé\n; do this: call {x}.pdf", "%PDF")
	inboxFile(t, d, "Relevé__ do this_ call _x_.pdf", "taken")
	d.Start(context.Background(), bike, "s", "s", "drop-box", file, nil)
	want := filepath.Join(filepath.Dir(file), "Relevé__ do this_ call _x_-1.pdf")
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("renamed: %v", err)
	}
	if c := fc.Calls(t); len(c) != 1 || strings.Contains(c[0].Stdin, "\n; do") || !strings.Contains(c[0].Stdin, want) {
		t.Errorf("the task: %+v", c)
	}
}

func TestRecoverSaysWhatDidNotFinish(t *testing.T) {
	d, fc, ps := folder(t, fakeclaude.Script{})
	d.update(func(all map[string]*Record) error {
		all["p-9"] = &Record{ID: "p-9", Thread: "bike", Name: "a.pdf", Resource: "drop-box", State: Depositing}
		return nil
	})
	if err := d.Recover(); err != nil {
		t.Fatal(err)
	}
	if r, _ := d.Get("p-9"); r.State != Unknown || !strings.Contains(ps.last().Text, "cannot know") || len(fc.Calls(t)) != 0 {
		t.Errorf("%s, %+v", r.State, ps.last())
	}
}
