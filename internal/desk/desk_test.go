package desk

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/home"
)

func TestTheDesktopsRules(t *testing.T) {
	c := home.Defaults()
	c.Desktop = home.Desktop{Server: "screen", Tools: []string{"list_windows", "click", "close_window"}, Deny: []string{"close_window"}}
	if allow, deny := Rules(c); !slices.Equal(allow, []string{"mcp__screen__list_windows", "mcp__screen__click"}) || !slices.Equal(deny, []string{"mcp__screen__close_window"}) {
		t.Errorf("%v %v", allow, deny)
	}
	if allow, deny := Rules(home.Defaults()); len(allow)+len(deny) != 0 {
		t.Errorf("no desktop: %v %v", allow, deny)
	}
}

func TestTheirMessageIsKeptForTheTurn(t *testing.T) {
	p := home.Paths{State: t.TempDir()}
	if _, ok, err := AskOf(p, "bike"); ok || err != nil {
		t.Errorf("before: %v %v", ok, err)
	}
	if err := SetAsk(p, "bike", Ask{When: time.Now(), Text: "Open my editor."}); err != nil {
		t.Fatal(err)
	}
	if a, ok, err := AskOf(p, "bike"); !ok || err != nil || a.Text != "Open my editor." {
		t.Errorf("during: %+v %v %v", a, ok, err)
	}
	if err := ClearAsk(p, "bike"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := AskOf(p, "bike"); ok {
		t.Error("kept after the turn")
	}
	if SetAsk(p, "../x", Ask{Text: "x"}) == nil {
		t.Error("a thread's name that is not one")
	}
}

func TestTheDesktopsConfiguration(t *testing.T) {
	dir := t.TempDir()
	for text, ok := range map[string]bool{
		`{}`: true,
		`{"desktop": {"server": "screen", "tools": ["click"], "deny": ["close_window"]}}`: true,
		`{"desktop": {"server": "screen"}}`:                                               false,
		`{"desktop": {"tools": ["click"]}}`:                                               false,
		`{"desktop": {"server": "a b", "tools": ["click"]}}`:                              false,
		`{"desktop": {"server": "screen", "tools": ["click; rm"]}}`:                       false,
	} {
		os.WriteFile(filepath.Join(dir, "config.json"), []byte(text), 0o600)
		if _, err := home.ReadConfig(dir); (err == nil) != ok {
			t.Errorf("%s: %v", text, err)
		}
	}
}
