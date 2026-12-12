package replaced

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func closed(ch <-chan struct{}, within time.Duration) bool {
	select {
	case <-ch:
		return true
	case <-time.After(within):
		return false
	}
}

func TestWatch(t *testing.T) {
	defer func(e time.Duration) { Every = e }(Every)
	Every = 5 * time.Millisecond
	dir := t.TempDir()
	exe := filepath.Join(dir, "program")
	if err := os.WriteFile(exe, []byte("one"), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := Watch(ctx, exe)
	if closed(ch, 50*time.Millisecond) {
		t.Fatal("closed with nothing replaced")
	}
	// Removed, as during an uninstall: nothing to start again.
	os.Rename(exe, exe+".old")
	if closed(ch, 50*time.Millisecond) {
		t.Fatal("closed with the file missing")
	}
	// Back as it was: the same file.
	os.Rename(exe+".old", exe)
	if closed(ch, 50*time.Millisecond) {
		t.Fatal("closed by the same file")
	}
	// Another file in its place, as a package manager puts it.
	if err := os.WriteFile(exe+".new", []byte("two"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(exe+".new", exe); err != nil {
		t.Fatal(err)
	}
	if !closed(ch, 2*time.Second) {
		t.Fatal("not told of the replacement")
	}
}

func TestWatchEndsWithItsContext(t *testing.T) {
	defer func(e time.Duration) { Every = e }(Every)
	Every = 5 * time.Millisecond
	exe := filepath.Join(t.TempDir(), "program")
	os.WriteFile(exe, []byte("one"), 0o755)
	ctx, cancel := context.WithCancel(context.Background())
	ch := Watch(ctx, exe)
	cancel()
	time.Sleep(20 * time.Millisecond)
	os.WriteFile(exe+".new", []byte("two"), 0o755)
	os.Rename(exe+".new", exe)
	if closed(ch, 100*time.Millisecond) {
		t.Fatal("closed after its context ended")
	}
	// A path that is not there: never closed.
	if closed(Watch(context.Background(), filepath.Join(t.TempDir(), "none")), 50*time.Millisecond) {
		t.Fatal("closed for a missing path")
	}
}
