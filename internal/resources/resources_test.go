package resources

import (
	"strings"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/tools"
)

func TestResources(t *testing.T) {
	good := `{"budget": {"server": "sheets", "id": "1AbC-xyz", "read": "outside", "write": "click"}}`
	rs, err := Parse([]byte(good))
	if err != nil || rs["budget"].ID != "1AbC-xyz" {
		t.Fatalf("%+v %v", rs, err)
	}
	if back, err := Parse([]byte(rs.Text())); err != nil || back.Text() != rs.Text() {
		t.Errorf("round trip: %v", err)
	}
	cases := map[string]string{
		`{"server": "sheets", "id": "x", "read": "outside", "write": "click", "use": ["get"]}`: "only a resource read \"you\"",
		`{"server": "sheets", "id": "x", "read": "you", "write": "click", "use": ["a b"]}`:     "not a tool's name",
		`{"server": "sheets", "id": "x", "read": "outside", "write": "free"}`:                  "names the tool that writes",
		`{"server": "sheets", "id": "x", "read": "outside", "write": "free", "tool": "a b"}`:   "not a tool's name",
		`{"server": "sheets", "id": "x", "read": "outside", "write": "always"}`:                "write is",
		`{"server": "sheets", "id": "x", "read": "sometimes", "write": "click"}`:               "read is",
		`{"server": "sheets", "id": "two\nlines", "read": "outside", "write": "click"}`:        "one line",
		`{"server": "bad server", "id": "x", "read": "outside", "write": "click"}`:             "a server of mcp.json",
		`{"server": "sheets", "id": "x", "read": "outside", "write": "click", "more": 1}`:      "unknown field",
	}
	for text, why := range cases {
		if _, err := ParseOne(text); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%s: %v, want %q", text, err, why)
		}
	}
	free := `{"server": "claude_ai_Drive", "id": "folder-1", "read": "outside", "write": "free", "tool": "create_file"}`
	r, err := ParseOne(free)
	if err != nil || r.Tool != "create_file" || r.Write != WriteFree {
		t.Fatalf("a connector, written freely by its tool: %+v %v", r, err)
	}
	c := tools.Classification{"claude_ai_Drive": {Family: tools.Data, Tools: map[string]tools.Class{"create_file": tools.Exit, "search": tools.Read}}}
	if err := r.CheckTool(c); err != nil {
		t.Error(err)
	}
	r.Tool = "search"
	if err := r.CheckTool(c); err == nil || !strings.Contains(err.Error(), "not classified keep or exit") {
		t.Errorf("a read tool: %v", err)
	}
	r.Tool = "gone"
	if err := r.CheckTool(c); err == nil || !strings.Contains(err.Error(), "not classified keep or exit") {
		t.Errorf("a tool not there: %v", err)
	}
	if err := r.CheckTool(tools.Classification{}); err == nil || !strings.Contains(err.Error(), "not classified yet") {
		t.Errorf("a server not classified: %v", err)
	}
	// A resource read as the person needs no tool. An older engine's file may still hold tools to
	// use it, or say it is written freely without a tool: read, but never proposed again.
	if r, err := ParseOne(`{"server": "claude_ai_Sheets", "id": "1AbC", "read": "you", "write": "click"}`); err != nil || r.CheckNew() != nil {
		t.Errorf("a resource read as the person: %+v %v", r, err)
	}
	for _, old := range []string{
		`{"server": "claude_ai_Sheets", "id": "1AbC", "read": "you", "write": "free", "use": ["append_values"]}`,
		`{"server": "claude_ai_Sheets", "id": "1AbC", "read": "you", "write": "click", "use": ["get_values"]}`,
		`{"server": "claude_ai_Sheets", "id": "1AbC", "read": "you", "write": "free"}`,
	} {
		r, err := ParseOne(old)
		if err != nil {
			t.Errorf("an older file: %s: %v", old, err)
		}
		if r.CheckNew() == nil {
			t.Errorf("proposed again: %s", old)
		}
	}
	if _, err := Parse([]byte(`{"Budget": {"server": "sheets", "id": "x", "read": "outside", "write": "click"}}`)); err == nil {
		t.Error("a bad name was accepted")
	}
}

// A deposit's tool keeps or exits; nothing else is checked (docs/architecture.md § 8, I17).
func TestWhatEachClassGivesAResource(t *testing.T) {
	c := tools.Classification{"files": {Family: tools.Data, Tools: map[string]tools.Class{
		"get": tools.Read, "add": tools.Keep, "share": tools.Exit, "delete": tools.Destroy, "pay": tools.Commit}}}
	for tool, ok := range map[string]bool{"get": false, "add": true, "share": true, "delete": false, "pay": false} {
		r := Resource{Server: "files", ID: "x", Read: ReadOutside, Write: WriteFree, Tool: tool}
		if err := r.CheckTool(c); (err == nil) != ok {
			t.Errorf("deposit through %s: %v", tool, err)
		}
	}
	// An older file's tools to use it are no longer checked, nor given to any run.
	r := Resource{Server: "files", ID: "x", Read: ReadYou, Write: WriteClick, Use: []string{"get", "pay"}}
	if err := r.CheckTool(c); err != nil {
		t.Error(err)
	}
}

func TestAFolderOfTheDrive(t *testing.T) {
	r, err := ParseOne(`{"rclone": "drive:Receipts/Supplier", "write": "free", "sort": "{year}/{field:month}", "unzip": true}`)
	if err != nil || r.CheckNew() != nil {
		t.Fatalf("%+v %v", r, err)
	}
	if fs, _ := SortFields(r.Sort); len(fs) != 1 || fs[0] != "month" {
		t.Errorf("fields %v", fs)
	}
	now := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	if f, err := SortFolder("{year}/{month}/{field:ref}", now, map[string]string{"ref": "AO 17-b"}); err != nil || f != "2026/2026-12/AO 17-b" {
		t.Errorf("%q %v", f, err)
	}
	for _, v := range []string{"", "../x", "a/b", ".hidden", "-flag", "x.", strings.Repeat("a", 61), "a\nb"} {
		if _, err := SortFolder("{field:ref}", now, map[string]string{"ref": v}); err == nil {
			t.Errorf("value %q accepted", v)
		}
	}
	for _, bad := range []string{
		`{"rclone": "drive", "write": "free"}`, `{"rclone": "drive:/abs", "write": "free"}`, `{"rclone": "drive:a/../b", "write": "free"}`,
		`{"rclone": "-x:a", "write": "free"}`, `{"rclone": "drive:a", "write": "free", "server": "files"}`,
		`{"rclone": "drive:a", "write": "free", "read": "you"}`, `{"rclone": "drive:a", "write": "maybe"}`,
		`{"rclone": "drive:a", "write": "free", "sort": "{day}"}`, `{"rclone": "drive:a", "write": "free", "sort": "{field:}"}`,
		`{"rclone": "drive:a", "write": "free", "sort": "../{year}"}`, `{"server": "files", "id": "x", "read": "outside", "write": "click", "unzip": true}`,
	} {
		if _, err := ParseOne(bad); err == nil {
			t.Errorf("accepted: %s", bad)
		}
	}
}
