// Package thread holds her threads: the list, the state of each, its sessions (one Claude Code
// session per run) and the routing of what the person writes (docs/conversations.md § 2, I9).
package thread

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/mattboll/hocus-ada/internal/door"
)

// Thread is a topic of conversation.
type Thread struct {
	Name     string
	Title    string
	Archived bool
}

// ListFile is the list of threads in her folder: the operator reads it, only the engine writes it.
const ListFile = "memory/threads.md"

var line = regexp.MustCompile(`^- ([a-z0-9][a-z0-9-]{0,39}) · (.+?)(?: · (archived))?\s*$`)

// List returns her threads, the general one first. generalTitle names it in her language.
func List(home, generalTitle string) ([]Thread, error) {
	out := []Thread{{Name: door.General, Title: generalTitle}}
	b, err := os.ReadFile(filepath.Join(home, ListFile))
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	for _, l := range strings.Split(string(b), "\n") {
		m := line.FindStringSubmatch(strings.TrimSpace(l))
		if m == nil || m[1] == door.General {
			continue
		}
		out = append(out, Thread{Name: m[1], Title: strings.TrimSpace(m[2]), Archived: m[3] != ""})
	}
	return out, nil
}

// Find returns the thread named name, or the general one when there is none.
func Find(threads []Thread, name string) Thread {
	for _, t := range threads {
		if t.Name == name {
			return t
		}
	}
	return threads[0]
}

// Set creates or changes a thread in the list: a new title when title is not empty, archived
// or not when archived is not nil. Only the engine calls it: on the person's yes, or when they
// change a thread in a door.
func Set(home, name, title string, archived *bool) error {
	if !door.ValidThread(name) {
		return fmt.Errorf("bad thread name %q", name)
	}
	if name == door.General {
		return nil
	}
	title = strings.Join(strings.Fields(strings.ReplaceAll(title, "·", "-")), " ")
	p := filepath.Join(home, ListFile)
	b, err := os.ReadFile(p)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(b) == 0 {
		lines = []string{"# Threads", ""}
	}
	render := func(n, t string, a bool) string {
		s := "- " + n + " · " + t
		if a {
			s += " · archived"
		}
		return s
	}
	found := false
	for i, l := range lines {
		m := line.FindStringSubmatch(strings.TrimSpace(l))
		if m == nil || m[1] != name {
			continue
		}
		t, a := m[2], m[3] != ""
		if title != "" {
			t = title
		}
		if archived != nil {
			a = *archived
		}
		lines[i] = render(name, t, a)
		found = true
	}
	if !found {
		if title == "" {
			title = name
		}
		lines = append(lines, render(name, title, archived != nil && *archived))
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}
