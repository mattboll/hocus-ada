// Package browser gives a mission reader her own browser (docs/architecture.md § 3.8): the MCP
// server of config.json, with her profile, a downloads folder for the run, and a proxy of the
// engine that lets the browser reach only the mission's hosts; the profile and the proxy unless
// config.json gives them up by name.
package browser

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/say"
)

// Server is the name of her browser's MCP server in a reader's run.
const Server = "browser"

// ErrBusy means another run uses her profile: a browser holds it alone.
var ErrBusy = errors.New("her browser is in use by another run")

// Profile is her browser's profile for the folder p: outside her folder, out of every run's reach.
func Profile(p home.Paths) string { return filepath.Join(p.Browser, p.ID) }

// Downloads is the folder where the browser of run id puts what it downloads, in the engine's state.
func Downloads(p home.Paths, id string) string { return filepath.Join(p.State, "downloads", id) }

// Folder is where the browser of run id saves what it downloads: the run's own folder, or the
// folder config.json names for a command without {downloads}.
func Folder(c home.Config, p home.Paths, id string) string {
	if d := c.Browser.DownloadsDir(); d != "" {
		return d
	}
	return Downloads(p, id)
}

const started = ".started"

// Mark writes when the reader's session id first had her browser, once: a file in a folder
// config.json names is taken only if it came after (Since).
func Mark(p home.Paths, id string) error {
	dir := Downloads(p, id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, started), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return f.Close()
}

// Since is when the reader's session id first had her browser (Mark).
func Since(p home.Paths, id string) (time.Time, error) {
	info, err := os.Stat(filepath.Join(Downloads(p, id), started))
	if err != nil {
		return time.Time{}, err
	}
	return info.ModTime(), nil
}

// Arrived is when the file at path arrived where it is: its last change of status, which a
// download's rename sets and no page can set back (unlike its modification time).
func Arrived(path string) (time.Time, error) {
	info, err := os.Stat(path)
	if err != nil {
		return time.Time{}, err
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return time.Unix(st.Ctim.Sec, st.Ctim.Nsec), nil
	}
	return info.ModTime(), nil
}

// Fill puts the values in the placeholders of a command: {profile}, {downloads}, {proxy}, {url}.
func Fill(args []string, values map[string]string) []string {
	out := make([]string, len(args))
	for i, a := range args {
		for k, v := range values {
			a = strings.ReplaceAll(a, "{"+k+"}", v)
		}
		out[i] = a
	}
	return out
}

// Lock takes her profile for one run, without waiting: ErrBusy when another run has it.
func Lock(p home.Paths) (func(), error) {
	if err := os.MkdirAll(p.State, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(p.State, "browser.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrBusy
		}
		return nil, err
	}
	return func() { syscall.Flock(int(f.Fd()), syscall.LOCK_UN); f.Close() }, nil
}

// Entry is the command of her browser's MCP server for one run: the command of config.json,
// filled.
func Entry(c home.Config, profile, downloads, proxy string) (string, []string, error) {
	if len(c.Browser.Command) == 0 {
		return "", nil, fmt.Errorf("no browser in config.json")
	}
	args := Fill(c.Browser.Command, map[string]string{"profile": profile, "downloads": downloads, "proxy": proxy})
	return args[0], args[1:], nil
}

// GivenUp says, in the person's language, each guarantee config.json gives up, one per line; ""
// when it gives up none.
func GivenUp(lang string, b home.Browser) string {
	var out []string
	for _, g := range []string{home.WithoutProxy, home.WithoutProfile} {
		if b.Gives(g) {
			out = append(out, say.Say(lang, "browser_without_"+g))
		}
	}
	return strings.Join(out, "\n")
}

// Denied are the names Claude Code gives the tools config.json denies and does not list: refused
// by name, on top of allowing only the listed ones.
func Denied(c home.Config) []string {
	var out []string
	for _, t := range c.Browser.Deny {
		if !slices.Contains(c.Browser.Tools, t) {
			out = append(out, "mcp__"+Server+"__"+t)
		}
	}
	return out
}

// Tools are the names Claude Code gives the browser's allowed tools.
func Tools(c home.Config) []string {
	out := make([]string, len(c.Browser.Tools))
	for i, t := range c.Browser.Tools {
		out[i] = "mcp__" + Server + "__" + t
	}
	return out
}
