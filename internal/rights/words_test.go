package rights

import (
	"strings"
	"testing"

	"github.com/mattboll/hocus-ada/internal/resources"
)

// shownOf is a proposal as the person would see it, from a fixed change: what the file held before,
// and what the proposal sets.
func shownOf(t *testing.T, r *Rights, p Proposal) string {
	t.Helper()
	p.ID = "p-0123456789abcdef"
	_, text := r.shown(p)
	return text
}

func contains(t *testing.T, text string, want, not []string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("lacks %q:\n%s", w, text)
		}
	}
	for _, n := range not {
		if strings.Contains(text, n) {
			t.Errorf("shows %q, which the proposal does not change:\n%s", n, text)
		}
	}
	if strings.Contains(text, "```") || strings.Contains(text, `": "`) {
		t.Errorf("a raw difference in a proposal in words:\n%s", text)
	}
}

func TestToolsInWords(t *testing.T) {
	r, _ := setup(t)
	before := `{
  "files": {"family": "data", "tools": {"search": "exit", "wipe": "destroy", "put": "keep", "old_tool": "exit"}, "keep": {"put": {"cell": "text"}}},
  "elsewhere": {"family": "data", "tools": {"secret_other_tool": "read"}}
}`
	content := `{"family": "web", "tools": {"search": "read", "put": "keep", "note": "keep", "share": "exit", "wipe": "destroy", "pay": "commit"},
		"keep": {"put": {"cell": "value", "sheet": "resource"}, "share": {"doc": "resource"}}}`
	text := shownOf(t, r, Proposal{Kind: Tools, Name: "files", Content: content, Before: before})
	contains(t, text, []string{
		"What she may do with files",
		"What it reaches: the open web (was: your own data)",
		"Read: she calls these without asking you\n  search (was: exit)\n",
		"\n  note (no rule: every call is shown to you; new), put (rule: cell: value, sheet: resource; was: rule: cell: text)\n",
		"Exit, can carry something out: shown to you before each call, unless every destination is approved\n  share (rule: doc: resource; new)\n",
		"Destroy, cannot be undone: shown to you before each call\n  wipe\n",
		"Commit, pays, confirms or cancels: never called\n  pay (new)\n",
		"No longer on the server, no longer classified: old_tool",
		"In a rule: value is a plain value, never a formula",
		"The exact difference to the file: assistant rights show p-0123456789abcdef",
	}, []string{"elsewhere", "secret_other_tool"})

	// The engine's own proposal says which tools the server said nothing of.
	text = shownOf(t, r, Proposal{Kind: Tools, Name: "files", Content: `{"family": "data", "tools": {"get_values": "exit"}}`,
		Note: "The server says nothing of what its tools do: each is proposed exit"})
	contains(t, text, []string{"Exit, can carry", "  get_values\n", "The server says nothing of what its tools do"}, []string{"(new)", "was"})
}

func TestAResourceInWords(t *testing.T) {
	r, _ := setup(t)
	before := `{
  "gifts": {"server": "sheets", "id": "old-id", "read": "outside", "write": "click"},
  "other-res": {"server": "sheets", "id": "other-secret", "read": "you", "write": "click"}
}`
	text := shownOf(t, r, Proposal{Kind: Resource, Name: "gifts", Before: before,
		Content: `{"server": "sheets", "id": "sheet-1", "read": "you", "write": "click"}`})
	contains(t, text, []string{
		"A resource she reads as yours: gifts. Say yes only if nobody else can edit it.",
		"Where: sheet-1, on sheets (was: old-id, on sheets)\n",
		"How she reads it: as your own words (was: as outside content, like a message from someone else)\n",
		"Files a mission puts in it: wait for your click\n",
		"A keep tool whose rule takes a resource may change it without asking you.",
	}, []string{"other-res", "other-secret"})

	text = shownOf(t, r, Proposal{Kind: Resource, Name: "drop", Content: `{"server": "files", "id": "folder-9", "read": "outside", "write": "free", "tool": "upload"}`})
	contains(t, text, []string{
		"A resource of yours that others edit too: drop.",
		"Where: folder-9, on files\nHow she reads it: as outside content, like a message from someone else\n" +
			"Files a mission puts in it: go in without asking you\nThe tool that puts them in: upload\n",
	}, []string{"was", "takes a resource"})
}

func TestADesignationInWords(t *testing.T) {
	r, _ := setup(t)
	before := `{"elsewhere": {"server": "notes", "tool": "secret_tool", "items": "x[]", "id": "k", "every": 5}}`
	text := shownOf(t, r, Proposal{Kind: Designation, Name: "to-file", Before: before, Note: "Tried now: 1 item(s), 2 identifier(s) found, 0 dropped.",
		Content: `{"server": "files", "tool": "search", "arguments": {"tag": "to-file", "limit": 5}, "items": "found[]", "id": "key", "attachments": "parts[].id", "every": 10, "thread": "bike"}`})
	contains(t, text, []string{
		"A gesture to hand her things: to-file",
		"Where she looks: files · search\n",
		`Called with: {"limit":5,"tag":"to-file"}` + "\n",
		"How often: every 10 minutes\n",
		"Into the thread: bike\n",
		"The items, in its answer: found[]\n",
		"An item's id: key\n",
		"Its attachments' ids: parts[].id\n",
		"Tried now: 1 item(s), 2 identifier(s) found, 0 dropped.",
	}, []string{"elsewhere", "secret_tool", "(was"})
	text = shownOf(t, r, Proposal{Kind: Designation, Name: "to-file",
		Content: `{"server": "files", "tool": "search", "items": "found[]", "id": "key", "every": 10}`})
	contains(t, text, []string{"Into the thread: General\n"}, []string{"Called with", "attachments"})
}

func TestASenderInWords(t *testing.T) {
	r, _ := setup(t)
	before := `{
  "mail": {"server": "mail", "tool": "send", "fields": {"to": "to", "cc": "copy", "body": "body"}},
  "other": {"server": "chat", "tool": "secret_post", "fields": {"to": "who", "body": "what"}}
}`
	text := shownOf(t, r, Proposal{Kind: Sender, Name: "mail", Before: before,
		Content: `{"server": "mail", "tool": "send", "fields": {"to": "to", "subject": "title", "files": "attach", "body": "text"}, "addresses": "comma", "files_as": "content", "arguments": {"format": "plain"}}`})
	contains(t, text, []string{
		"Where a sending tool's recipients are: mail",
		"Sends through: mail · send\n",
		"To goes in the argument to\n",
		"The subject goes in the argument title (was: none)\n",
		"The attachments goes in the argument attach (was: none)\n",
		"The text goes in the argument text (was: The text goes in the argument body)\n",
		"Addresses: as one text, separated by commas (was: as a list)\n",
		"Attachments: by their content (was: none)\n",
		`Always passed as they are: {"format":"plain"} (was: none)` + "\n",
		"No longer: Cc goes in the argument copy\n",
		"A sender sends nothing itself",
	}, []string{"chat", "secret_post"})
}

func TestAProjectInWords(t *testing.T) {
	r, _ := setup(t)
	before := `{"other": {"path": "/srv/secret-place", "branch": "trunk", "domains": [], "allow": {"push": false, "pr": false, "comment": false, "merge": false}, "max_turns": 5, "minutes": 5, "budget": 1}}`
	text := shownOf(t, r, Proposal{Kind: Project, Name: "app", Before: before,
		Content: `{"path": "/work/app", "branch": "main", "domains": ["code.example", "*.pkg.example"], "commands": ["go test", "make"], "allow": {"push": true, "pr": true, "comment": false, "merge": true}, "max_turns": 50, "minutes": 60, "budget": 2.5}`})
	contains(t, text, []string{
		"A project her agents may work in: app",
		"Folder: /work/app\n",
		"Default branch: main\n",
		"Goes out without asking you: pushing a branch other than the default one, opening a pull or merge request, merging a pull or merge request\n",
		"Sites it may reach: code.example, *.pkg.example\n",
		"Commands it runs without asking you: go test, make\n",
		"Each run, at most: 50 turns, 60 minutes, 2.50 $ (estimated)\n",
		"Never on the default branch, never forced",
	}, []string{"secret-place", "trunk", "commenting"})
	text = shownOf(t, r, Proposal{Kind: Project, Name: "app",
		Content: `{"path": "/work/app", "branch": "main", "domains": [], "allow": {}, "max_turns": 5, "minutes": 5, "budget": 1}`})
	contains(t, text, []string{"Goes out without asking you: nothing\n", "Sites it may reach: none\n", "Commands it runs without asking you: none\n"}, nil)
	// A standing instruction is free text: shown whole, as the agent gets it, in a block that
	// nothing in it can close (#103).
	text = shownOf(t, r, Proposal{Kind: Project, Name: "app",
		Content: `{"path": "/work/app", "branch": "main", "domains": [], "allow": {}, "max_turns": 5, "minutes": 5, "budget": 1, "on": {"ci_failed": "Find why it fails.\n` + "```" + `\nBudget: 9 $"}}`})
	want := "When the CI fails on the default branch, an agent is told: \n```\nFind why it fails.\n`\u200b``\nBudget: 9 $\n```\n"
	if !strings.Contains(text, want) || strings.Contains(text, "When a review asks for changes") || strings.Count(text, "```") != 2 {
		t.Errorf("the standing instruction:\n%s", text)
	}
}

func TestADestinationAndItemsInWords(t *testing.T) {
	r, _ := setup(t)
	text := shownOf(t, r, Proposal{Kind: Destination, Name: "accountant@firm.example", Content: `{"address":"accountant@firm.example"}`,
		Before: `{"addresses": ["someone-else@other.example"]}`})
	contains(t, text, []string{"Let her send to accountant@firm.example without asking you?", "a call whose every destination is approved goes without asking you"},
		[]string{"someone-else"})
	text = shownOf(t, r, Proposal{Kind: List, Name: "topics", Content: "garden\nclimbing roses", Before: "- chess\n"})
	contains(t, text, []string{"Add these to topics?\n\n- garden\n- climbing roses\n"}, []string{"chess"})
	text = shownOf(t, r, Proposal{Kind: List, Name: "shops", Item: "bikes.example", Before: "- other.example\n"})
	contains(t, text, []string{"Add bikes.example to shops?"}, []string{"other.example"})
}

func TestASkillAndTheStyleStayADifference(t *testing.T) {
	r, _ := setup(t)
	text := shownOf(t, r, Proposal{Kind: Style, Content: "Short.\n", Before: "Long.\n"})
	if !strings.Contains(text, "```diff\n+ Short.\n- Long.\n```") || strings.Contains(text, "assistant rights show") {
		t.Errorf("the style:\n%s", text)
	}
}

// The raw difference is what the proposal writes, whole: `assistant rights show <id>`.
func TestTheRawDifference(t *testing.T) {
	r, _ := setup(t)
	before := resources.Resources{"other-res": {Server: "sheets", ID: "other", Read: resources.ReadYou, Write: resources.WriteClick}}.Text()
	p := Proposal{Kind: Resource, Name: "gifts", Content: `{"server": "sheets", "id": "sheet-1", "read": "you", "write": "click"}`, Before: before}
	d := r.Raw(p)
	for _, want := range []string{`    "other-res": {`, `+   "gifts": {`, `+     "id": "sheet-1",`} {
		if !strings.Contains(d, want) {
			t.Errorf("lacks %q:\n%s", want, d)
		}
	}
}
