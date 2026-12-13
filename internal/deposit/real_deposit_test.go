//go:build realclaude

// This test deposits a small text file in a folder of the person's drive, through the real
// Claude Code and the account's drive connector, to check what a fake cannot: that the connector
// loads in time for the run, and that its tool takes the file by reference, without the run
// reading it. It creates a file in that folder, and costs a few cents. It runs only when told
// which folder:
//
//	ASSISTANT_REAL_DRIVE_FOLDER=<a folder's id> go test -tags realclaude -run RealDeposit -v ./internal/deposit/
//
// ASSISTANT_REAL_KEEP names an empty folder the test works in and leaves, to read the run after.
// ASSISTANT_REAL_DRIVE_SERVER names the connector as Claude Code does (claude_ai_Google_Drive by
// default), ASSISTANT_REAL_DRIVE_TOOL its tool that writes (create_file by default).
package deposit

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/install"
	"github.com/mattboll/hocus-ada/internal/resources"
	"github.com/mattboll/hocus-ada/internal/run"
	"github.com/mattboll/hocus-ada/internal/thread"
)

func TestRealDepositInADriveFolder(t *testing.T) {
	folderID := os.Getenv("ASSISTANT_REAL_DRIVE_FOLDER")
	if folderID == "" {
		t.Skip("ASSISTANT_REAL_DRIVE_FOLDER is not set")
	}
	if _, err := exec.LookPath("claude"); err != nil {
		t.Skip("claude is not on PATH")
	}
	server := envOr("ASSISTANT_REAL_DRIVE_SERVER", "claude_ai_Google_Drive")
	tool := envOr("ASSISTANT_REAL_DRIVE_TOOL", "create_file")
	// Outside any Claude Code session; HOME kept, for the login and its connectors.
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if k == "CLAUDECODE" || k == "CLAUDE_PID" || k == "ASSISTANT_RUN" ||
			strings.HasPrefix(k, "CLAUDE_CODE_") && k != "CLAUDE_CODE_OAUTH_TOKEN" {
			t.Setenv(k, "")
			os.Unsetenv(k)
		}
	}
	base := t.TempDir()
	if keep := os.Getenv("ASSISTANT_REAL_KEEP"); keep != "" {
		base = keep // kept after the test, to read the run's transcript
	}
	t.Setenv("XDG_DATA_HOME", filepath.Join(base, "data"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(base, "state"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(base, "config"))
	r, err := install.Install(filepath.Join(base, "assistant"))
	if err != nil {
		t.Fatal(err)
	}
	rs := resources.Resources{"drop-box": {Server: server, ID: folderID, Read: resources.ReadOutside, Write: resources.WriteFree, Tool: tool}}
	if err := os.WriteFile(filepath.Join(r.Paths.Home, resources.File), []byte(rs.Text()), 0o600); err != nil {
		t.Fatal(err)
	}
	inbox := filepath.Join(r.Paths.Home, run.Inbox)
	os.MkdirAll(inbox, 0o700)
	name := "deposit-check-" + time.Now().Format("20060102-150405") + ".txt"
	file := filepath.Join(inbox, name)
	// A line only the file holds: found in the drive, it came from the file, not from the task.
	if err := os.WriteFile(file, []byte("deposited by reference, not read: "+time.Now().Format(time.RFC3339Nano)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := home.Defaults()
	c.Language = "en"
	var told []string
	d := New(r.Paths, c, func(cmd door.Command) { told = append(told, cmd.Text) })
	if err := d.Start(context.Background(), thread.Thread{Name: door.General, Title: "General"}, "check", "check", "drop-box", file, nil); err != nil {
		t.Fatal(err)
	}
	t.Logf("told: %q", told)
	recs, _ := d.allRecords()
	for _, rec := range recs {
		t.Logf("deposit: %s %s %s", rec.Name, rec.State, rec.Why)
		if rec.State != Done {
			t.Errorf("not done: %s (%s)", rec.State, rec.Why)
		}
	}
	t.Logf("look in the folder %s for %s: it should hold the line the file holds", folderID, name)
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func (d *Deposits) allRecords() ([]Record, error) {
	var out []Record
	err := d.update(func(all map[string]*Record) error {
		for _, r := range all {
			out = append(out, *r)
		}
		return nil
	})
	return out, err
}
