package event

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/project"
	"github.com/mattboll/hocus-ada/internal/say"
)

// How the engine watches a project's forge.
const (
	Every    = 10 * time.Minute // a project with a standing instruction is read this often, on the clock
	Cooldown = time.Hour        // after an agent an event started, the next waits this long, per project
)

// Dir is where the engine remembers each project's events, in its state.
const Dir = "events"

// Watch reads a project's events and starts, for each new one it has a standing instruction for,
// an agent with that instruction and the event's typed values only.
type Watch struct {
	Paths  home.Paths
	Config home.Config
	Forges Forges
	// Remote reads a project's forge from its folder; by default its origin.
	Remote func(ctx context.Context, path string) (Remote, error)
	// Start starts an agent of the project with the instruction, and returns its id.
	Start func(project, instruction string) (string, error)
	Post  func(door.Command)
	Now   func() time.Time
}

// seen is what the engine remembers of a project's events.
type seen struct {
	Keys      map[string]time.Time `json:"keys"`       // the events read, by key, when first read
	LastAgent time.Time            `json:"last_agent"` // when an event last started an agent
	// Repos are a group's repositories already read once: one read for the first time is a
	// baseline, as the project's first read is (#108).
	Repos []string `json:"repos,omitempty"`
}

func (w *Watch) now() time.Time {
	if w.Now != nil {
		return w.Now()
	}
	return time.Now()
}

// Run reads the events of the project name and answers the new ones. The first read only
// remembers what is there: an event older than the standing instruction starts nothing. It
// returns how many agents it started.
func (w *Watch) Run(ctx context.Context, name string) (int, error) {
	ps, err := project.Load(w.Paths.Home)
	if err != nil {
		return 0, err
	}
	pr, ok := ps[name]
	if !ok || len(pr.On) == 0 {
		return 0, nil
	}
	remote := w.Remote
	if remote == nil {
		remote = RemoteOf
	}
	unlock, err := lock(filepath.Join(w.Paths.State, Dir, name+".lock"))
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return 0, nil // the last read is still going
	}
	if err != nil {
		return 0, err
	}
	defer unlock()
	st, first, err := w.load(name)
	if err != nil {
		return 0, err
	}
	kinds := make([]string, 0, len(pr.On))
	for _, k := range project.Events {
		if strings.TrimSpace(pr.On[k]) != "" {
			kinds = append(kinds, k)
		}
	}
	now := w.now()
	var fresh []Event
	var errs []error
	// Each repository of the project: itself, or each of its group, with its branch and the
	// token for its forge's host. A group's keys name the repository: its numbers are its own.
	for _, u := range pr.Units() {
		r, err := remote(ctx, u.Dir)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		token, err := project.TokenFor(w.Paths, name, r.Host)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		baseline := first || pr.Group() && !slices.Contains(st.Repos, u.Name)
		prefix := ""
		if pr.Group() {
			prefix = u.Name + "/"
		}
		read := true
		for _, k := range kinds {
			evs, err := w.Forges.Read(ctx, r, u.Branch, token, []string{k})
			if err != nil {
				errs, read = append(errs, err), false
				continue
			}
			key := func(e Event) string { return k + ":" + prefix + strings.TrimPrefix(e.Key(), k+":") }
			// An event no longer there is forgotten: a review that asks for changes again is new.
			there := map[string]bool{}
			for _, e := range evs {
				there[key(e)] = true
			}
			for x := range st.Keys {
				if rest, ok := strings.CutPrefix(x, k+":"+prefix); ok && !there[x] && (prefix != "" || !strings.Contains(rest, "/")) {
					delete(st.Keys, x)
				}
			}
			// The forge lists the newest first: they are answered oldest first.
			slices.Reverse(evs)
			for _, e := range evs {
				if _, ok := st.Keys[key(e)]; ok {
					continue
				}
				st.Keys[key(e)] = now
				if !baseline {
					fresh = append(fresh, e)
				}
			}
		}
		if read && pr.Group() && !slices.Contains(st.Repos, u.Name) {
			st.Repos = append(st.Repos, u.Name)
		}
	}
	lang := w.Config.Lang()
	started := 0
	for _, e := range fresh {
		what := e.What(lang)
		if !st.LastAgent.IsZero() && now.Sub(st.LastAgent) < Cooldown {
			w.post(say.Say(lang, "event_cooldown", name, what, e.URL()))
			continue
		}
		instruction := strings.TrimSpace(pr.On[e.Kind]) + "\n\nWhat started you, as the engine read it on the forge:\n" + e.Lines()
		id, err := w.Start(name, instruction)
		if err != nil {
			errs = append(errs, err)
			w.post(say.Say(lang, "event_failed", name, what, err))
			continue
		}
		st.LastAgent = now
		started++
		w.post(say.Say(lang, "event_started", name, what, e.URL(), id))
	}
	return started, errors.Join(append(errs, w.save(name, st))...)
}

// What says the event to the person, in a few words of the engine's.
func (e Event) What(lang string) string {
	if e.Kind == project.CIFailed {
		return say.Say(lang, "event_ci_failed", e.Branch, e.Run)
	}
	return say.Say(lang, "event_changes_requested", e.Number, e.Branch)
}

func (w *Watch) post(text string) {
	if w.Post != nil {
		w.Post(door.Command{Type: door.Post, Thread: door.General, Headline: text, Text: text})
	}
}

func (w *Watch) path(name string) string { return filepath.Join(w.Paths.State, Dir, name+".json") }

func (w *Watch) load(name string) (seen, bool, error) {
	b, err := os.ReadFile(w.path(name))
	if errors.Is(err, os.ErrNotExist) {
		return seen{Keys: map[string]time.Time{}}, true, nil
	}
	if err != nil {
		return seen{}, false, err
	}
	var s seen
	if err := json.Unmarshal(b, &s); err != nil {
		return seen{}, false, fmt.Errorf("%s: %w", w.path(name), err)
	}
	if s.Keys == nil {
		s.Keys = map[string]time.Time{}
	}
	return s, false, nil
}

func (w *Watch) save(name string, s seen) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := w.path(name) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, w.path(name))
}

func lock(path string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, err
	}
	return func() { syscall.Flock(int(f.Fd()), syscall.LOCK_UN); f.Close() }, nil
}
