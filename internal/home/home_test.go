package home

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func isolate(t *testing.T) string {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("XDG_DATA_HOME", filepath.Join(h, "data"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(h, "state"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, "conf"))
	return h
}

func TestDirDefaultsToAssistantInHome(t *testing.T) {
	h := isolate(t)
	d, err := Dir("")
	if err != nil || d != filepath.Join(h, "assistant") {
		t.Fatalf("Dir(\"\") = %q, %v", d, err)
	}
	d, _ = Dir("rel")
	if !filepath.IsAbs(d) {
		t.Fatalf("Dir(rel) = %q, not absolute", d)
	}
}

func TestPathsAreOutsideHerFolder(t *testing.T) {
	h := isolate(t)
	p, err := For(filepath.Join(h, "assistant"), "0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		p.Outside:     filepath.Join(h, "data", "assistant", "outside", "0123456789abcdef"),
		p.Transcripts: filepath.Join(h, "data", "assistant", "transcripts", "0123456789abcdef"),
		p.Agents:      filepath.Join(h, "data", "assistant", "agents", "0123456789abcdef"),
		p.State:       filepath.Join(h, "state", "assistant", "0123456789abcdef"),
		p.DoorConfig:  filepath.Join(h, "conf", "assistant"),
		p.Token:       filepath.Join(h, "conf", "assistant", "claude-token"),
	}
	for got, w := range want {
		if got != w {
			t.Errorf("got %q, want %q", got, w)
		}
		if strings.HasPrefix(got, p.Home+string(filepath.Separator)) {
			t.Errorf("%q is inside her folder", got)
		}
	}
}

func TestOpen(t *testing.T) {
	isolate(t)
	dir := t.TempDir()
	if _, err := Open(dir); err == nil || !strings.Contains(err.Error(), ErrNotHers.Error()) {
		t.Fatalf("no marker: %v", err)
	}
	write := func(s string) {
		if err := os.WriteFile(filepath.Join(dir, Marker), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"version": 1, "created": "2025-01-01T00:00:00"}`)
	if _, err := Open(dir); err == nil || !strings.Contains(err.Error(), "previous engine") {
		t.Fatalf("Python folder: %v", err)
	}
	write(`{"format": 2, "id": "../../etc"}`)
	if _, err := Open(dir); err == nil {
		t.Fatal("an id that is a path was accepted")
	}
	write(`{"format": 2, "id": "0123456789abcdef"}`)
	p, err := Open(dir)
	if err != nil || p.ID != "0123456789abcdef" || p.Home != dir {
		t.Fatalf("Open = %+v, %v", p, err)
	}
}

func TestConfigDefaultsAndMerge(t *testing.T) {
	dir := t.TempDir()
	c, err := ReadConfig(dir)
	if err != nil || !reflect.DeepEqual(c, Defaults()) {
		t.Fatalf("no file: %+v, %v", c, err)
	}
	os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{
		"language": "FR", "daily_budget_usd": 5,
		"models": {"reader": "haiku"},
		"improve": {"engine_proposals": "issue"},
		"colour": "a key this engine does not know"
	}`), 0o600)
	c, err = ReadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if c.Lang() != "fr" || c.DailyBudgetUSD != 5 {
		t.Errorf("given values not read: %+v", c)
	}
	if c.Model("reader") != "haiku" || c.Model("dream") != "opus" || c.Model("operator") != "" {
		t.Errorf("models not merged with the defaults: %v", c.Models)
	}
	if c.Improve.EngineProposals != "issue" || c.Improve.Minutes != 30 || len(c.Improve.Schedule) != 3 {
		t.Errorf("improve not merged with the defaults: %+v", c.Improve)
	}
}

func TestConfigRefusesBrokenValues(t *testing.T) {
	for _, bad := range []string{
		`{"daily_budget_usd": -1}`,
		`{"improve": {"engine_proposals": "push"}}`,
		`{"improve": {"minutes": 0}}`,
		`{"improve": {"schedule": [["hourly"]]}}`,
		`{"schedule": {"dream": "every night"}}`,
		`{"schedule": {"backup": "*-*-* 03:00"}}`,
		`{"language": `,
	} {
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, "config.json"), []byte(bad), 0o600)
		if _, err := ReadConfig(dir); err == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
}

func TestLangFromEnvironment(t *testing.T) {
	t.Setenv("LANG", "de_DE.UTF-8")
	if l := (Config{}).Lang(); l != "de" {
		t.Errorf("Lang = %q", l)
	}
	t.Setenv("LANG", "C")
	if l := (Config{}).Lang(); l != "en" {
		t.Errorf("Lang with LANG=C = %q", l)
	}
}

func TestConfigRefusesABadDoorName(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"doors": ["../../bin/sh"]}`), 0o600)
	if _, err := ReadConfig(dir); err == nil {
		t.Error("a door name that is a path was accepted")
	}
}

func TestTheBrowserGoesThroughTheProxy(t *testing.T) {
	c := Defaults()
	if err := c.Validate(); err != nil {
		t.Fatalf("the default: %v", err)
	}
	for name, change := range map[string]func(*Config){
		"no proxy":   func(c *Config) { c.Browser.Command = []string{"browser-mcp", "--profile", "{profile}"} },
		"no profile": func(c *Config) { c.Browser.Login = []string{"open", "{url}"} },
		"no tools":   func(c *Config) { c.Browser.Tools = nil },
		"bad tool":   func(c *Config) { c.Browser.Tools = []string{"a b"} },
		"bad deny":   func(c *Config) { c.Browser.Deny = []string{"a/b"} },
		"no login":   func(c *Config) { c.Browser.Login = nil },
		"without what": func(c *Config) {
			c.Browser.Without = []string{"domains"}
		},
		"without proxy but uses it": func(c *Config) { c.Browser.Without = []string{WithoutProxy} },
		"without profile but uses it": func(c *Config) {
			c.Browser.Without = []string{WithoutProfile}
			c.Browser.Login = nil
		},
		"two downloads": func(c *Config) { c.Browser.Downloads = "/tmp/dl" },
		"a relative downloads": func(c *Config) {
			c.Browser.Command = []string{"b", "{proxy}", "{profile}"}
			c.Browser.Downloads = "dl"
		},
	} {
		c := Defaults()
		change(&c)
		if err := c.Validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestABrowserOfYourOwn(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"browser": {
		"command": ["node", "/opt/browser-mcp/index.js"],
		"tools": ["navigate", "click"], "deny": ["evaluate"],
		"without": ["proxy", "profile"], "downloads": "~/Downloads"}}`), 0o600)
	c, err := ReadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	b := c.Browser
	// Taken whole: none of the default's login, tools or denied tools.
	if len(b.Login) != 0 || !slices.Equal(b.Tools, []string{"navigate", "click"}) || !slices.Equal(b.Deny, []string{"evaluate"}) {
		t.Errorf("%+v", b)
	}
	h, _ := os.UserHomeDir()
	if !b.Gives(WithoutProxy) || !b.Gives(WithoutProfile) || b.DownloadsDir() != filepath.Join(h, "Downloads") {
		t.Errorf("%+v %q", b, b.DownloadsDir())
	}
	// Without giving up the proxy, the same command is refused.
	os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"browser": {
		"command": ["node", "/opt/browser-mcp/index.js"], "tools": ["navigate"], "without": ["profile"]}}`), 0o600)
	if _, err := ReadConfig(dir); err == nil || !strings.Contains(err.Error(), "{proxy}") {
		t.Errorf("no proxy, not given up: %v", err)
	}
	// Only the tools changed: the default's other keys stay.
	os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"browser": {"tools": ["browser_navigate"]}}`), 0o600)
	if c, err := ReadConfig(dir); err != nil || c.Browser.Command[0] != "npx" || len(c.Browser.Deny) == 0 {
		t.Errorf("tools only: %+v %v", c.Browser, err)
	}
}
