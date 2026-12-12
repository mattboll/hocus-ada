package rights

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mattboll/hocus-ada/internal/designate"
	"github.com/mattboll/hocus-ada/internal/fakemcp"
	"github.com/mattboll/hocus-ada/internal/mcp"
	"github.com/mattboll/hocus-ada/internal/project"
	"github.com/mattboll/hocus-ada/internal/resources"
	"github.com/mattboll/hocus-ada/internal/send"
	"github.com/mattboll/hocus-ada/internal/tools"
)

func TestMain(m *testing.M) {
	fakemcp.Main()
	os.Exit(m.Run())
}

func filesServer(t *testing.T, r *Rights, more ...mcp.Tool) *fakemcp.Fake {
	t.Helper()
	f := fakemcp.New(t, "files", fakemcp.Spec{Tools: append([]mcp.Tool{fakemcp.ReadOnly("search"), fakemcp.Destructive("delete"), fakemcp.Plain("move")}, more...)})
	fakemcp.WriteConfig(t, r.Paths.Home, f)
	return f
}

func TestToolsClassifiedOnYourClick(t *testing.T) {
	r, posts := setup(t)
	filesServer(t, r)
	p, err := r.Propose(bike, Proposal{Kind: Tools, Name: "files", From: FromEngine})
	if err != nil {
		t.Fatal(err)
	}
	text := (*posts)[0].Text
	for _, want := range []string{"What she may do with files", "What it reaches: your own data", "Read: she calls these without asking you\n  search\n",
		"can carry something out: shown to you before each call, unless every destination is approved\n  move\n", "Destroy, cannot be undone: shown to you before each call\n  delete\n",
		"The server says nothing of what these do: move. Each is proposed exit", "assistant rights show " + p.ID} {
		if !strings.Contains(text, want) {
			t.Errorf("the post lacks %q:\n%s", want, text)
		}
	}
	if ok, err := r.Decide(p.ID, "yes"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	c, err := tools.Load(r.Paths.Home)
	if err != nil || c["files"].Tools["search"] != tools.Read || c["files"].Tools["delete"] != tools.Destroy || c["files"].Tools["move"] != tools.Exit {
		t.Fatalf("%+v %v", c, err)
	}
	if out, _ := exec.Command("git", "-C", r.Paths.Home, "status", "--porcelain", "--", tools.File).Output(); len(out) != 0 {
		t.Errorf("not committed: %s", out)
	}
	if o, _ := r.Outcomes("bike"); len(o) != 0 {
		t.Errorf("the engine's proposal was told to the operator: %v", o)
	}
	// The same again changes nothing.
	if _, err := r.Propose(bike, Proposal{Kind: Tools, Name: "files"}); err == nil {
		t.Error("a proposal that changes nothing was shown")
	}
}

func TestACorrectionNamesTheToolsOfNow(t *testing.T) {
	r, posts := setup(t)
	f := filesServer(t, r)
	good := `{"family": "web", "tools": {"search": "read", "delete": "exit", "move": "read"}}`
	p, err := r.Propose(bike, Proposal{Kind: Tools, Name: "files", Content: good, Why: "move only reads, in this server."})
	if err != nil {
		t.Fatal(err)
	}
	// A tool appears between the proposal and the click: the classification written stays the
	// one shown, and the new tool is not in it.
	f.Set(t, fakemcp.Spec{Tools: []mcp.Tool{fakemcp.ReadOnly("search"), fakemcp.Destructive("delete"), fakemcp.Plain("move"), fakemcp.ReadOnly("export")}})
	r.Decide(p.ID, "yes")
	c, _ := tools.Load(r.Paths.Home)
	if c["files"].Family != tools.Web || c["files"].Tools["move"] != tools.Read || len(c["files"].Tools) != 3 {
		t.Errorf("%+v", c)
	}
	n := len(*posts)
	for _, bad := range []string{
		good, // export is not classified
		`{"family": "data", "tools": {"search": "read", "delete": "exit", "move": "exit", "export": "read", "gone": "read"}}`,
		`{"family": "data", "tools": {"search": "read", "delete": "maybe", "move": "exit", "export": "read"}}`,
		`not json`,
	} {
		if _, err := r.Propose(bike, Proposal{Kind: Tools, Name: "files", Content: bad}); err == nil {
			t.Errorf("%s was shown", bad)
		}
	}
	for _, server := range []string{"other", "a b", "../x"} {
		if _, err := r.Propose(bike, Proposal{Kind: Tools, Name: server}); err == nil {
			t.Errorf("the server %q was proposed", server)
		}
	}
	if len(*posts) != n {
		t.Errorf("posts: %+v", (*posts)[n:])
	}
	// A file edited by hand into something that does not parse is never overwritten.
	os.WriteFile(filepath.Join(r.Paths.Home, tools.File), []byte("{broken"), 0o600)
	if _, err := r.Propose(bike, Proposal{Kind: Tools, Name: "files"}); err == nil {
		t.Error("a broken file was going to be replaced")
	}
}

func TestASkillThroughAServerShowsItsTools(t *testing.T) {
	r, posts := setup(t)
	f := fakemcp.New(t, "feeds", fakemcp.Spec{Tools: []mcp.Tool{fakemcp.ReadOnly("search"), fakemcp.Destructive("delete"), fakemcp.Plain("move")}})
	g := fakemcp.New(t, "files", fakemcp.Spec{Tools: []mcp.Tool{fakemcp.ReadOnly("search")}})
	fakemcp.WriteConfig(t, r.Paths.Home, f, g)
	feedSkill := "description: sort the news the person points at\nreads: server feeds\nform:\n  item: id\n"
	if _, err := r.Propose(bike, Proposal{Kind: Skill, Name: "news-sort", Content: feedSkill}); err == nil {
		t.Error("a skill on a server not classified was shown")
	}
	p, _ := r.Propose(bike, Proposal{Kind: Tools, Name: "feeds", Content: `{"family": "web", "tools": {"search": "read", "delete": "destroy", "move": "exit"}}`})
	r.Decide(p.ID, "yes")
	if _, err := r.Propose(bike, Proposal{Kind: Skill, Name: "news-sort", Content: feedSkill}); err != nil {
		t.Fatal(err)
	}
	if text := (*posts)[len(*posts)-1].Text; !strings.Contains(text, "Through feeds, she may call: search") || strings.Contains(text, "delete") {
		t.Errorf("the post:\n%s", text)
	}
	// A skill of the person's data is refused: she reads it herself.
	p, _ = r.Propose(bike, Proposal{Kind: Tools, Name: "files"})
	r.Decide(p.ID, "yes")
	for _, content := range []string{
		"description: sort files\nreads: server files\nform:\n  file: id\n",
		"description: sort files\nreads: files ~/Documents/*.pdf\nform:\n  file: file\n",
	} {
		if _, err := r.Propose(bike, Proposal{Kind: Skill, Name: "file-sort", Content: content}); err == nil || !strings.Contains(err.Error(), "read yourself") {
			t.Errorf("a skill of the person's data: %v", err)
		}
	}
}

func TestAResourceOnYourClick(t *testing.T) {
	r, posts := setup(t)
	filesServer(t, r)
	entry := `{"server": "files", "id": "folder-42", "read": "outside", "write": "click"}`
	if _, err := r.Propose(bike, Proposal{Kind: Resource, Name: "shared-folder", Content: entry}); err == nil || !strings.Contains(err.Error(), "not classified") {
		t.Errorf("a resource on a server not classified: %v", err)
	}
	p, _ := r.Propose(bike, Proposal{Kind: Tools, Name: "files"})
	r.Decide(p.ID, "yes")
	p, err := r.Propose(bike, Proposal{Kind: Resource, Name: "shared-folder", Content: entry})
	if err != nil {
		t.Fatal(err)
	}
	if text := (*posts)[len(*posts)-1].Text; !strings.Contains(text, "A resource of yours that others edit too: shared-folder") || !strings.Contains(text, "Where: folder-42, on files\nHow she reads it: as outside content") {
		t.Errorf("the post:\n%s", text)
	}
	r.Decide(p.ID, "yes")
	rs, err := resources.Load(r.Paths.Home)
	if err != nil || rs["shared-folder"].ID != "folder-42" {
		t.Fatalf("%+v %v", rs, err)
	}
	if out, _ := exec.Command("git", "-C", r.Paths.Home, "status", "--porcelain", "--", resources.File).Output(); len(out) != 0 {
		t.Errorf("not committed: %s", out)
	}
	free := `{"server": "files", "id": "drop", "read": "outside", "write": "free", "tool": "move"}`
	p, err = r.Propose(bike, Proposal{Kind: Resource, Name: "drop-box", Content: free})
	if err != nil {
		t.Fatal(err)
	}
	if text := (*posts)[len(*posts)-1].Text; !strings.Contains(text, "Files a mission puts in it: go in without asking you\nThe tool that puts them in: move\n") {
		t.Errorf("the post:\n%s", text)
	}
	for content, why := range map[string]string{
		`{"server": "files", "id": "x", "read": "you", "write": "click", "use": ["search"]}`:    "no longer a setting",
		`{"server": "files", "id": "x", "read": "you", "write": "free"}`:                        "names the tool",
		`{"server": "files", "id": "x", "read": "outside", "write": "free"}`:                    "names the tool",
		`{"server": "files", "id": "x", "read": "outside", "write": "free", "tool": "search"}`:  "not classified keep or exit",
		`{"server": "files", "id": "x", "read": "outside", "write": "free", "tool": "nothing"}`: "not classified keep or exit",
		`{"server": "other", "id": "x", "read": "outside", "write": "free", "tool": "move"}`:    "not classified yet",
	} {
		if _, err := r.Propose(bike, Proposal{Kind: Resource, Name: "other", Content: content}); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%s: %v", content, err)
		}
	}
}

func TestADesignationIsTriedBeforeItIsShown(t *testing.T) {
	r, posts := setup(t)
	f := fakemcp.New(t, "files", fakemcp.Spec{Tools: []mcp.Tool{fakemcp.ReadOnly("search"), fakemcp.Plain("move")},
		Results: map[string]string{"search": `{"found": [{"key": "f-1", "title": "A TITLE", "parts": [{"id": "p-1"}]}, {"key": "bad key"}]}`}})
	fakemcp.WriteConfig(t, r.Paths.Home, f)
	p, _ := r.Propose(bike, Proposal{Kind: Tools, Name: "files"})
	r.Decide(p.ID, "yes")
	entry := `{"server": "files", "tool": "search", "arguments": {"tag": "to-file"}, "items": "found[]", "id": "key", "attachments": "parts[].id", "every": 10}`
	p, err := r.Propose(bike, Proposal{Kind: Designation, Name: "to-file", Content: entry})
	if err != nil {
		t.Fatal(err)
	}
	text := (*posts)[len(*posts)-1].Text
	if !strings.Contains(text, "A gesture to hand her things: to-file") || !strings.Contains(text, "Tried now: 1 item(s), 2 identifier(s) found, 1 dropped.") {
		t.Errorf("the post:\n%s", text)
	}
	// The last lines name the proposal's own id (p-…): the raw difference, and a door without buttons.
	shown, _, _ := strings.Cut(text, "\nThe exact difference")
	for _, not := range []string{"A TITLE", "f-1", "p-1"} {
		if strings.Contains(shown, not) {
			t.Errorf("the post shows what the tool answered: %q", not)
		}
	}
	r.Decide(p.ID, "yes")
	if ds, err := designate.Load(r.Paths.Home); err != nil || ds["to-file"].Every != 10 {
		t.Errorf("%+v %v", ds, err)
	}
	for content, why := range map[string]string{
		`{"server": "files", "tool": "move", "items": "found[]", "id": "key", "every": 10}`:   "not classified read",
		`{"server": "files", "tool": "search", "items": "other[]", "id": "key", "every": 10}`: "finds nothing",
		`{"server": "other", "tool": "search", "items": "found[]", "id": "key", "every": 10}`: "not classified",
		`{"server": "files", "tool": "search", "items": "found", "id": "key", "every": 10}`:   "ends with []",
	} {
		if _, err := r.Propose(bike, Proposal{Kind: Designation, Name: "other", Content: content}); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%s: %v", content, err)
		}
	}
}

func TestASenderOnYourClick(t *testing.T) {
	r, posts := setup(t)
	f := fakemcp.New(t, "mail", fakemcp.Spec{Tools: []mcp.Tool{fakemcp.ReadOnly("search"), fakemcp.Plain("send"), fakemcp.Plain("new")}})
	fakemcp.WriteConfig(t, r.Paths.Home, f)
	p, _ := r.Propose(bike, Proposal{Kind: Tools, Name: "mail", Content: `{"family": "data", "tools": {"search": "read", "send": "exit", "new": "exit"}}`})
	r.Decide(p.ID, "yes")
	entry := `{"server": "mail", "tool": "send", "fields": {"to": "recipients", "subject": "subject", "body": "text"}, "addresses": "comma", "arguments": {"format": "plain"}}`
	p, err := r.Propose(bike, Proposal{Kind: Sender, Name: "mail", Content: entry})
	if err != nil {
		t.Fatal(err)
	}
	text := (*posts)[len(*posts)-1].Text
	if !strings.Contains(text, "Where a sending tool's recipients are: mail") || !strings.Contains(text, "Sends through: mail · send\nTo goes in the argument recipients\n") || !strings.Contains(text, "A sender sends nothing itself") {
		t.Errorf("the post:\n%s", text)
	}
	r.Decide(p.ID, "yes")
	if ss, err := send.Load(r.Paths.Home); err != nil || ss["mail"].Fields["to"] != "recipients" || ss["mail"].Addresses != "comma" {
		t.Errorf("%+v %v", ss, err)
	}
	// A skill that drafts from the person's mail is refused: she reads it herself.
	if _, err := r.Propose(bike, Proposal{Kind: Skill, Name: "answer", Content: "description: answer\nreads: server mail\nsends: mail\nform:\n  done: yes/no\n"}); err == nil || !strings.Contains(err.Error(), "read yourself") {
		t.Errorf("a skill that drafts from the person's mail: %v", err)
	}
	for content, why := range map[string]string{
		`{"server": "mail", "tool": "search", "fields": {"to": "to", "body": "body"}}`:                         "classified read",
		`{"server": "mail", "tool": "other", "fields": {"to": "to", "body": "body"}}`:                          "not classified",
		`{"server": "other", "tool": "send", "fields": {"to": "to", "body": "body"}}`:                          "not classified yet",
		`{"server": "claude_ai_Mail", "tool": "send", "fields": {"to": "to", "body": "body"}}`:                 "connector",
		`{"server": "mail", "tool": "send", "fields": {"to": "to"}}`:                                           `"to" and "body"`,
		`{"server": "mail", "tool": "send", "fields": {"to": "to", "body": "body", "sign": "x"}}`:              "not a part of a draft",
		`{"server": "mail", "tool": "send", "fields": {"to": "a b", "body": "body"}}`:                          "not an argument",
		`{"server": "mail", "tool": "send", "fields": {"to": "x", "body": "x"}}`:                               "same argument",
		`{"server": "mail", "tool": "send", "fields": {"to": "to", "body": "body"}, "files_as": "url"}`:        "files_as",
		`{"server": "mail", "tool": "send", "fields": {"to": "to", "body": "body"}, "addresses": "semicolon"}`: "addresses",
		`{"server": "mail", "tool": "send", "fields": {"to": "to", "body": "body"}, "arguments": {"to": "x"}}`: "both a constant",
	} {
		if _, err := r.Propose(bike, Proposal{Kind: Sender, Name: "other", Content: content}); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%s: %v", content, err)
		}
	}
}

func TestAProjectOnYourClick(t *testing.T) {
	r, posts := setup(t)
	work := t.TempDir()
	os.MkdirAll(filepath.Join(work, ".git"), 0o700)
	entry := `{"path": "` + work + `", "branch": "main", "domains": ["github.com"], "commands": ["go test"], "allow": {"push": true, "pr": true, "comment": false, "merge": false}, "max_turns": 50, "minutes": 60, "budget": 2}`
	p, err := r.Propose(bike, Proposal{Kind: Project, Name: "app", Content: entry})
	if err != nil {
		t.Fatal(err)
	}
	text := (*posts)[len(*posts)-1].Text
	if !strings.Contains(text, "A project her agents may work in: app") || !strings.Contains(text, "Goes out without asking you: pushing a branch other than the default one, opening a pull or merge request\n") || !strings.Contains(text, "Never on the default branch") {
		t.Errorf("the post:\n%s", text)
	}
	r.Decide(p.ID, "yes")
	if ps, err := project.Load(r.Paths.Home); err != nil || ps["app"].Path != work || !ps["app"].Allow.PR {
		t.Errorf("%+v %v", ps, err)
	}
	for content, why := range map[string]string{
		`{"path": "` + r.Paths.Home + `", "branch": "main", "domains": [], "max_turns": 5, "minutes": 5, "budget": 1}`:                      "overlaps",
		`{"path": "` + work + `", "branch": "main", "domains": [], "commands": ["gh pr merge"], "max_turns": 5, "minutes": 5, "budget": 1}`: "reaches out",
	} {
		if _, err := r.Propose(bike, Proposal{Kind: Project, Name: "other", Content: content}); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%s: %v", content, err)
		}
	}
}
