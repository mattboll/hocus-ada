// Package dream runs the nightly consolidation of her memory, and the digest, a short pass after
// a conversation. Both read only your journal, her memory and the registry, never what readers
// read (I15); both write only her memory (docs/architecture.md § 3.4, § 3.7; docs/memory.md § 8).
package dream

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/mattboll/hocus-ada/internal/clock"
	"github.com/mattboll/hocus-ada/internal/form"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/journal"
	"github.com/mattboll/hocus-ada/internal/memory"
	"github.com/mattboll/hocus-ada/internal/prompt"
	"github.com/mattboll/hocus-ada/internal/reader"
	"github.com/mattboll/hocus-ada/internal/registry"
	"github.com/mattboll/hocus-ada/internal/run"
	"github.com/mattboll/hocus-ada/internal/thread"
	"github.com/mattboll/hocus-ada/internal/turn"
)

// Limits of the two runs (I19).
const (
	DreamTurns    = 150
	DreamTimeout  = 40 * time.Minute
	DigestTurns   = 40
	DigestTimeout = 10 * time.Minute
	// JournalLimit is how much of your journal a run is given, its most recent part.
	JournalLimit = 400_000
)

// Categories are what can go wrong, which the dream counts (docs/architecture.md § 3.7).
var Categories = []string{
	"needless_approval", "repeated_message", "truncated_message", "guessed_instead_of_asking",
	"impossible_permissions", "impossible_missing_tool", "site_refused", "answer_corrected",
	"budget_reached",
}

// WentWrong is the dream's form: a count per category.
func WentWrong() form.Form {
	var f form.Form
	for _, c := range Categories {
		f = append(f, form.Field{Name: c, Kind: form.Integer, Spec: "integer"})
	}
	return f
}

// Dreamer runs the dream and the digest of one folder.
type Dreamer struct {
	Paths  home.Paths
	Config home.Config
	Runner *run.Runner
	Now    func() time.Time
}

// New returns the dreamer of the folder p.
func New(p home.Paths, c home.Config) *Dreamer {
	return &Dreamer{Paths: p, Config: c, Runner: &run.Runner{Paths: p, Config: c}}
}

func (d *Dreamer) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

// Spec is the run of the dream or the digest: its own role, her folder read, her memory written,
// nothing else: no network, no server, no shell. It reads her whole memory and the whole journal:
// there is one memory (docs/architecture.md § 5.3).
func Spec(p home.Paths, kind string) (run.Spec, error) {
	var err error
	s := run.Spec{
		Kind: kind, Role: run.Dream,
		Tools: []string{"Read", "Grep", "Glob", "Edit", "Write"},
		Allow: []string{"Read(/" + p.Home + "/**)", "Grep", "Glob", "Edit(/" + p.Home + "/memory/**)"},
	}
	if kind == clock.Dream {
		s.MaxTurns, s.Timeout = DreamTurns, DreamTimeout
	} else {
		s.MaxTurns, s.Timeout = DigestTurns, DigestTimeout
	}
	return s, err
}

// Dream runs the dream. It holds her folder while it runs: an exchange waits for it.
func (d *Dreamer) Dream(ctx context.Context) (clock.Report, error) {
	unlock, err := turn.Lock(d.Paths, true)
	if err != nil {
		return clock.Report{}, err
	}
	defer unlock()
	start := d.now()
	st, err := clock.LoadState(d.Paths)
	if err != nil {
		return clock.Report{}, err
	}
	since := st.LastDream
	if err := turn.AfterWrite(d.Paths, start, "before the dream"); err != nil {
		return clock.Report{}, err
	}
	// What an older engine kept apart joins her memory, once, in a commit of its own (§ 8).
	if n, err := memory.FoldOutside(d.Paths.Home, start); err != nil {
		return clock.Report{}, err
	} else if n > 0 {
		if err := turn.AfterWrite(d.Paths, start, "memory: memory/outside folded in"); err != nil {
			return clock.Report{}, err
		}
	}
	jtext, err := journalSince(d.Paths, since)
	if err != nil {
		return clock.Report{}, err
	}
	rtext, err := registrySince(d.Paths, since)
	if err != nil {
		return clock.Report{}, err
	}
	last := "never"
	if !since.IsZero() {
		last = since.Format("2006-01-02 15:04")
	}
	spec, err := Spec(d.Paths, clock.Dream)
	if err != nil {
		return clock.Report{}, err
	}
	spec.Prompt = prompt.Task("dream", map[string]string{
		"NOW": start.Format("Monday 2 January 2006, 15:04"), "TODAY": start.Format("2006-01-02"),
		"LANGUAGE": d.Config.Lang(), "LAST": last,
		"JOURNAL": jtext, "REGISTRY": rtext, "NOTES": notesList(d.Paths.Home),
	})
	before := snapshot(d.Paths.Home)
	res, runErr := d.Runner.Start(ctx, spec)
	restored := safeguard(d.Paths.Home, before)
	msg, raw, hasForm := reader.Split(res.Text)
	var errs []error
	if len(restored) > 0 {
		errs = append(errs, flag(d.Paths.Home, start, restored))
	}
	if hasForm {
		v := form.Validate(WentWrong(), []byte(raw), form.Lists{Home: d.Paths.Home})
		var rejected []string
		for k := range v.Rejected {
			rejected = append(rejected, k)
		}
		errs = append(errs, registry.Open(d.Paths.Home).Record(registry.Entry{
			At: start, From: registry.Dream, Name: clock.Dream, Values: v.Values, Rejected: rejected,
		}))
	}
	rep := clock.Report{State: "done", Line: lastLine(msg), Cost: res.CostUSD}
	if len(restored) > 0 {
		rep.Line = strings.TrimSpace(rep.Line + "\nNotes put back as they were: " + strings.Join(restored, ", ") + ".")
	}
	if runErr != nil || res.IsError {
		rep.State = "failed"
	} else {
		errs = append(errs, clock.UpdateState(d.Paths, func(s *clock.State) error {
			s.LastDream, s.LastDigest = start, start
			return nil
		}))
		// Each thread starts the day clean: her sessions end, her memory and your journal stay.
		errs = append(errs, thread.OpenStore(d.Paths.State).EndSessions())
	}
	errs = append(errs, turn.AfterWrite(d.Paths, d.now(), "dream of "+start.Format("2006-01-02")))
	return rep, errors.Join(append([]error{runErr}, errs...)...)
}

// Digest runs the digest on what was said since the last one, if the person said anything.
func (d *Dreamer) Digest(ctx context.Context) (clock.Report, error) {
	unlock, err := turn.Lock(d.Paths, true)
	if err != nil {
		return clock.Report{}, err
	}
	defer unlock()
	start := d.now()
	st, err := clock.LoadState(d.Paths)
	if err != nil {
		return clock.Report{}, err
	}
	since := st.LastDigest
	if st.LastDream.After(since) {
		since = st.LastDream
	}
	entries, err := journal.OpenYours(d.Paths).Since(since)
	if err != nil {
		return clock.Report{}, err
	}
	spoke := false
	for _, e := range entries {
		if e.When.After(since) && strings.HasPrefix(e.Who, thread.You+" · ") {
			spoke = true
		}
	}
	if !spoke {
		return clock.Report{State: "nothing to do"}, nil
	}
	if err := turn.AfterWrite(d.Paths, start, "before the digest"); err != nil {
		return clock.Report{}, err
	}
	jtext, err := journalSince(d.Paths, since)
	if err != nil {
		return clock.Report{}, err
	}
	spec, err := Spec(d.Paths, clock.Digest)
	if err != nil {
		return clock.Report{}, err
	}
	spec.Prompt = prompt.Task("digest", map[string]string{
		"NOW": start.Format("Monday 2 January 2006, 15:04"), "LANGUAGE": d.Config.Lang(),
		"JOURNAL": jtext, "NOTES": notesList(d.Paths.Home),
	})
	before := snapshot(d.Paths.Home)
	res, runErr := d.Runner.Start(ctx, spec)
	restored := safeguard(d.Paths.Home, before)
	var errs []error
	rep := clock.Report{State: "done", Line: lastLine(res.Text), Cost: res.CostUSD}
	if len(restored) > 0 {
		errs = append(errs, flag(d.Paths.Home, start, restored))
		rep.Line = strings.TrimSpace(rep.Line + "\nNotes put back as they were: " + strings.Join(restored, ", ") + ".")
	}
	if runErr != nil || res.IsError {
		rep.State = "failed"
	} else {
		errs = append(errs, clock.UpdateState(d.Paths, func(s *clock.State) error {
			s.LastDigest = start
			return nil
		}))
	}
	errs = append(errs, turn.AfterWrite(d.Paths, d.now(), "digest of "+start.Format("2006-01-02 15:04")))
	return rep, errors.Join(append([]error{runErr}, errs...)...)
}

// journalSince is your journal since a time, word for word, its most recent part when long; what
// an older engine marked included.
func journalSince(p home.Paths, since time.Time) (string, error) {
	entries, err := journal.OpenYours(p).Since(since)
	if err != nil {
		return "", err
	}
	var parts []string
	for _, e := range entries {
		if e.When.Before(since.Truncate(time.Minute)) {
			continue
		}
		parts = append(parts, fmt.Sprintf("%s · %s\n%s", e.When.Format("2006-01-02 15:04"), e.Who, e.Text))
	}
	s := strings.Join(parts, "\n\n")
	if len(s) > JournalLimit {
		s = "[…]\n" + s[len(s)-JournalLimit:]
	}
	return s, nil
}

func registrySince(p home.Paths, since time.Time) (string, error) {
	entries, err := registry.Open(p.Home).Since(since)
	if err != nil {
		return "", err
	}
	var lines []string
	for _, e := range entries {
		line := fmt.Sprintf("%s · %s %s", e.At.Format("2006-01-02 15:04"), e.From, e.Name)
		if e.Thread != "" {
			line += " · " + e.Thread
		}
		line += " · " + compact(e.Values)
		if len(e.Rejected) > 0 {
			line += " · rejected: " + strings.Join(e.Rejected, ", ")
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n"), nil
}

func compact(v map[string]any) string {
	keys := make([]string, 0, len(v))
	for k := range v {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s: %v", k, v[k]))
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

func notesList(homeDir string) string {
	root := filepath.Join(homeDir, memory.NotesDir)
	var out []string
	filepath.WalkDir(root, func(path string, e fs.DirEntry, err error) error {
		if err == nil && !e.IsDir() && strings.HasSuffix(path, ".md") {
			rel, _ := filepath.Rel(filepath.Join(homeDir, "memory"), path)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(out)
	return strings.Join(out, "\n")
}

func lastLine(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// MinLines is the size from which a note is kept from shrinking too much.
const MinLines = 8

// snapshot keeps her notes as they are before a run.
func snapshot(homeDir string) map[string][]byte {
	out := map[string][]byte{}
	root := filepath.Join(homeDir, memory.NotesDir)
	filepath.WalkDir(root, func(path string, e fs.DirEntry, err error) error {
		if err == nil && !e.IsDir() && strings.HasSuffix(path, ".md") {
			if b, err := os.ReadFile(path); err == nil {
				out[path] = b
			}
		}
		return nil
	})
	return out
}

func lineCount(b []byte) int {
	s := strings.TrimRight(string(b), "\n")
	if s == "" {
		return 0
	}
	return strings.Count(s, "\n") + 1
}

// safeguard puts back each note of at least MinLines lines that lost more than a quarter of them
// or disappeared, and returns their names [guaranteed] (docs/memory.md § 8).
func safeguard(homeDir string, before map[string][]byte) []string {
	var restored []string
	for path, old := range before {
		n := lineCount(old)
		if n < MinLines {
			continue
		}
		now, err := os.ReadFile(path)
		after := 0
		if err == nil {
			after = lineCount(now)
		}
		if err == nil && after*4 >= n*3 {
			continue
		}
		os.MkdirAll(filepath.Dir(path), 0o700)
		if os.WriteFile(path, old, 0o600) == nil {
			rel, _ := filepath.Rel(filepath.Join(homeDir, "memory"), path)
			restored = append(restored, fmt.Sprintf("%s (%d → %d lines)", filepath.ToSlash(rel), n, after))
		}
	}
	sort.Strings(restored)
	return restored
}

// flag says in the dream journal of the day which notes were put back.
func flag(homeDir string, day time.Time, restored []string) error {
	path := filepath.Join(homeDir, "memory", "dreams", day.Format("2006-01-02")+".md")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = fmt.Fprintf(f, "\n\n**Safeguard**: these notes would have shrunk too much; the engine put them back as they were: %s.\n", strings.Join(restored, ", "))
	return err
}
