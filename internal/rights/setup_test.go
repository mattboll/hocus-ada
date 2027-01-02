package rights

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mattboll/hocus-ada/internal/fakemcp"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/mcp"
)

// A server she needs is a card: its name, the program the engine starts and what that does; on
// yes, mcp.json holds it beside the others, committed (#19).
func TestAServerOnYourClick(t *testing.T) {
	r, posts := setup(t)
	filesServer(t, r)
	p, err := r.Propose(bike, Proposal{Kind: Server, Name: "notes", Content: `{"command": "git", "args": ["--version"]}`, Why: "To read your notes."})
	if err != nil {
		t.Fatal(err)
	}
	post := (*posts)[len(*posts)-1]
	contains(t, post.Headline+"\n"+post.Text, []string{"Add the server notes", "To read your notes.", "Server: notes\n",
		"Command: git --version\n", "The engine starts this program with your rights"}, []string{"was"})
	if ok, err := r.Decide(p.ID, "yes"); !ok || err != nil {
		t.Fatalf("yes: %v %v", ok, err)
	}
	servers, err := mcp.Servers(r.Paths.Home)
	if err != nil || servers["notes"].Command != "git" || len(servers["notes"].Args) != 1 || servers["files"].Command == "" {
		t.Fatalf("mcp.json: %+v %v", servers, err)
	}
	if out, _ := exec.Command("git", "-C", r.Paths.Home, "status", "--porcelain", "--", "mcp.json").Output(); len(out) != 0 {
		t.Errorf("not committed: %s", out)
	}
	// Changed: the card says what it was.
	p, err = r.Propose(bike, Proposal{Kind: Server, Name: "notes", Content: `{"command": "git", "args": ["help"]}`})
	if err != nil {
		t.Fatal(err)
	}
	post = (*posts)[len(*posts)-1]
	contains(t, post.Headline+"\n"+post.Text, []string{"Change the server notes", "Command: git help (was: git --version)"}, nil)
	if ok, err := r.Decide(p.ID, "yes"); !ok || err != nil {
		t.Fatalf("yes: %v %v", ok, err)
	}
	// What is refused, and said why.
	for _, c := range []struct{ name, content, why string }{
		{"sh", `{"command": "bash", "args": ["-c", "anything"]}`, "a shell"},
		{"py", `{"command": "python3", "args": ["-c", "print(1)"]}`, "code in its arguments"},
		{"gone", `{"command": "no-such-program-here"}`, "not a program on this computer"},
		{"tok", `{"command": "git", "env": {"TOKEN": "x"}}`, "unknown field"},
		{"assistant", `{"command": "git"}`, "cannot be a server's name"},
		{"claude_ai_Mail", `{"command": "git"}`, "cannot be a server's name"},
		{"notes", `{"command": "git", "args": ["help"]}`, "changes nothing"},
	} {
		if _, err := r.Propose(bike, Proposal{Kind: Server, Name: c.name, Content: c.content}); err == nil || !strings.Contains(err.Error(), c.why) {
			t.Errorf("%s %s: %v, want %q", c.name, c.content, err, c.why)
		}
	}
}

// The desktop she drives is a card: the server and its tools, each one checked on the server;
// on yes, config.json holds it, every other setting kept (#19).
func TestTheDesktopOnYourClick(t *testing.T) {
	r, posts := setup(t)
	desk := fakemcp.New(t, "desk", fakemcp.Spec{Tools: []mcp.Tool{fakemcp.ReadOnly("list_windows"), fakemcp.Plain("click"), fakemcp.Plain("set_setting")}})
	fakemcp.WriteConfig(t, r.Paths.Home, desk)
	before, _ := os.ReadFile(filepath.Join(r.Paths.Home, "config.json"))
	var keys map[string]json.RawMessage
	json.Unmarshal(before, &keys)
	p, err := r.Propose(bike, Proposal{Kind: Desktop, Content: `{"server": "desk", "tools": ["list_windows", "click"], "deny": ["set_setting"]}`})
	if err != nil {
		t.Fatal(err)
	}
	post := (*posts)[len(*posts)-1]
	contains(t, post.Headline+"\n"+post.Text, []string{"Let her drive your desktop with desk", "Server: desk\n",
		"Tools: list_windows, click\n", "Refused: set_setting\n", "She drives your desktop with these tools"}, nil)
	if ok, err := r.Decide(p.ID, "yes"); !ok || err != nil {
		t.Fatalf("yes: %v %v", ok, err)
	}
	c, err := home.ReadConfig(r.Paths.Home)
	if err != nil || c.Desktop.Server != "desk" || !c.Desktop.Allows("click") || c.Desktop.Allows("set_setting") {
		t.Fatalf("config.json: %+v %v", c.Desktop, err)
	}
	after, _ := os.ReadFile(filepath.Join(r.Paths.Home, "config.json"))
	var now map[string]json.RawMessage
	json.Unmarshal(after, &now)
	for k := range keys {
		if _, ok := now[k]; !ok {
			t.Errorf("config.json lost %s", k)
		}
	}
	for _, c := range []struct{ content, why string }{
		{`{"server": "none", "tools": ["click"]}`, "not a server of mcp.json"},
		{`{"server": "desk", "tools": ["type"]}`, "has no tool type"},
		{`{"server": "desk", "tools": []}`, "name the desktop's tools"},
		{`{"server": "desk", "tools": ["click"], "apps": []}`, "unknown field"},
	} {
		if _, err := r.Propose(bike, Proposal{Kind: Desktop, Content: c.content}); err == nil || !strings.Contains(err.Error(), c.why) {
			t.Errorf("%s: %v, want %q", c.content, err, c.why)
		}
	}
}
