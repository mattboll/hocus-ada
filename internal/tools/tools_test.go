package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/fakemcp"
	"github.com/mattboll/hocus-ada/internal/mcp"
)

func TestMain(m *testing.M) {
	fakemcp.Main()
	os.Exit(m.Run())
}

func TestTheProposalFollowsTheHints(t *testing.T) {
	home := t.TempDir()
	f := fakemcp.New(t, "files", fakemcp.Spec{Tools: []mcp.Tool{fakemcp.ReadOnly("search"), fakemcp.Destructive("delete"), fakemcp.Plain("move")}})
	fakemcp.WriteConfig(t, home, f)
	l := Lister{Home: home, State: t.TempDir()}
	now, err := l.List(context.Background(), "files")
	if err != nil {
		t.Fatal(err)
	}
	p := Propose(now)
	if p.Family != Data || p.Tools["search"] != Read || p.Tools["delete"] != Destroy || p.Tools["move"] != Exit {
		t.Errorf("proposal: %+v", p)
	}
	if err := p.Matches(now); err != nil {
		t.Error(err)
	}
	// A tool that appears after the click.
	f.Set(t, fakemcp.Spec{Tools: []mcp.Tool{fakemcp.ReadOnly("search"), fakemcp.Destructive("delete"), fakemcp.Plain("move"), fakemcp.ReadOnly("export")}})
	now, _ = l.List(context.Background(), "files")
	rows := p.Compare(now)
	want := []Row{{"delete", "destroy"}, {"export", NotClassified}, {"move", "exit"}, {"search", "read"}}
	if !slices.Equal(rows, want) {
		t.Errorf("rows: %v", rows)
	}
	allow, deny := p.Rules("files", now)
	if !slices.Equal(allow, []string{"mcp__files__search"}) || !slices.Equal(deny, []string{"mcp__files__delete", "mcp__files__export", "mcp__files__move"}) {
		t.Errorf("allow %v deny %v", allow, deny)
	}
	if p.Matches(now) == nil {
		t.Error("a classification without the new tool matches")
	}
	// A tool that left.
	f.Set(t, fakemcp.Spec{Tools: []mcp.Tool{fakemcp.ReadOnly("search")}})
	now, _ = l.List(context.Background(), "files")
	if rows := p.Compare(now); !slices.Contains(rows, Row{"move", Gone}) {
		t.Errorf("rows: %v", rows)
	}
	if _, err := l.List(context.Background(), "other"); err == nil {
		t.Error("a server that is not in mcp.json was listed")
	}
}

func TestTheFileIsChecked(t *testing.T) {
	good := `{"files": {"family": "data", "tools": {"search": "read", "delete": "write"}}}`
	c, err := Parse([]byte(good))
	if err != nil || c["files"].Tools["search"] != Read {
		t.Fatalf("%+v %v", c, err)
	}
	if back, err := Parse([]byte(c.Text())); err != nil || back.Text() != c.Text() {
		t.Errorf("round trip: %v", err)
	}
	// A file from before the five classes: write is read as exit, the strictest that acts, and
	// written back as exit.
	if c["files"].Tools["delete"] != Exit || !strings.Contains(c.Text(), `"delete": "exit"`) || strings.Contains(c.Text(), "write") {
		t.Errorf("the old write: %s", c.Text())
	}
	for _, cl := range Classes {
		if _, err := Parse([]byte(`{"files": {"family": "data", "tools": {"t": "` + string(cl) + `"}}}`)); err != nil {
			t.Errorf("%s: %v", cl, err)
		}
	}
	// She proposes in the five classes only.
	if _, err := ParseServer(`{"family": "data", "tools": {"send": "write"}}`); err == nil {
		t.Error("a proposal in the old write was taken")
	}
	if s, err := ParseServer(`{"family": "data", "tools": {"send": "exit", "pay": "commit"}}`); err != nil || s.Tools["pay"] != Commit {
		t.Errorf("%+v %v", s, err)
	}
	for _, bad := range []string{
		`{"files": {"family": "mail", "tools": {"search": "read"}}}`,
		`{"files": {"family": "data", "tools": {"search": "maybe"}}}`,
		`{"files": {"family": "data", "tools": {}}}`,
		`{"a b": {"family": "data", "tools": {"search": "read"}}}`,
		`{"a__b": {"family": "data", "tools": {"search": "read"}}}`,
		`{"files": {"family": "data", "tools": {"search": "read"}, "extra": 1}}`,
		`{"files": {"family": "data", "tools": {"se arch": "read"}}}`,
	} {
		if _, err := Parse([]byte(bad)); err == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
	if c, err := Load(t.TempDir()); err != nil || len(c) != 0 {
		t.Errorf("a missing file: %v %v", c, err)
	}
}

func TestConnectors(t *testing.T) {
	home, state := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(home, ConnectorsFile), []byte(`{"allowed": ["Shared Drive", "notes.app"]}`), 0o600)
	l := Lister{Home: home, State: state}
	servers, err := l.Servers()
	if err != nil || !slices.Equal(servers, []string{"claude_ai_Shared_Drive", "claude_ai_notes_app"}) {
		t.Fatalf("%v %v", servers, err)
	}
	if _, err := l.List(context.Background(), "claude_ai_Shared_Drive"); err == nil || !strings.Contains(err.Error(), "assistant tools connectors") {
		t.Errorf("before Claude Code announced anything: %v", err)
	}
	SaveAnnounced(state, time.Now(), []string{"Read", "mcp__claude_ai_Shared_Drive__search", "mcp__claude_ai_Shared_Drive__share",
		"mcp__claude_ai_Other__x", "mcp__files__search"})
	now, err := l.List(context.Background(), "claude_ai_Shared_Drive")
	if err != nil || len(now) != 2 || now[0].ReadOnly || now[1].ReadOnly {
		t.Errorf("%+v %v", now, err)
	}
	if p := Propose(now); p.Tools["search"] != Exit {
		t.Errorf("a connector's tool without hints: %+v", p)
	}
	if _, err := l.List(context.Background(), "claude_ai_Other"); err == nil {
		t.Error("a connector that is not allowed was listed")
	}
	// Claude Code announces the connectors connected when it is ready: one it did not announce
	// this time keeps its tools; one it announced is replaced.
	first, _ := LoadAnnounced(state)
	a, err := SaveAnnounced(state, time.Now(), []string{"mcp__claude_ai_Other__y", "mcp__claude_ai_Other__y"})
	if err != nil || len(a.Tools["claude_ai_Shared_Drive"]) != 2 || !a.Seen["claude_ai_Shared_Drive"].Equal(first.Seen["claude_ai_Shared_Drive"]) ||
		!slices.Equal(a.Tools["claude_ai_Other"], []string{"y"}) {
		t.Errorf("%+v %v", a, err)
	}
	if now, err := l.List(context.Background(), "claude_ai_Shared_Drive"); err != nil || len(now) != 2 {
		t.Errorf("a connector not announced this time: %+v %v", now, err)
	}
}

func TestTheOperatorSeesHerServers(t *testing.T) {
	home, state := t.TempDir(), t.TempDir()
	l := Lister{Home: home, State: state}
	if v := l.View(); !strings.Contains(v, "# Your servers") || !strings.Contains(v, "None yet.") {
		t.Errorf("no server:\n%s", v)
	}
	os.WriteFile(filepath.Join(home, ConnectorsFile), []byte(`{"allowed": ["Sheets", "Drive", "Mail"]}`), 0o600)
	os.WriteFile(filepath.Join(home, "mcp.json"), []byte(`{"mcpServers": {"files": {"command": "files-server"}}}`), 0o600)
	var many []string
	for i := range MaxShown + 5 {
		many = append(many, fmt.Sprintf("mcp__claude_ai_Drive__tool_%02d", i))
	}
	SaveAnnounced(state, time.Now(), append([]string{"mcp__claude_ai_Sheets__get_values", "mcp__claude_ai_Sheets__append_values",
		"mcp__claude_ai_Sheets__bad name"}, many...))
	c := Classification{"claude_ai_Drive": {Family: Data, Tools: map[string]Class{"tool_00": Read, "tool_01": Exit}}}
	os.MkdirAll(filepath.Join(home, "settings"), 0o700)
	os.WriteFile(filepath.Join(home, File), []byte(c.Text()), 0o600)
	v := l.View()
	for _, want := range []string{
		"- files (mcp.json, not classified): its tools are listed when you propose its classification",
		"- claude_ai_Sheets (connector, not classified): not classified: append_values, get_values\n",
		"- claude_ai_Drive (connector, data): read: tool_00; exit: tool_01; not classified: tool_02,",
		"; and 5 more\n",
		"- claude_ai_Mail (connector, not classified): its tools are not known yet",
		"Never ask the person",
	} {
		if !strings.Contains(v, want) {
			t.Errorf("lacks %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "bad name") || strings.Contains(v, "files-server") {
		t.Errorf("a name the engine does not check, or a command:\n%s", v)
	}
}

func TestKeepRules(t *testing.T) {
	good := `{"sheets": {"family": "data", "tools": {"update_values": "keep", "label": "keep", "get_values": "read"},
		"keep": {"update_values": {"sheet": "resource", "values": "value", "note": "text", "file": "path"}}}}`
	c, err := Parse([]byte(good))
	if err != nil {
		t.Fatal(err)
	}
	s := c["sheets"]
	if got := s.KeepShown("update_values"); got != "(file: path, note: text, sheet: resource, values: value)" {
		t.Errorf("shown: %s", got)
	}
	if got := s.KeepShown("label"); !strings.Contains(got, "no rule") {
		t.Errorf("shown: %s", got)
	}
	for _, bad := range []string{
		`{"s": {"family": "data", "tools": {"get": "read"}, "keep": {"get": {"a": "value"}}}}`,
		`{"s": {"family": "data", "tools": {"put": "keep"}, "keep": {"put": {}}}}`,
		`{"s": {"family": "data", "tools": {"put": "keep"}, "keep": {"put": {"a": "formula"}}}}`,
		`{"s": {"family": "data", "tools": {"put": "keep"}, "keep": {"put": {"a b": "value"}}}}`,
		`{"s": {"family": "data", "tools": {"put": "keep"}, "keep": {"other": {"a": "value"}}}}`,
	} {
		if _, err := Parse([]byte(bad)); err == nil {
			t.Errorf("accepted: %s", bad)
		}
	}
	// A rule names only arguments the tool has, when its schema is known.
	now := []Tool{{Name: "update_values", Args: []string{"file", "note", "sheet", "values"}}, {Name: "label"}, {Name: "get_values", Args: []string{}}}
	if err := s.Matches(now); err != nil {
		t.Error(err)
	}
	now[0].Args = []string{"sheet", "values"}
	if err := s.Matches(now); err == nil || !strings.Contains(err.Error(), "no argument") {
		t.Errorf("%v", err)
	}
	// A connector's tools come without their schema: its rule cannot be checked against it.
	now[0].Args = nil
	if err := s.Matches(now); err != nil {
		t.Error(err)
	}
	// The operator sees each keep tool's rule.
	home, state := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(home, ConnectorsFile), []byte(`{"allowed": ["Sheets"]}`), 0o600)
	SaveAnnounced(state, time.Now(), []string{"mcp__claude_ai_Sheets__update_values"})
	cs := Classification{"claude_ai_Sheets": {Family: Data, Tools: map[string]Class{"update_values": Keep},
		Keep: map[string]KeepRule{"update_values": {"values": Value}}}}
	os.MkdirAll(filepath.Join(home, "settings"), 0o700)
	os.WriteFile(filepath.Join(home, File), []byte(cs.Text()), 0o600)
	if v := (Lister{Home: home, State: state}).View(); !strings.Contains(v, "keep: update_values (values: value)") {
		t.Errorf("view:\n%s", v)
	}
}

// An exit tool may carry a rule only to say where its calls go: a resource argument (§ 3.5).
func TestAnExitToolsRuleNamesItsResource(t *testing.T) {
	ok := Server{Family: Data, Tools: map[string]Class{"append_values": Exit},
		Keep: map[string]KeepRule{"append_values": {"sheet": Resource, "values": Value}}}
	if err := ok.Check(); err != nil {
		t.Error(err)
	}
	for _, bad := range []Server{
		{Family: Data, Tools: map[string]Class{"fetch": Exit}, Keep: map[string]KeepRule{"fetch": {"url": Value}}},
		{Family: Data, Tools: map[string]Class{"delete": Destroy}, Keep: map[string]KeepRule{"delete": {"sheet": Resource}}},
		{Family: Data, Tools: map[string]Class{"list": Read}, Keep: map[string]KeepRule{"list": {"sheet": Resource}}},
	} {
		if err := bad.Check(); err == nil {
			t.Errorf("%+v was accepted", bad)
		}
	}
}

func TestAlwaysRule(t *testing.T) {
	silent := Tool{Name: "send", Silent: true, Args: []string{"body", "count", "to"}, Texts: []string{"body", "to"}}
	if r, ok := AlwaysRule(silent, json.RawMessage(`{"to": "a"}`)); !ok || r.String() != "body: text, count: value, to: text" {
		t.Errorf("from the schema: %v %v", r, ok)
	}
	if _, ok := AlwaysRule(Tool{Name: "send", Keeps: true, Args: []string{"to"}}, nil); ok {
		t.Error("a tool that says something of itself got an always rule")
	}
	conn := Tool{Name: "share_file", Silent: true}
	if r, ok := AlwaysRule(conn, json.RawMessage(`{"id": "f1", "emails": ["a@b"], "notify": true, "n": 3}`)); !ok || r.String() != "emails: text, id: text, n: value, notify: value" {
		t.Errorf("from the call: %v %v", r, ok)
	}
	if _, ok := AlwaysRule(conn, json.RawMessage(`{"a b": "x"}`)); ok {
		t.Error("an argument's name that cannot be in a rule")
	}
	if r, ok := AlwaysRule(conn, nil); !ok || len(r) != 0 {
		t.Errorf("no argument: %v %v", r, ok)
	}
}

func TestListed(t *testing.T) {
	state := t.TempDir()
	if _, ok := Listed(state, "mail", "send"); ok {
		t.Error("known before it was listed")
	}
	if err := SaveListed(state, "mail", []Tool{{Name: "send", Silent: true, Args: []string{"to"}}}); err != nil {
		t.Fatal(err)
	}
	if got, ok := Listed(state, "mail", "send"); !ok || !got.Silent || len(got.Args) != 1 {
		t.Errorf("%+v %v", got, ok)
	}
	if _, ok := Listed(state, "mail", "other"); ok {
		t.Error("a tool the server does not have")
	}
	if SaveListed(state, "../x", nil) == nil {
		t.Error("a server's name that is not one")
	}
}
