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

// An older engine's mission, a skill with a schedule, runs as a routine.
func TestAMissionIsARoutine(t *testing.T) {
	h := t.TempDir()
	os.MkdirAll(filepath.Join(h, MissionsDir), 0o700)
	os.WriteFile(filepath.Join(h, MissionsDir, "news.md"), []byte("description: the week's news\nreads: web\nschedule: Mon 08:00\nthread: work\nbrief:\n  Look at what is new.\n  # kept as written\n"), 0o600)
	os.WriteFile(filepath.Join(h, MissionsDir, "sort.md"), []byte("description: sort files\nreads: files ~/Downloads\n"), 0o600)
	ms := Missions(h)
	if len(ms) != 1 || ms["news"].Schedule != "Mon 08:00" || ms["news"].Thread != "work" || ms["news"].Text != "Look at what is new.\n# kept as written" {
		t.Errorf("%+v", ms)
	}
}
