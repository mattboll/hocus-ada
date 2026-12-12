// Package replaced tells a long-lived program that its executable was replaced by another file, an
// update having been installed, so that it can start again on the new one.
package replaced

import (
	"context"
	"os"
	"time"
)

// Every is how often the executable is looked at.
var Every = 10 * time.Second

// Watch returns a channel closed once the file at path is no longer the one it was when Watch was
// called, and the new one has stopped changing between two looks. A file missing, as during an
// uninstall, is not a replacement: there would be nothing to start. The channel is never closed
// when ctx ends first.
func Watch(ctx context.Context, path string) <-chan struct{} {
	ch := make(chan struct{})
	first, err := os.Stat(path)
	if err != nil {
		return ch
	}
	t := time.NewTicker(Every)
	go func() {
		var last os.FileInfo
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			now, err := os.Stat(path)
			switch {
			case err != nil || os.SameFile(first, now):
				last = nil
			case last != nil && os.SameFile(last, now) && last.Size() == now.Size() && last.ModTime().Equal(now.ModTime()):
				close(ch)
				return
			default:
				last = now
			}
		}
	}()
	return ch
}
