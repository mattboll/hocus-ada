package routine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoad(t *testing.T) {
	home := t.TempDir()
	if rs, err := Load(home); err != nil || len(rs) != 0 {
		t.Fatalf("no file: %v %v", rs, err)
	}
	os.MkdirAll(filepath.Join(home, "settings"), 0o700)
	write := func(s string) { os.WriteFile(filepath.Join(home, File), []byte(s), 0o600) }
	write(`{"week": {"text": "Tell me what is due this week.", "schedule": "Mon 08:00"}, "bills": {"text": "Check the bills.", "schedule": "*-*-01 09:00", "thread": "home"}}`)
	rs, err := Load(home)
	if err != nil || strings.Join(rs.Names(), " ") != "bills week" || rs["bills"].Thread != "home" {
		t.Fatalf("%v %v", rs, err)
	}
	for _, bad := range []string{
		`{"Week": {"text": "x", "schedule": "daily"}}`,
		`{"week": {"text": " ", "schedule": "daily"}}`,
		`{"week": {"text": "x", "schedule": "sometimes"}}`,
		`{"week": {"text": "x", "schedule": "daily", "thread": "../x"}}`,
		`[`,
	} {
		write(bad)
		if _, err := Load(home); err == nil {
			t.Errorf("accepted: %s", bad)
		}
	}
}
