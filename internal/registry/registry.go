// Package registry keeps the typed values the engine validated: what readers, missions, the watch
// and the dream returned, by identifier and date, never their text (docs/architecture.md § 5,
// I6, I7, I10; docs/memory.md § 2).
//
// Its format: registry/YYYY-MM.jsonl in her folder, one entry per line, appended only. Every run
// may read it; no run writes it: the floor denies it, the engine appends to it.
package registry

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"time"

	"github.com/mattboll/hocus-ada/internal/fsutil"
)

// Dir is the registry's folder in her folder.
const Dir = "registry"

// From says which kind of run returned the values.
type From string

const (
	Reader  From = "reader"
	Mission From = "mission"
	Watch   From = "watch"
	Dream   From = "dream"
	Imagine From = "imagine"
	// Designation is what the engine handed the operator from a gesture of the person: ids only.
	Designation From = "designation"
	// Sending is what the engine sent on the person's click: the sender, the addresses, how many
	// attachments; never the text.
	Sending From = "sending"
	// Agent is how an agent's run ended: its project and its closed state, never its text (I18).
	Agent From = "agent"
	// Improve is what improving proposed: counts only, never its text.
	Improve From = "improve"
	// Deposit is a file the engine put in a resource: its name and the resource's.
	Deposit From = "deposit"
)

// Entry is one validated form.
type Entry struct {
	At       time.Time      `json:"at"`
	From     From           `json:"from"`
	Name     string         `json:"name"`             // the skill, or the run
	Thread   string         `json:"thread,omitempty"` // where it was asked, when it was
	Values   map[string]any `json:"values"`
	Rejected []string       `json:"rejected,omitempty"` // field names only, never a value
}

// Registry is the registry of one folder.
type Registry struct{ dir string }

// Open returns the registry of her folder home.
func Open(home string) Registry { return Registry{filepath.Join(home, Dir)} }

// Path is the registry's folder.
func (r Registry) Path() string { return r.dir }

var nameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// Record appends an entry to the file of its month. Writers of several processes do not
// interleave: each line is written whole under a lock.
func (r Registry) Record(e Entry) error {
	switch e.From {
	case Reader, Mission, Watch, Dream, Imagine, Designation, Sending, Agent, Improve, Deposit:
	default:
		return fmt.Errorf("registry: unknown origin %q", e.From)
	}
	if !nameRE.MatchString(e.Name) {
		return fmt.Errorf("registry: bad name %q", e.Name)
	}
	if e.At.IsZero() {
		e.At = time.Now()
	}
	if e.Values == nil {
		e.Values = map[string]any{}
	}
	sort.Strings(e.Rejected)
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	return fsutil.Append(filepath.Join(r.dir, e.At.Format("2006-01")+".jsonl"), "", append(b, '\n'))
}

var monthFile = regexp.MustCompile(`^\d{4}-\d{2}\.jsonl$`)

// Since returns the entries at or after since, oldest first. A line it cannot read is skipped:
// the registry is the engine's, but a person may edit it by hand.
func (r Registry) Since(since time.Time) ([]Entry, error) {
	names, err := os.ReadDir(r.dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	first := ""
	if !since.IsZero() {
		first = since.Format("2006-01") + ".jsonl"
	}
	var out []Entry
	for _, n := range names {
		if n.IsDir() || !monthFile.MatchString(n.Name()) || n.Name() < first {
			continue
		}
		es, err := readFile(filepath.Join(r.dir, n.Name()))
		if err != nil {
			return nil, err
		}
		for _, e := range es {
			if !e.At.Before(since) {
				out = append(out, e)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b Entry) int { return a.At.Compare(b.At) })
	return out, nil
}

// Last returns the latest entry from the run named name.
func (r Registry) Last(from From, name string) (Entry, bool, error) {
	all, err := r.Since(time.Time{})
	if err != nil {
		return Entry{}, false, err
	}
	for i := len(all) - 1; i >= 0; i-- {
		if all[i].From == from && all[i].Name == name {
			return all[i], true, nil
		}
	}
	return Entry{}, false, nil
}

func readFile(path string) ([]Entry, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Entry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		var e Entry
		if json.Unmarshal(sc.Bytes(), &e) == nil && !e.At.IsZero() {
			out = append(out, e)
		}
	}
	return out, sc.Err()
}
