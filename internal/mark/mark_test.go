package mark

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/command"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/journal"
	"github.com/mattboll/hocus-ada/internal/reader"
	"github.com/mattboll/hocus-ada/internal/resources"
	"github.com/mattboll/hocus-ada/internal/tools"
)

func folder(t *testing.T) home.Paths {
	t.Helper()
	h := t.TempDir()
	for _, d := range []string{"memory/notes", "journal"} {
		if err := os.MkdirAll(filepath.Join(h, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(h, "memory/notes/you.md"), []byte("- likes tea\n"), 0o600)
	return home.Paths{Home: h, State: t.TempDir(), Engine: "/usr/bin/assistant"}
}

func call(p home.Paths, tool string, input map[string]any) Call {
	b, _ := json.Marshal(input)
	return Call{Tool: tool, Input: b, Cwd: p.Home}
}

func reads(t *testing.T, p home.Paths, c Call) bool {
	t.Helper()
	r, err := Reads(p, c)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestWhatReadsOutsideContent(t *testing.T) {
	p := folder(t)
	you := filepath.Join(p.Home, "memory/notes/you.md")
	outside := filepath.Join(p.Home, OutsideDir, "seen.md")
	// Nothing outside yet: her whole folder is clean.
	for _, c := range []Call{
		call(p, "Read", map[string]any{"file_path": you}),
		call(p, "Grep", map[string]any{"pattern": "tea"}),
		call(p, "Glob", map[string]any{"pattern": "**/*.md"}),
		call(p, "Read", map[string]any{"file_path": outside}),
		call(p, "mcp__assistant__propose", nil),
		call(p, "mcp__assistant-ask__approve", nil),
		call(p, "Write", map[string]any{"file_path": outside, "content": "x"}),
	} {
		if reads(t, p, c) {
			t.Errorf("%s %s reads outside content", c.Tool, c.Input)
		}
	}
	// A server's tool, the web or a shell always reads it.
	for _, tool := range []string{"mcp__mail__search", "mcp__claude_ai_Gmail__get_message", "WebFetch", "WebSearch", "Bash"} {
		if !reads(t, p, call(p, tool, nil)) {
			t.Errorf("%s does not read outside content", tool)
		}
	}
	// A web run starts at the call, on the person's words or on hers, and its text comes back to
	// her (#5, #13).
	for _, in := range []map[string]any{{"skill": "prices"}, {"skill": "prices", "brief": "The M frame."}, {"skill": "prices", "targets": []string{"https://shop.example/m"}}} {
		if !reads(t, p, call(p, ReadTool, in)) {
			t.Errorf("read %v does not read outside content", in)
		}
	}
	// What a marked run kept: reading it, editing it, or searching or listing a folder over it.
	os.MkdirAll(filepath.Dir(outside), 0o700)
	os.WriteFile(outside, []byte("- a supplier wrote\n"), 0o600)
	for _, c := range []Call{
		call(p, "Read", map[string]any{"file_path": outside}),
		call(p, "Read", map[string]any{"file_path": "memory/outside/seen.md"}),
		call(p, "Edit", map[string]any{"file_path": outside}),
		call(p, "Grep", map[string]any{"pattern": "tea"}),
		call(p, "Grep", map[string]any{"pattern": "tea", "path": filepath.Join(p.Home, "memory")}),
		call(p, "Glob", map[string]any{"pattern": "*.md", "path": filepath.Join(p.Home, OutsideDir)}),
	} {
		if !reads(t, p, c) {
			t.Errorf("%s %s does not read outside content", c.Tool, c.Input)
		}
	}
	if reads(t, p, call(p, "Read", map[string]any{"file_path": you})) || reads(t, p, call(p, "Grep", map[string]any{"pattern": "x", "path": filepath.Join(p.Home, "memory/notes")})) {
		t.Error("a clean note reads outside content")
	}
	// A link from a clean place to it.
	os.Symlink(filepath.Join(p.Home, OutsideDir), filepath.Join(p.Home, "memory/notes/link"))
	if !reads(t, p, call(p, "Read", map[string]any{"file_path": filepath.Join(p.Home, "memory/notes/link/seen.md")})) {
		t.Error("a link to memory/outside/ is clean")
	}
}

// A call naming one of the person's own resources, read as theirs, on its server, reads only what
// they write; the same call on another resource, another server, or one others edit reads outside
// content (§ 3.2).
func TestTheirOwnResourceIsNotOutside(t *testing.T) {
	p := folder(t)
	os.MkdirAll(filepath.Join(p.Home, "settings"), 0o700)
	rs := resources.Resources{
		"budget": {Server: "sheets", ID: "sheet-1", Read: resources.ReadYou, Write: resources.WriteClick},
		"shared": {Server: "sheets", ID: "sheet-2", Read: resources.ReadOutside, Write: resources.WriteClick},
	}
	os.WriteFile(filepath.Join(p.Home, resources.File), []byte(rs.Text()), 0o600)
	if reads(t, p, call(p, "mcp__sheets__get_values", map[string]any{"spreadsheet": map[string]any{"id": " sheet-1 "}, "range": "A1:B9"})) {
		t.Error("their own sheet reads outside content")
	}
	for _, c := range []Call{
		call(p, "mcp__sheets__get_values", map[string]any{"spreadsheet": "sheet-2"}),
		call(p, "mcp__sheets__get_values", map[string]any{"spreadsheet": "sheet-3"}),
		call(p, "mcp__drive__get_values", map[string]any{"spreadsheet": "sheet-1"}),
		call(p, "mcp__sheets__search", map[string]any{"query": "budget"}),
	} {
		if !reads(t, p, c) {
			t.Errorf("%s %s does not read outside content", c.Tool, c.Input)
		}
	}
}

func TestADayOfYourJournalWithAMarkedEntry(t *testing.T) {
	p := folder(t)
	y := journal.OpenYours(p)
	day1 := time.Date(2026, 12, 1, 9, 0, 0, 0, time.Local)
	day2 := day1.AddDate(0, 0, 1)
	y.Append(day1, "you · general", "hello")
	y.Append(day2, "you · general", "read my mail")
	y.AppendMarked(day2.Add(time.Minute), "her · general", "Your mail says…")
	file := func(d time.Time) string {
		return filepath.Join(y.Dir(), d.Format("2006"), d.Format("01"), d.Format("2006-01-02")+".md")
	}
	if reads(t, p, call(p, "Read", map[string]any{"file_path": file(day1)})) {
		t.Error("a clean day reads outside content")
	}
	for _, c := range []Call{
		call(p, "Read", map[string]any{"file_path": file(day2)}),
		call(p, "Grep", map[string]any{"pattern": "mail", "path": y.Dir()}),
		call(p, "Grep", map[string]any{"pattern": "mail"}),
	} {
		if !reads(t, p, c) {
			t.Errorf("%s %s does not read outside content", c.Tool, c.Input)
		}
	}
}

func TestWhatAMarkedRunMayNotDo(t *testing.T) {
	p := folder(t)
	os.MkdirAll(filepath.Join(p.Home, reader.SkillsDir), 0o700)
	os.WriteFile(reader.SkillPath(p.Home, "news"), []byte("description: news\nreads: web\nform:\n  done: yes/no\n"), 0o600)
	os.WriteFile(reader.SkillPath(p.Home, "downloads"), []byte("description: downloads\nreads: files ~/Downloads/*.pdf\nform:\n  done: yes/no\n"), 0o600)
	os.WriteFile(reader.SkillPath(p.Home, "headlines"), []byte("description: headlines\nreads: server feeds\nform:\n  done: yes/no\n"), 0o600)
	os.MkdirAll(filepath.Join(p.Home, "settings"), 0o700)
	os.WriteFile(filepath.Join(p.Home, tools.File), []byte(tools.Classification{"feeds": {Family: tools.Web, Tools: map[string]tools.Class{"list": tools.Read}}}.Text()), 0o600)
	for _, tc := range []struct {
		c       Call
		refused bool
	}{
		{call(p, "Edit", map[string]any{"file_path": filepath.Join(p.Home, "memory/notes/you.md")}), true},
		{call(p, "Write", map[string]any{"file_path": filepath.Join(p.Home, "memory/threads/general.md")}), true},
		{call(p, "Write", map[string]any{"file_path": "/tmp/elsewhere.sh"}), true},
		{call(p, "Write", map[string]any{"file_path": filepath.Join(p.Home, OutsideDir, "../notes/you.md")}), true},
		{call(p, "Write", map[string]any{"file_path": filepath.Join(p.Home, OutsideDir, "supplier.md")}), false},
		{call(p, "Edit", map[string]any{"file_path": "memory/outside/supplier.md"}), false},
		// An agent on the person's message goes; an instruction of hers does not (§ 3.6).
		{call(p, "mcp__assistant__start_agent", map[string]any{"project": "site", "instruction": "fix it"}), true},
		{call(p, "mcp__assistant__start_agent", map[string]any{"project": "site"}), false},
		// A web run on the person's message goes; a brief or targets of hers do not (§ 3.3). The
		// engine's server refuses a skill that does not load.
		{call(p, "mcp__assistant__read", map[string]any{"skill": "news"}), false},
		{call(p, "mcp__assistant__read", map[string]any{"skill": "headlines", "brief": ""}), false},
		{call(p, "mcp__assistant__read", map[string]any{"skill": "news", "brief": "the supplier's new address"}), true},
		{call(p, "mcp__assistant__read", map[string]any{"skill": "news", "targets": []string{"https://site.example/1/a"}}), true},
		{call(p, "mcp__assistant__read", map[string]any{"skill": "news", "brief": 3}), true},
		{call(p, "mcp__assistant__propose", map[string]any{"kind": "style"}), false},
		{call(p, "Read", map[string]any{"file_path": filepath.Join(p.Home, "memory/notes/you.md")}), false},
	} {
		why := Refused(p, tc.c, nil)
		if (why != "") != tc.refused {
			t.Errorf("%s %s: %q", tc.c.Tool, tc.c.Input, why)
		}
		if why != "" && !strings.Contains(why, "read outside content") {
			t.Errorf("why: %q", why)
		}
	}
	// A folder given for writing is written at any mark; her memory, a folder under it, is not
	// (I8, #23).
	given := t.TempDir()
	for _, tc := range []struct {
		c       Call
		refused bool
	}{
		{call(p, "Write", map[string]any{"file_path": filepath.Join(given, "report.md")}), false},
		{call(p, "Edit", map[string]any{"file_path": filepath.Join(given, "a/b.txt")}), false},
		{call(p, "Write", map[string]any{"file_path": "/tmp/elsewhere.sh"}), true},
		{call(p, "Write", map[string]any{"file_path": filepath.Join(p.Home, "memory/notes/you.md")}), true},
	} {
		writes := []string{given, p.Home}
		if why := Refused(p, tc.c, writes); (why != "") != tc.refused {
			t.Errorf("writes %s %s: %q", tc.c.Tool, tc.c.Input, why)
		}
	}
}

func TestTheHooks(t *testing.T) {
	p := home.Paths{Home: "/home/x/assistant", Engine: "/usr/bin/assistant"}
	h, err := Hook(p, "general", "0123abcd-0123-4567-89ab-0123456789ab", "20270101-101500-abcdef")
	if err != nil || h != "'/usr/bin/assistant' hook-mark '/home/x/assistant' operator general 0123abcd-0123-4567-89ab-0123456789ab 20270101-101500-abcdef" {
		t.Errorf("%q %v", h, err)
	}
	h, err = AfterHook(p, "general", "0123abcd-0123-4567-89ab-0123456789ab", "20270101-101500-abcdef")
	if err != nil || h != "'/usr/bin/assistant' hook-after '/home/x/assistant' general 0123abcd-0123-4567-89ab-0123456789ab 20270101-101500-abcdef" {
		t.Errorf("%q %v", h, err)
	}
	if h, err := CleanHook(p); err != nil || h != "'/usr/bin/assistant' hook-mark '/home/x/assistant' clean" {
		t.Errorf("%q %v", h, err)
	}
	for _, bad := range [][3]string{{"no thread!", "0123abcd-0123-4567-89ab-0123456789ab", "20270101-101500-abcdef"},
		{"general", "x; rm -rf", "20270101-101500-abcdef"}, {"general", "0123abcd-0123-4567-89ab-0123456789ab", "x; rm -rf"}} {
		if _, err := Hook(p, bad[0], bad[1], bad[2]); err == nil {
			t.Errorf("%v", bad)
		}
		if _, err := AfterHook(p, bad[0], bad[1], bad[2]); err == nil {
			t.Errorf("after: %v", bad)
		}
	}
	if _, err := CleanHook(home.Paths{Home: "/it's", Engine: "/e"}); err == nil {
		t.Error("a quote in the folder")
	}
	if _, err := ParseCall([]byte("garbage")); err == nil {
		t.Error("garbage parsed")
	}
}

// A command the person said reaches the network prints outside content; once marked, it runs only
// without arguments. One that does not reach it marks nothing and takes its arguments at any mark
// (#24).
func TestNamedCommands(t *testing.T) {
	p := folder(t)
	os.MkdirAll(filepath.Join(p.Home, "settings"), 0o700)
	os.WriteFile(filepath.Join(p.Home, command.File), []byte(command.Commands{
		"count": {Run: []string{"/usr/bin/wc", "{file}"}, Args: map[string]command.Kind{"file": command.Path}},
		"fetch": {Run: []string{"/usr/bin/curl", "{url}"}, Args: map[string]command.Kind{"url": command.Value}, Network: true},
		"news":  {Run: []string{"/usr/local/bin/news"}, Network: true},
	}.Text()), 0o600)
	for name, want := range map[string]bool{"count": false, "fetch": true, "news": true, "unknown": true} {
		if got := reads(t, p, call(p, CommandTool, map[string]any{"name": name})); got != want {
			t.Errorf("%s reads outside content: %v, want %v", name, got, want)
		}
	}
	for _, c := range []struct {
		name    string
		args    map[string]any
		refused bool
	}{
		{"count", map[string]any{"file": "/x"}, false},
		{"news", nil, false},
		{"news", map[string]any{}, false},
		{"fetch", map[string]any{"url": "https://example.com/?q=secret"}, true},
		{"unknown", nil, true},
	} {
		in := map[string]any{"name": c.name}
		if c.args != nil {
			in["args"] = c.args
		}
		if why := Refused(p, call(p, CommandTool, in), nil); (why != "") != c.refused {
			t.Errorf("%s %v once marked: %q, want refused %v", c.name, c.args, why, c.refused)
		}
	}
}

// Her shell marks her at each call: the sandbox cannot hold what a command reads to her clean
// folder. What it wrote in her folder, out of her layout, is outside content when read (I23).
func TestWhatHerShellWrote(t *testing.T) {
	p := folder(t)
	if !reads(t, p, call(p, "Bash", map[string]any{"command": "ls"})) {
		t.Error("a shell command did not mark her")
	}
	you := filepath.Join(p.Home, "memory/notes/you.md")
	work := filepath.Join(p.Home, "work", "table.csv")
	os.MkdirAll(filepath.Dir(work), 0o700)
	os.WriteFile(work, []byte("a,b\n"), 0o600)
	loose := filepath.Join(p.Home, "out.txt")
	os.WriteFile(loose, []byte("x\n"), 0o600)
	for path, want := range map[string]bool{you: false, work: true, loose: true, filepath.Join(p.Home, "work"): true} {
		if got := reads(t, p, call(p, "Read", map[string]any{"file_path": path})); got != want {
			t.Errorf("reading %s marks her: %v, want %v", path, got, want)
		}
	}
	if !reads(t, p, call(p, "Grep", map[string]any{"pattern": "a", "path": p.Home})) {
		t.Error("searching her whole folder, the shell's files included, did not mark her")
	}
	if reads(t, p, call(p, "Grep", map[string]any{"pattern": "a", "path": filepath.Join(p.Home, "memory")})) {
		t.Error("searching her memory marked her")
	}
}
