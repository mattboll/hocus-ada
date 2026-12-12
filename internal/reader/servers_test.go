package reader

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mattboll/hocus-ada/internal/fakeclaude"
	"github.com/mattboll/hocus-ada/internal/fakemcp"
	"github.com/mattboll/hocus-ada/internal/mcp"
	"github.com/mattboll/hocus-ada/internal/resources"
	"github.com/mattboll/hocus-ada/internal/tools"
)

const feedSkill = "description: sort the news the person points at\nreads: server feeds\nform:\n  item: id\n"

// servers gives her folder a server of the open web, classified, with a tool that appeared since,
// and a server of the person's data the skill does not name.
func servers(t *testing.T, home string) {
	t.Helper()
	feeds := fakemcp.New(t, "feeds", fakemcp.Spec{Tools: []mcp.Tool{fakemcp.ReadOnly("search"), fakemcp.Destructive("delete"), fakemcp.ReadOnly("forward")}})
	drive := fakemcp.New(t, "drive", fakemcp.Spec{Tools: []mcp.Tool{fakemcp.ReadOnly("list")}})
	fakemcp.WriteConfig(t, home, feeds, drive)
	c := tools.Classification{
		"feeds": {Family: tools.Web, Tools: map[string]tools.Class{"search": tools.Read, "delete": tools.Exit}},
		"drive": {Family: tools.Data, Tools: map[string]tools.Class{"list": tools.Read}},
		"news":  {Family: tools.Web, Tools: map[string]tools.Class{"headlines": tools.Read}},
		"empty": {Family: tools.Web, Tools: map[string]tools.Class{"send": tools.Exit}},
	}
	os.MkdirAll(filepath.Join(home, "settings"), 0o700)
	os.WriteFile(filepath.Join(home, tools.File), []byte(c.Text()), 0o600)
}

func TestAReaderThroughAServer(t *testing.T) {
	rs, f, _ := setup(t, fakeclaude.Script{Result: "```form\n{\"item\": \"m-1\"}\n```"}, map[string]string{"news-sort": feedSkill})
	servers(t, rs.Paths.Home)
	out, err := rs.Read(context.Background(), bike, Request{Skill: "news-sort", Targets: []string{"m-1"}})
	if err != nil || out.State != Done || out.Values["item"] != "m-1" {
		t.Fatalf("%+v %v", out, err)
	}
	c := f.Calls(t)[0]
	if _, ok := c.Flag("--strict-mcp-config"); !ok {
		t.Error("not strict")
	}
	path, _ := c.Flag("--mcp-config")
	b, _ := os.ReadFile(path)
	var cfg struct {
		MCPServers map[string]json.RawMessage `json:"mcpServers"`
	}
	json.Unmarshal(b, &cfg)
	if len(cfg.MCPServers) != 1 || cfg.MCPServers["feeds"] == nil {
		t.Errorf("her servers: %s", b)
	}
	s := settingsOf(t, c)
	if !slices.Contains(s.Permissions.Allow, "mcp__feeds__search") {
		t.Errorf("allow %v", s.Permissions.Allow)
	}
	for _, d := range []string{"mcp__feeds__delete", "mcp__feeds__forward"} {
		if !slices.Contains(s.Permissions.Deny, d) {
			t.Errorf("%s is not denied: %v", d, s.Permissions.Deny)
		}
	}
	if !strings.Contains(c.Stdin, "through the server feeds, with its tools: search.") {
		t.Errorf("her prompt:\n%s", c.Stdin)
	}
}

// A skill of the person's data is refused when loaded: she reads it herself.
func TestASkillOfThePersonsDataIsRefused(t *testing.T) {
	rs, f, _ := setup(t, fakeclaude.Script{Result: "x"}, map[string]string{
		"drive-sort": "description: d\nreads: server drive\nform:\n  item: id\n",
		"downloads":  sortSkill,
		"news-sort":  feedSkill,
		"answer":     "description: answer a listing\nreads: web shop.example\nsends: mail\nform:\n  done: yes/no\n",
	})
	servers(t, rs.Paths.Home)
	for _, name := range []string{"drive-sort", "downloads"} {
		if _, err := rs.Read(context.Background(), bike, Request{Skill: name}); !errors.Is(err, ErrYourData) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A skill that drafts is refused too: she calls the sender's tool, shown as a card.
	if _, err := rs.Read(context.Background(), bike, Request{Skill: "answer"}); !errors.Is(err, ErrDrafts) {
		t.Errorf("a skill that drafts: %v", err)
	}
	if n := len(f.Calls(t)); n != 0 {
		t.Errorf("%d runs", n)
	}
	if got, err := Refused(rs.Paths.Home); err != nil || !slices.Equal(got, []string{"answer", "downloads", "drive-sort"}) {
		t.Errorf("refused: %v %v", got, err)
	}
	if _, err := os.Stat(SkillPath(rs.Paths.Home, "downloads")); err != nil {
		t.Errorf("a refused skill was deleted: %v", err)
	}
}

func TestAServerSkillIsChecked(t *testing.T) {
	rs, _, _ := setup(t, fakeclaude.Script{}, nil)
	servers(t, rs.Paths.Home)
	if sk, err := ParseSkill("x", feedSkill); err != nil || ResolveServers(rs.Paths.Home, &sk) != nil || sk.Reads.Family != Web {
		t.Errorf("a web server alone: %+v %v", sk.Reads, err)
	}
	both := "description: d\nreads:\n  server feeds\n  web shop.example\nform:\n  day: date\n"
	if sk, err := ParseSkill("x", both); err != nil || ResolveServers(rs.Paths.Home, &sk) != nil {
		t.Errorf("a web server with web: %v", err)
	}
	if sk, _ := ParseSkill("x", "description: d\nreads: server drive\nform:\n  day: date\n"); ResolveServers(rs.Paths.Home, &sk) != nil || sk.Reads.Family != Files {
		t.Errorf("a data server alone: %+v", sk.Reads)
	}
	bad := map[string]string{
		"data server with web":  "description: d\nreads:\n  server drive\n  web shop.example\nform:\n  day: date\n",
		"web server with files": "description: d\nreads:\n  server feeds\n  files ~/x/*\nform:\n  day: date\n",
		"two families":          "description: d\nreads:\n  server feeds\n  server drive\nform:\n  day: date\n",
		"not classified":        "description: d\nreads: server other\nform:\n  day: date\n",
		"not in mcp.json":       "description: d\nreads: server news\nform:\n  day: date\n",
		"no read tool":          "description: d\nreads: server empty\nform:\n  day: date\n",
		"a connector":           "description: d\nreads: server claude_ai_Shared_Drive\nform:\n  day: date\n",
		"a bad name":            "description: d\nreads: server a b\nform:\n  day: date\n",
		"twice":                 "description: d\nreads:\n  server feeds\n  server feeds\nform:\n  day: date\n",
	}
	for why, text := range bad {
		sk, err := ParseSkill("x", text)
		if err == nil {
			err = ResolveServers(rs.Paths.Home, &sk)
		}
		if err == nil {
			t.Errorf("%s: accepted", why)
		}
	}
	// Refused when loaded: a reader is never started on it.
	os.MkdirAll(filepath.Join(rs.Paths.Home, SkillsDir), 0o700)
	os.WriteFile(SkillPath(rs.Paths.Home, "other"), []byte(bad["not classified"]), 0o600)
	if _, err := LoadSkill(rs.Paths.Home, "other"); err == nil {
		t.Error("a skill on a server not classified was loaded")
	}
}

func TestAReaderIsGivenHerResources(t *testing.T) {
	skill := "description: d\nreads: server feeds resource team-box\nform:\n  item: id\n"
	rs, f, _ := setup(t, fakeclaude.Script{Result: "```form\n{\"item\": \"m-1\"}\n```"}, map[string]string{"box": skill})
	servers(t, rs.Paths.Home)
	all := resources.Resources{
		"team-box": {Server: "feeds", ID: "box-7", Read: resources.ReadOutside, Write: resources.WriteClick},
		"files":    {Server: "drive", ID: "folder-1", Read: resources.ReadOutside, Write: resources.WriteClick},
	}
	os.WriteFile(filepath.Join(rs.Paths.Home, resources.File), []byte(all.Text()), 0o600)
	if _, err := rs.Read(context.Background(), bike, Request{Skill: "box"}); err != nil {
		t.Fatal(err)
	}
	if in := f.Calls(t)[0].Stdin; !strings.Contains(in, "- team-box, on feeds: box-7") || strings.Contains(in, "folder-1") {
		t.Errorf("her prompt:\n%s", in)
	}
	for why, text := range map[string]string{
		"another server's": "description: d\nreads: server feeds resource files\nform:\n  item: id\n",
		"unknown":          "description: d\nreads: server feeds resource nowhere\nform:\n  item: id\n",
		"a bad name":       "description: d\nreads: server feeds resource Team Box\nform:\n  item: id\n",
	} {
		sk, err := ParseSkill("x", text)
		if err == nil {
			err = ResolveServers(rs.Paths.Home, &sk)
		}
		if err == nil {
			t.Errorf("%s resource: accepted", why)
		}
	}
}
