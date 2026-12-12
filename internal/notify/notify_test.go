package notify

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/home"
)

func TestTheButtonOpensTheThread(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	os.MkdirAll(bin, 0o700)
	// A fake notify-send that records its arguments and answers as if clicked; a fake terminal.
	os.WriteFile(filepath.Join(bin, "notify-send"), []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > "+dir+"/notified\necho open\n"), 0o700)
	os.WriteFile(filepath.Join(bin, "term"), []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > "+dir+"/opened\n"), 0o700)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	p := home.Paths{Home: "/x/her folder", Engine: "/opt/assistant"}
	c := home.Config{Language: "en", Terminal: []string{"term", "-e"}}
	text := `It's "late"; $(touch /tmp/pwned) and 'quotes'`
	if err := Notify(p, c, "Her", text, "bike", os.Stdout); err != nil {
		t.Fatal(err)
	}
	var opened []byte
	for i := 0; i < 200 && len(opened) == 0; i++ {
		time.Sleep(10 * time.Millisecond)
		opened, _ = os.ReadFile(filepath.Join(dir, "opened"))
	}
	if string(opened) != "-e\n/opt/assistant\nchat\nbike\n/x/her folder\n" {
		t.Errorf("opened: %q", opened)
	}
	notified, _ := os.ReadFile(filepath.Join(dir, "notified"))
	if !strings.Contains(string(notified), text) || !strings.Contains(string(notified), "open=Open") {
		t.Errorf("notified: %q", notified)
	}
	if _, err := os.Stat("/tmp/pwned"); err == nil {
		t.Error("the text was run as a command")
	}
	if err := exec.Command("sh", "-n", "-c", Script(p, c, "a'b", "c", "")).Run(); err != nil {
		t.Errorf("script with a quote: %v", err)
	}
}

func TestWithoutADesktop(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	var sb strings.Builder
	Notify(home.Paths{}, home.Config{}, "Her", "Hello.", "", &sb)
	if sb.String() != "[Her] Hello.\n" {
		t.Errorf("fallback: %q", sb.String())
	}
}
