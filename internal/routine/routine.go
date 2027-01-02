// Package routine reads her routines: a text and a schedule each, in settings/routines.json, which
// she writes herself when the person asks for one. The clock runs each due one as a turn she
// starts herself (docs/architecture.md § 3, § 5.2).
package routine

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/schedule"
)

// File is where her routines are, in her folder.
const File = "settings/routines.json"

// Routine is one routine: what she does, when, and in which thread.
type Routine struct {
	Text     string `json:"text"`             // what to do, as the person asked it
	Schedule string `json:"schedule"`         // internal/schedule: "Mon 08:00", "*-*-01 09:00", "daily"
	Thread   string `json:"thread,omitempty"` // the general thread when empty
}

// Routines are her routines by name.
type Routines map[string]Routine

var nameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)

// Load reads her routines; a missing file has none. A routine that does not hold is an error
// that names it, so that she sees it and fixes it.
func Load(home string) (Routines, error) {
	b, err := os.ReadFile(filepath.Join(home, File))
	if errors.Is(err, os.ErrNotExist) {
		return Routines{}, nil
	}
	if err != nil {
		return nil, err
	}
	var rs Routines
	if err := json.Unmarshal(b, &rs); err != nil {
		return nil, fmt.Errorf("%s: %w", File, err)
	}
	for name, r := range rs {
		if err := r.check(name); err != nil {
			return nil, fmt.Errorf("%s: %w", File, err)
		}
	}
	return rs, nil
}

func (r Routine) check(name string) error {
	switch {
	case !nameRE.MatchString(name):
		return fmt.Errorf("routine %q: a name is lowercase letters, digits, - or _", name)
	case strings.TrimSpace(r.Text) == "":
		return fmt.Errorf("routine %s: no text", name)
	case r.Thread != "" && !door.ValidThread(r.Thread):
		return fmt.Errorf("routine %s: bad thread %q", name, r.Thread)
	}
	if _, err := schedule.Parse(r.Schedule); err != nil {
		return fmt.Errorf("routine %s: %w", name, err)
	}
	return nil
}

// Names returns the routines' names, sorted.
func (rs Routines) Names() []string {
	out := make([]string, 0, len(rs))
	for n := range rs {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}
