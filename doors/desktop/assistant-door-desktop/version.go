package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"syscall"

	"fyne.io/fyne/v2"

	"github.com/mattboll/hocus-ada/internal/replaced"
)

// version is set when the window is built for a release (-X main.version=…), as the engine's is.
var version = "dev"

// versionString is the version and the commit it was built from, as `assistant version` gives it.
func versionString() string {
	v := version
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" && len(s.Value) >= 12 {
				v += " (" + s.Value[:12] + ")"
			}
		}
	}
	return v
}

// hiddenEnv tells the window it was started again after an update: it starts in the tray, hidden,
// as it was.
const hiddenEnv = "ASSISTANT_WINDOW_HIDDEN"

// startsHidden says whether the window starts in the tray, and keeps the word from the programs it
// starts.
func startsHidden() bool {
	h := os.Getenv(hiddenEnv) == "1"
	os.Unsetenv(hiddenEnv)
	return h
}

// watchUpdate starts the window again on its new executable once an update has replaced it and the
// window is hidden; shown, it waits until it is hidden (docs/desktop.md § 4).
func (u *ui) watchUpdate() {
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		return
	}
	u.exe = exe
	go func() {
		<-replaced.Watch(context.Background(), exe)
		fyne.Do(func() {
			u.updated = true
			if !u.shown {
				u.restart()
			}
		})
	}()
}

// restart quits the window, its drafts kept; window then starts the new one in its place.
func (u *ui) restart() {
	u.restarting = true
	u.keepDrafts()
	u.a.Quit()
}

// startAgain replaces the process with the new executable, hidden, once the old window is gone.
func (u *ui) startAgain() {
	if !u.restarting {
		return
	}
	err := syscall.Exec(u.exe, os.Args, append(os.Environ(), hiddenEnv+"=1"))
	fmt.Fprintln(os.Stderr, "desktop: starting the new window:", err)
}
