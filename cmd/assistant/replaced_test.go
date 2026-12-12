package main

import (
	"bytes"
	"context"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/replaced"
	"github.com/mattboll/hocus-ada/internal/turn"
)

// An update installed, serve stops, so that its service starts the new engine, but not while an
// exchange is under way.
func TestServeStopsWhenItsEngineIsReplaced(t *testing.T) {
	defer func(e time.Duration) { replaced.Every = e }(replaced.Every)
	replaced.Every = 5 * time.Millisecond
	_, p, _ := answerFolder(t)
	p.Engine = filepath.Join(t.TempDir(), "assistant")
	if err := os.WriteFile(p.Engine, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	unlock, err := turn.Lock(p, true)
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	stopped := make(chan struct{})
	go stopWhenReplaced(context.Background(), p, log.New(&logs, "", 0), func() { close(stopped) })
	time.Sleep(20 * time.Millisecond)
	os.WriteFile(p.Engine+".new", []byte("new"), 0o755)
	if err := os.Rename(p.Engine+".new", p.Engine); err != nil {
		t.Fatal(err)
	}
	select {
	case <-stopped:
		t.Fatal("stopped during an exchange")
	case <-time.After(200 * time.Millisecond):
	}
	unlock()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("not stopped")
	}
	if !strings.Contains(logs.String(), "the engine was replaced") {
		t.Errorf("log: %q", logs.String())
	}
	// It keeps the folder: no exchange starts before the process ends.
	if _, err := turn.Lock(p, false); err == nil {
		t.Error("the folder was let go")
	}
}
