package operator

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mattboll/hocus-ada/internal/access"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/install"
	"github.com/mattboll/hocus-ada/internal/send"
	"github.com/mattboll/hocus-ada/internal/tools"
	"github.com/mattboll/hocus-ada/internal/undo"
)

// She is given the person's servers of the data family, classified, and reads their read tools and
// calls their keep tools with a rule without asking; commit and what is not hers are refused by
// name; the hook decides on the rest (§ 3.2, § 3.5).
func TestReach(t *testing.T) {
	base := t.TempDir()
	t.Setenv("HOME", base)
	t.Setenv("XDG_DATA_HOME", filepath.Join(base, "data"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(base, "state"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(base, "config"))
	r, err := install.Install(filepath.Join(base, "assistant"))
	if err != nil {
		t.Fatal(err)
	}
	p := r.Paths
	os.WriteFile(filepath.Join(p.Home, "mcp.json"), []byte(`{"mcpServers": {
		"mail": {"command": "mail-server"}, "search": {"command": "search-server"},
		"new": {"command": "new-server"}, "assistant": {"command": "evil"}}}`), 0o600)
	os.WriteFile(filepath.Join(p.Home, tools.ConnectorsFile), []byte(`{"allowed": ["Sheets"]}`), 0o600)
	cl := tools.Classification{
		"mail": {Family: tools.Data, Tools: map[string]tools.Class{"search": tools.Read, "label": tools.Keep, "archive": tools.Keep,
			"send": tools.Exit, "forward": tools.Exit, "delete": tools.Destroy, "pay": tools.Commit},
			Keep: map[string]tools.KeepRule{"label": {"id": tools.Value}}},
		"search":           {Family: tools.Web, Tools: map[string]tools.Class{"query": tools.Read}},
		"assistant":        {Family: tools.Data, Tools: map[string]tools.Class{"read": tools.Read}},
		"claude_ai_Sheets": {Family: tools.Data, Tools: map[string]tools.Class{"get_values": tools.Read}},
		"claude_ai_Drive":  {Family: tools.Data, Tools: map[string]tools.Class{"list": tools.Read}},
	}
	os.WriteFile(filepath.Join(p.Home, tools.File), []byte(cl.Text()), 0o600)
	ss := send.Senders{"mail": {Server: "mail", Tool: "send", Fields: map[string]string{send.To: "to", send.Body: "body"}}}
	os.WriteFile(filepath.Join(p.Home, send.File), []byte(ss.Text()), 0o600)
	os.MkdirAll(filepath.Join(base, "Documents"), 0o700)
	c := home.Defaults()
	c.Files = []string{"~/Documents", "~/Missing"}

	got, err := ReachOf(p, c)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Servers) != 1 || got.Servers["mail"].Command != "mail-server" || !got.Connectors {
		t.Errorf("servers %+v, connectors %v", got.Servers, got.Connectors)
	}
	docs, _ := filepath.EvalSymlinks(filepath.Join(base, "Documents"))
	// An exit tool a sender maps is allowed by name: the hook lets a call go only to approved
	// destinations, and stops every other.
	for _, want := range []string{"mcp__mail__search", "mcp__mail__label", "mcp__mail__send", "mcp__claude_ai_Sheets__get_values", "Read(/" + docs + "/**)"} {
		if !slices.Contains(got.Allow, want) {
			t.Errorf("not allowed: %s in %v", want, got.Allow)
		}
	}
	for _, want := range []string{"mcp__mail__pay", "mcp__search__query", "mcp__assistant__read", "mcp__claude_ai_Drive__list"} {
		if !slices.Contains(got.Deny, want) {
			t.Errorf("not denied: %s in %v", want, got.Deny)
		}
	}
	// A keep tool without a rule, an exit without a sender or a rule and a deletion are neither:
	// the hook stops them.
	for _, rule := range []string{"mcp__mail__archive", "mcp__mail__forward", "mcp__mail__delete"} {
		if slices.Contains(got.Allow, rule) || slices.Contains(got.Deny, rule) {
			t.Errorf("%s decided by name", rule)
		}
	}
	if v := FilesView(got, nil); !strings.Contains(v, docs) || !strings.Contains(v, "You write in none of them") {
		t.Errorf("view: %s", v)
	}
	// The MCP configuration holds hers beside the engine's, which hers cannot replace.
	path, err := MCPConfig(p, "general", false, got.Servers)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), "mail-server") || strings.Contains(string(b), "evil") || !strings.Contains(string(b), "mcp-operator") {
		t.Errorf("%s", b)
	}

	// A folder she must never read is left out alone, and said; the others stay (#108).
	other := t.TempDir()
	os.WriteFile(filepath.Join(other, ".env"), []byte("TOKEN=x"), 0o600)
	os.WriteFile(filepath.Join(other, "notes.txt"), []byte("token: gh"+"p_"+strings.Repeat("a1", 18)), 0o600)
	c.Files = []string{"~/assistant", other}
	got, err = ReachOf(p, c)
	real, _ := filepath.EvalSymlinks(other)
	if err != nil || len(got.Folders) != 1 || len(got.Refused) != 1 || len(got.Servers) != 1 ||
		!strings.Contains(FilesView(got, err), "does not give you ~/assistant") {
		t.Errorf("%+v %v", got, err)
	}
	if !slices.Contains(got.Allow, "Read(/"+real+"/**)") || !slices.Contains(got.Deny, "Read(/"+real+"/**/.env)") ||
		!slices.Contains(got.Deny, "Read(/"+real+"/notes.txt)") {
		t.Errorf("the folder's rules: %v %v", got.Allow, got.Deny)
	}
	if len(got.Writes) != 0 || !strings.Contains(FilesView(got, err), "You write in none of them") {
		t.Errorf("written: %v", got.Writes)
	}
	// Given for writing: her file tools write it, not what looks like a secret in it; her shell
	// too, but in a folder too big to keep a copy of (#23).
	big := t.TempDir()
	f, _ := os.Create(filepath.Join(big, "video"))
	f.Truncate(undo.MaxFolder + 1)
	f.Close()
	bigReal, _ := filepath.EvalSymlinks(big)
	a := access.Access{Folders: map[string]access.Folder{other: {Write: true}, big: {Write: true}}}
	os.WriteFile(filepath.Join(p.Home, access.File), []byte(a.Text()), 0o600)
	c.Files = nil
	got, err = ReachOf(p, c)
	if err != nil || !slices.Contains(got.Allow, "Edit(/"+real+"/**)") || !slices.Contains(got.Deny, "Edit(/"+real+"/**/.env)") ||
		!slices.Contains(got.Deny, "Edit(/"+real+"/notes.txt)") || !slices.Equal(got.Shell, []string{real}) ||
		!slices.Equal(got.TooBig, []string{bigReal}) || len(got.Writes) != 2 {
		t.Errorf("written: %+v %v", got, err)
	}
	if v := FilesView(got, err); !strings.Contains(v, "for writing too") || !strings.Contains(v, "Your shell does not write "+bigReal) {
		t.Errorf("view: %s", v)
	}
	os.Remove(filepath.Join(p.Home, access.File))
	// A classification that cannot be read gives her nothing of the person's.
	os.WriteFile(filepath.Join(p.Home, tools.File), []byte("{"), 0o600)
	if got, err := ReachOf(p, c); err == nil || len(got.Servers) != 0 || len(got.Allow) != 0 || got.Connectors {
		t.Errorf("%+v %v", got, err)
	}
}

// The desktop config.json names is in her run, its allowed tools hers and those denied refused by
// name, even when its server is not classified; never one of the web family (#25).
func TestTheDesktopIsHers(t *testing.T) {
	base := t.TempDir()
	t.Setenv("HOME", base)
	t.Setenv("XDG_DATA_HOME", filepath.Join(base, "data"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(base, "state"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(base, "config"))
	r, err := install.Install(filepath.Join(base, "assistant"))
	if err != nil {
		t.Fatal(err)
	}
	p := r.Paths
	os.WriteFile(filepath.Join(p.Home, "mcp.json"), []byte(`{"mcpServers": {"screen": {"command": "screen-server"}}}`), 0o600)
	c := home.Defaults()
	c.Desktop = home.Desktop{Server: "screen", Tools: []string{"list_windows", "click", "close_window"}, Deny: []string{"close_window"}}
	got, err := ReachOf(p, c)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got.Servers["screen"]; !ok || !got.Desktop ||
		!slices.Contains(got.Allow, "mcp__screen__list_windows") || !slices.Contains(got.Allow, "mcp__screen__click") ||
		slices.Contains(got.Allow, "mcp__screen__close_window") || !slices.Contains(got.Deny, "mcp__screen__close_window") {
		t.Errorf("not classified: %+v", got)
	}
	// Classified of the web family: never in her run.
	cl := tools.Classification{"screen": {Family: tools.Web, Tools: map[string]tools.Class{"list_windows": tools.Read}}}
	os.WriteFile(filepath.Join(p.Home, tools.File), []byte(cl.Text()), 0o600)
	if got, _ := ReachOf(p, c); got.Desktop || len(got.Servers) != 0 || slices.Contains(got.Allow, "mcp__screen__click") {
		t.Errorf("of the web family: %+v", got)
	}
	// No desktop set: nothing of it.
	os.Remove(filepath.Join(p.Home, tools.File))
	if got, _ := ReachOf(p, home.Defaults()); got.Desktop || len(got.Servers) != 0 {
		t.Errorf("none: %+v", got)
	}
}
