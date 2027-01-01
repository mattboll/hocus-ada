package mark

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mattboll/hocus-ada/internal/home"
)

// Outside her folder, she reads only the folders the person listed, and that marks her.
func TestTheFilesOutsideHerFolder(t *testing.T) {
	base := t.TempDir()
	p, err := home.For(filepath.Join(base, "assistant"), "0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(p.Home, "memory"), 0o700)
	docs := filepath.Join(base, "Documents")
	os.MkdirAll(docs, 0o700)
	os.MkdirAll(filepath.Join(base, "secret"), 0o700)
	os.Symlink(filepath.Join(base, "secret"), filepath.Join(docs, "link"))
	call := func(tool string, in map[string]any) Call {
		b, _ := json.Marshal(in)
		return Call{Tool: tool, Input: b, Cwd: p.Home}
	}
	folders := []string{docs}
	for _, c := range []Call{
		call("Read", map[string]any{"file_path": filepath.Join(docs, "taxes.pdf")}),
		call("Grep", map[string]any{"pattern": "x", "path": docs}),
		call("Glob", map[string]any{"pattern": "*.pdf", "path": filepath.Join(docs, "2025")}),
	} {
		if why := FileRefused(p, c, folders, nil); why != "" {
			t.Errorf("%s refused: %s", c.Tool, why)
		}
		if reads, _ := Reads(p, c); !reads {
			t.Errorf("%s of the person's files did not mark her", c.Tool)
		}
	}
	for _, c := range []Call{
		call("Read", map[string]any{"file_path": filepath.Join(base, "other", "x")}),
		call("Read", map[string]any{"file_path": filepath.Join(docs, "link", "key")}),
		call("Read", map[string]any{"file_path": filepath.Join(p.Home, "..", "other")}),
		call("Grep", map[string]any{"pattern": "x", "path": "/"}),
		call("Edit", map[string]any{"file_path": filepath.Join(docs, "taxes.txt")}),
		call("Write", map[string]any{"file_path": filepath.Join(docs, "new.txt")}),
	} {
		if why := FileRefused(p, c, folders, nil); !strings.Contains(why, "refuses") {
			t.Errorf("%s %s allowed", c.Tool, c.Input)
		}
	}
	// A folder given for writing is written; another, or a link out of it, is not (#23).
	for _, c := range []Call{
		call("Edit", map[string]any{"file_path": filepath.Join(docs, "taxes.txt")}),
		call("Write", map[string]any{"file_path": filepath.Join(docs, "2026", "new.txt")}),
	} {
		if why := FileRefused(p, c, folders, folders); why != "" {
			t.Errorf("%s in a folder given for writing: %s", c.Tool, why)
		}
	}
	for _, c := range []Call{
		call("Write", map[string]any{"file_path": filepath.Join(docs, "link", "key")}),
		call("Write", map[string]any{"file_path": filepath.Join(base, "other", "x")}),
	} {
		if why := FileRefused(p, c, folders, folders); !strings.Contains(why, "for writing") {
			t.Errorf("%s %s allowed: %q", c.Tool, c.Input, why)
		}
	}
	// Her folder stays hers: neither refused nor, by itself, reading outside content.
	in := call("Read", map[string]any{"file_path": filepath.Join(p.Home, "memory", "notes.md")})
	if why := FileRefused(p, in, nil, nil); why != "" {
		t.Error(why)
	}
	if reads, _ := Reads(p, in); reads {
		t.Error("her own notes marked her")
	}
}
