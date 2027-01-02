// Package clock shows reminders at their time and starts the recurring runs: the dream, the
// digest, the watch, imagining and the missions (docs/architecture.md § 3.3, I3, I19;
// docs/memory.md § 7, § 8).
package clock

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/mattboll/hocus-ada/internal/designate"
	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/event"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/journal"
	"github.com/mattboll/hocus-ada/internal/memory"
	"github.com/mattboll/hocus-ada/internal/notify"
	"github.com/mattboll/hocus-ada/internal/project"
	"github.com/mattboll/hocus-ada/internal/reader"
	"github.com/mattboll/hocus-ada/internal/routine"
	"github.com/mattboll/hocus-ada/internal/run"
	"github.com/mattboll/hocus-ada/internal/say"
	"github.com/mattboll/hocus-ada/internal/schedule"
	"github.com/mattboll/hocus-ada/internal/thread"
	"github.com/mattboll/hocus-ada/internal/turn"
)

const (
	// Quiet is how long nothing must have been said before the digest starts.
	Quiet = 20 * time.Minute
	// LateAfter is how late a reminder is said to be late.
	LateAfter = 10 * time.Minute
)

// The recurring runs of config.json's schedule, and the others the clock starts.
const (
	Dream     = "dream"
	Digest    = "digest"
	Watch     = "watch"
	Imagine   = "imagine"
	Improve   = "improve" // after a dream, on its own schedule (config.json's improve)
	Mission   = "mission"
	Routine   = "routine"   // a routine of settings/routines.json, as a turn she starts herself
	Designate = "designate" // a designation of settings/designations.json, every few minutes
	Events    = "events"    // a project's forge, read for its standing instructions (#103)
)

// Clock is the clock of one folder.
type Clock struct {
	Paths  home.Paths
	Config home.Config
	Now    func() time.Time
	// Start starts a background run without waiting for it; by default the engine itself:
	// assistant run <kind> [name] <folder>.
	Start func(kind, name string) error
	// Post gives a message to the person through their door; by default through the outbox.
	Post func(door.Command) error
	// Notify shows a desktop notification, when no door is set up.
	Notify func(title, text, thread string) error
	Log    io.Writer
}

// New returns the clock of the folder p.
func New(p home.Paths, c home.Config) *Clock {
	k := &Clock{Paths: p, Config: c, Log: os.Stderr}
	k.Start = k.startDetached
	k.Post = door.OpenOutbox(p.State).Put
	k.Notify = func(title, text, th string) error { return notify.Notify(p, c, title, text, th, k.Log) }
	return k
}

func (k *Clock) now() time.Time {
	if k.Now != nil {
		return k.Now()
	}
	return time.Now()
}

// Tick does what is due: the reminders and what to tell, the recurring runs, the digest. Two
// ticks never run at once: the second one does nothing.
func (k *Clock) Tick() error {
	unlock, err := lockFile(filepath.Join(k.Paths.State, "clock.lock"), false)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return nil
	}
	if err != nil {
		return err
	}
	defer unlock()
	now := k.now()
	return errors.Join(k.deliver(now), k.jobs(now), k.digest(now))
}

// deliver shows the due lines of reminders.md and to-tell.md, marks them sent and writes them in
// your journal. While an exchange holds her folder, it waits for the next tick.
func (k *Clock) deliver(now time.Time) error {
	unlock, err := turn.Lock(k.Paths, false)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return nil
	}
	if err != nil {
		return err
	}
	defer unlock()
	threads, err := thread.List(k.Paths.Home, say.Say(k.Config.Lang(), "general"))
	if err != nil {
		return err
	}
	shown := 0
	var errs []error
	for _, f := range []string{memory.RemindersFile, memory.ToTellFile} {
		n, err := k.deliverFile(f, threads, now)
		shown += n
		errs = append(errs, err)
	}
	if shown > 0 {
		errs = append(errs, turn.AfterWrite(k.Paths, now, "clock: shown at their time"))
	}
	return errors.Join(errs...)
}

var (
	datedRE = regexp.MustCompile(`^- (\d{4}-\d\d-\d\d \d\d:\d\d) · (.+)$`)
	tagRE   = regexp.MustCompile(`^\[([a-z0-9][a-z0-9-]{0,39})\]\s*`)
)

func (k *Clock) deliverFile(rel string, threads []thread.Thread, now time.Time) (int, error) {
	path := filepath.Join(k.Paths.Home, rel)
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	lines := strings.Split(string(b), "\n")
	shown := 0
	var errs []error
	for i, l := range lines {
		m := datedRE.FindStringSubmatch(strings.TrimRight(l, " "))
		if m == nil || memory.Sent(l) {
			continue
		}
		when, err := time.ParseInLocation("2006-01-02 15:04", m[1], now.Location())
		if err != nil || when.After(now) {
			continue
		}
		name, text := door.General, m[2]
		if t := tagRE.FindStringSubmatch(text); t != nil {
			name, text = t[1], strings.TrimSpace(text[len(t[0]):])
		}
		th := thread.Find(threads, name)
		late := ""
		if now.Sub(when) > LateAfter {
			late = say.Say(k.Config.Lang(), "late")
		}
		errs = append(errs, k.show(th, text+late, now))
		lines[i] = strings.TrimRight(l, " ") + " · sent " + now.Format("2006-01-02 15:04")
		shown++
	}
	if shown == 0 {
		return 0, errors.Join(errs...)
	}
	errs = append(errs, os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o600))
	return shown, errors.Join(errs...)
}

// show gives a line to the person: through their door when one is set up, else on the desktop.
func (k *Clock) show(th thread.Thread, text string, now time.Time) error {
	var err error
	if len(k.Config.Doors) > 0 {
		err = k.Post(door.Command{Type: door.Post, ID: thread.NewPostID(), Thread: th.Name, Title: th.Title,
			Headline: turn.Headline(text), Text: text})
	} else {
		err = k.Notify(th.Title, turn.Headline(text), th.Name)
	}
	return errors.Join(err, journal.OpenYours(k.Paths).Append(now, thread.Who("clock", th.Name), "Shown: "+text))
}

// Job is a recurring run: a kind of config.json's schedule, a mission, or a designation.
type Job struct {
	Kind, Name, Expr string
	Every            time.Duration // instead of Expr: a designation's interval
}

func (j Job) key() string {
	if j.Every > 0 {
		return j.Kind + ":" + j.Name + "|every " + j.Every.String()
	}
	return j.Kind + ":" + j.Name + "|" + j.Expr
}

func (j Job) schedule() (schedule.Schedule, error) {
	if j.Every > 0 {
		return schedule.Every(j.Every), nil
	}
	return schedule.Parse(j.Expr)
}

// Jobs lists the recurring runs: config.json's schedule, then each skill with a schedule.
func (k *Clock) Jobs() []Job {
	var out []Job
	kinds := make([]string, 0, len(k.Config.Schedule))
	for kind := range k.Config.Schedule {
		kinds = append(kinds, kind)
	}
	sort.Strings(kinds)
	for _, kind := range kinds {
		if expr := k.Config.Schedule[kind]; expr != "" {
			out = append(out, Job{Kind: kind, Expr: expr})
		}
	}
	names, _ := filepath.Glob(filepath.Join(k.Paths.Home, reader.SkillsDir, "*.md"))
	sort.Strings(names)
	for _, f := range names {
		name := strings.TrimSuffix(filepath.Base(f), ".md")
		if sk, err := reader.LoadSkill(k.Paths.Home, name); err == nil && sk.Schedule != "" {
			out = append(out, Job{Kind: Mission, Name: name, Expr: sk.Schedule})
		}
	}
	if rs, err := routine.Load(k.Paths.Home); err == nil {
		for _, name := range rs.Names() {
			out = append(out, Job{Kind: Routine, Name: name, Expr: rs[name].Schedule})
		}
	} else {
		fmt.Fprintln(k.Log, "clock:", err)
	}
	if ps, err := project.Load(k.Paths.Home); err == nil {
		for _, name := range ps.Names() {
			if len(ps[name].On) > 0 {
				out = append(out, Job{Kind: Events, Name: name, Every: event.Every})
			}
		}
	} else {
		fmt.Fprintln(k.Log, "clock:", err)
	}
	if ds, err := designate.Load(k.Paths.Home); err == nil {
		for _, name := range ds.Names() {
			out = append(out, Job{Kind: Designate, Name: name, Every: time.Duration(ds[name].Every) * time.Minute})
		}
	} else {
		fmt.Fprintln(k.Log, "clock:", err)
	}
	return out
}

// jobs starts each recurring run that is due. A job seen for the first time, or whose schedule
// changed, is scheduled from now; one that disappeared is forgotten.
func (k *Clock) jobs(now time.Time) error {
	var errs []error
	err := UpdateState(k.Paths, func(s *State) error {
		next := map[string]string{}
		for _, j := range k.Jobs() {
			sc, err := j.schedule()
			if err != nil {
				errs = append(errs, fmt.Errorf("%s %s: %w", j.Kind, j.Name, err))
				continue
			}
			at, seen := s.Next[j.key()]
			if seen && at != "" {
				t, err := time.Parse(time.RFC3339, at)
				if err != nil || t.After(now) {
					next[j.key()] = at
					continue
				}
				errs = append(errs, k.Start(j.Kind, j.Name))
			} else if seen {
				next[j.key()] = "" // no time left
				continue
			}
			if t, err := sc.Next(now); err == nil {
				next[j.key()] = t.Format(time.RFC3339)
			} else {
				next[j.key()] = ""
			}
		}
		s.Next = next
		return nil
	})
	return errors.Join(append(errs, err)...)
}

// digest starts the digest when the person spoke since the last one and nothing has been said
// for a while.
func (k *Clock) digest(now time.Time) error {
	s, err := LoadState(k.Paths)
	if err != nil {
		return err
	}
	since := s.LastDigest
	if s.DigestStarted.After(since) {
		since = s.DigestStarted
	}
	if limit := now.AddDate(0, 0, -7); since.Before(limit) {
		since = limit
	}
	entries, err := journal.OpenYours(k.Paths).Since(since)
	if err != nil {
		return err
	}
	var lastYou, last time.Time
	for _, e := range entries {
		if !e.When.After(since) {
			continue
		}
		if strings.HasPrefix(e.Who, thread.You+" · ") {
			lastYou = e.When
		}
		last = e.When
	}
	if lastYou.IsZero() || now.Sub(last) < Quiet {
		return nil
	}
	return errors.Join(k.Start(Digest, ""), UpdateState(k.Paths, func(s *State) error {
		s.DigestStarted = now
		return nil
	}))
}

// startDetached starts assistant run in its own session, so that it outlives the tick.
func (k *Clock) startDetached(kind, name string) error {
	args := []string{"run", kind}
	if name != "" {
		args = append(args, name)
	}
	return run.Detach(k.Paths, append(args, k.Paths.Home)...)
}

// State is what the clock remembers, in the engine's state.
type State struct {
	Next          map[string]string `json:"next"` // job → its next time (RFC 3339), "" when none
	LastDream     time.Time         `json:"last_dream,omitzero"`
	LastDigest    time.Time         `json:"last_digest,omitzero"`
	DigestStarted time.Time         `json:"digest_started,omitzero"`
	ImproveFirst  time.Time         `json:"improve_first,omitzero"` // when improving was first due: its schedule counts from it
	LastImprove   time.Time         `json:"last_improve,omitzero"`
}

func statePath(p home.Paths) string { return filepath.Join(p.State, "clock.json") }

// LoadState reads the clock's state; a missing one is empty.
func LoadState(p home.Paths) (State, error) {
	s := State{Next: map[string]string{}}
	b, err := os.ReadFile(statePath(p))
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return State{Next: map[string]string{}}, nil // rebuilt from now on
	}
	if s.Next == nil {
		s.Next = map[string]string{}
	}
	return s, nil
}

// UpdateState changes the clock's state under a lock: the clock and the runs it started write it.
func UpdateState(p home.Paths, change func(*State) error) error {
	unlock, err := lockFile(statePath(p)+".lock", true)
	if err != nil {
		return err
	}
	defer unlock()
	s, err := LoadState(p)
	if err != nil {
		return err
	}
	if err := change(&s); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := statePath(p) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, statePath(p))
}

func lockFile(path string, wait bool) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	how := syscall.LOCK_EX
	if !wait {
		how |= syscall.LOCK_NB
	}
	if err := syscall.Flock(int(f.Fd()), how); err != nil {
		f.Close()
		return nil, err
	}
	return func() { syscall.Flock(int(f.Fd()), syscall.LOCK_UN); f.Close() }, nil
}
