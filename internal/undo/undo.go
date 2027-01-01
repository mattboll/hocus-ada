// Package undo keeps what her runs change outside her folder, so that it can be taken back for 30
// days (#22, I25). Before her file tools change a file in a folder given for writing, and around
// each command of her shell, the engine keeps, in its state, out of every run's reach, a copy of
// what was there. A turn's changes are listed and put back, each path only while it is still as
// she left it: what the person changed since stays theirs.
package undo

import (
	"bufio"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"
)

// Dir is where the copies are kept, in the engine's state: no run reads or writes it.
const Dir = "undo"

// Keep is how long a change can be taken back.
const Keep = 30 * 24 * time.Hour

// A folder her shell writes is copied whole once, then only what changed: at most MaxFolder bytes
// and MaxFiles files. A bigger one is not written by her shell; her file tools, copied file by
// file, still write it.
const (
	MaxFolder = 256 << 20
	MaxFiles  = 20000
)

// ErrTooBig is a folder too big for the engine to keep a copy of before her shell writes it.
var ErrTooBig = fmt.Errorf("more than %d MiB or %d files: too big to keep a copy of", MaxFolder>>20, MaxFiles)

// Kind is what a path holds.
type Kind string

const (
	Absent Kind = ""
	File   Kind = "file"
	Folder Kind = "dir"
	Link   Kind = "link"
)

// State is what a path holds: nothing, a file (its content's sum and its mode), a folder, or a
// link (its target).
type State struct {
	Kind   Kind   `json:"kind,omitempty"`
	Sum    string `json:"sum,omitempty"`
	Mode   uint32 `json:"mode,omitempty"`
	Target string `json:"target,omitempty"`
}

// Same says whether two states hold the same thing.
func (a State) Same(b State) bool {
	return a.Kind == b.Kind && a.Sum == b.Sum && a.Target == b.Target && (a.Kind != File || a.Mode == b.Mode)
}

// Change is one path a turn changed.
type Change struct {
	At     time.Time `json:"at"`
	Turn   string    `json:"turn"`
	Thread string    `json:"thread"`
	Path   string    `json:"path"`
	Before State     `json:"before"`
	After  State     `json:"after"`
}

// What says, in one word, what the change did: created, deleted or changed.
func (c Change) What() string {
	switch {
	case c.Before.Kind == Absent:
		return "created"
	case c.After.Kind == Absent:
		return "deleted"
	}
	return "changed"
}

var turnRE = regexp.MustCompile(`^[0-9]{8}-[0-9]{6}-[0-9a-f]{6}$`)

// NewTurn names a turn: when it started, and a few random letters.
func NewTurn(now time.Time) string {
	b := make([]byte, 3)
	rand.Read(b)
	return now.UTC().Format("20060102-150405") + "-" + hex.EncodeToString(b)
}

// ValidTurn says whether id can name a turn.
func ValidTurn(id string) bool { return turnRE.MatchString(id) }

// Store is the engine's copies.
type Store struct {
	dir string
	now func() time.Time
}

// Open opens the copies in the engine's state.
func Open(state string) *Store { return &Store{dir: filepath.Join(state, Dir), now: time.Now} }

func (s *Store) lock() (func(), error) {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return nil, err
	}
	lf, err := os.OpenFile(filepath.Join(s.dir, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX); err != nil {
		lf.Close()
		return nil, err
	}
	return func() { syscall.Flock(int(lf.Fd()), syscall.LOCK_UN); lf.Close() }, nil
}

func (s *Store) object(sum string) string { return filepath.Join(s.dir, "objects", sum[:2], sum) }

// put keeps a copy of the file at path, by its content's sum.
func (s *Store) put(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	dir := filepath.Join(s.dir, "objects")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(dir, "put-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(tmp, h), f); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	sum := hex.EncodeToString(h.Sum(nil))
	dst := s.object(sum)
	if _, err := os.Stat(dst); err == nil {
		return sum, nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return "", err
	}
	return sum, os.Rename(tmp.Name(), dst)
}

// entry is a path of a folder as the last look found it: its state and its stamp, which says
// whether it must be read again.
type entry struct {
	State
	Stamp stamp `json:"stamp"`
}

type manifest struct {
	Folder  string           `json:"folder"`
	Files   map[string]entry `json:"files"`
	Pending *pending         `json:"pending,omitempty"`
}

type pending struct {
	Turn   string    `json:"turn"`
	Thread string    `json:"thread"`
	At     time.Time `json:"at"`
}

// stateOf is what path holds now; a file whose stamp is old's is not read again.
func (s *Store) stateOf(path string, old *entry) (entry, bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return entry{}, true, nil
	}
	if err != nil {
		return entry{}, false, err
	}
	st := stampOf(info)
	switch {
	case info.IsDir():
		return entry{State: State{Kind: Folder}, Stamp: st}, true, nil
	case info.Mode()&fs.ModeSymlink != 0:
		t, err := os.Readlink(path)
		return entry{State: State{Kind: Link, Target: t}, Stamp: st}, true, err
	case info.Mode().IsRegular():
		if old != nil && old.Kind == File && old.Stamp == st {
			return *old, true, nil
		}
		sum, err := s.put(path)
		return entry{State: State{Kind: File, Sum: sum, Mode: uint32(info.Mode().Perm())}, Stamp: st}, true, err
	}
	return entry{}, false, nil // a device, a pipe, a socket: not hers to change, not kept
}

// Fits says whether a folder is small enough for the engine to keep a copy of before her shell
// writes it; skip leaves out the paths she cannot change.
func Fits(folder string, skip func(string) bool) error {
	files, size := 0, int64(0)
	return filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if skip != nil && skip(path) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() {
			info, err := d.Info()
			if err == nil {
				size += info.Size()
			}
		}
		if files++; files > MaxFiles || size > MaxFolder {
			return ErrTooBig
		}
		return nil
	})
}

// scan looks at the folder, reading again only what changed since old.
func (s *Store) scan(folder string, old manifest, skip func(string) bool) (manifest, error) {
	m := manifest{Folder: folder, Files: map[string]entry{}}
	files, size := 0, int64(0)
	err := filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
		if path == folder {
			return err
		}
		if err != nil {
			return err
		}
		if skip != nil && skip(path) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel := filepath.ToSlash(strings.TrimPrefix(path, folder+string(filepath.Separator)))
		var prev *entry
		if e, ok := old.Files[rel]; ok {
			prev = &e
		}
		e, kept, err := s.stateOf(path, prev)
		if err != nil {
			return err
		}
		if !kept || e.Kind == Absent {
			return nil
		}
		if e.Kind == File {
			size += e.Stamp.Size
		}
		if files++; files > MaxFiles || size > MaxFolder {
			return ErrTooBig
		}
		m.Files[rel] = e
		return nil
	})
	return m, err
}

func diff(old, now manifest, turn, thread string, at time.Time) []Change {
	var out []Change
	for rel, e := range now.Files {
		if o, ok := old.Files[rel]; !ok || !o.State.Same(e.State) {
			out = append(out, Change{Path: filepath.Join(now.Folder, filepath.FromSlash(rel)), Before: o.State, After: e.State})
		}
	}
	for rel, o := range old.Files {
		if _, ok := now.Files[rel]; !ok {
			out = append(out, Change{Path: filepath.Join(now.Folder, filepath.FromSlash(rel)), Before: o.State})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	for i := range out {
		out[i].At, out[i].Turn, out[i].Thread = at, turn, thread
	}
	return out
}

func (s *Store) manifestPath(folder string) string {
	h := sha256.Sum256([]byte(folder))
	return filepath.Join(s.dir, "folders", hex.EncodeToString(h[:12])+".json")
}

func (s *Store) loadManifest(folder string) (manifest, error) {
	m := manifest{Folder: folder, Files: map[string]entry{}}
	b, err := os.ReadFile(s.manifestPath(folder))
	if errors.Is(err, fs.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return m, err
	}
	if m.Files == nil {
		m.Files = map[string]entry{}
	}
	return m, nil
}

func (s *Store) saveManifest(m manifest) error {
	return writeJSON(s.manifestPath(m.Folder), m)
}

func writeJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// BeforeShell is called before a command of her shell. Each folder's copy is brought up to date:
// what changed since the last look is the person's, or her file tools' (kept on their own), and
// not recorded again. A command whose end was never seen has its changes recorded now, under its
// turn; they are returned.
func (s *Store) BeforeShell(folders []string, turn, thread string, skip func(string) bool) ([]Change, error) {
	unlock, err := s.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	var recovered []Change
	for _, f := range folders {
		old, err := s.loadManifest(f)
		if err != nil {
			return recovered, err
		}
		now, err := s.scan(f, old, skip)
		if err != nil {
			return recovered, fmt.Errorf("%s: %w", f, err)
		}
		if p := old.Pending; p != nil {
			cs := diff(old, now, p.Turn, p.Thread, s.now())
			if err := s.record(cs); err != nil {
				return recovered, err
			}
			recovered = append(recovered, cs...)
		}
		now.Pending = &pending{Turn: turn, Thread: thread, At: s.now()}
		if err := s.saveManifest(now); err != nil {
			return recovered, err
		}
	}
	return recovered, nil
}

// AfterShell is called after a command of her shell: what it changed in each folder is recorded
// under its turn, and returned.
func (s *Store) AfterShell(folders []string, skip func(string) bool) ([]Change, error) {
	unlock, err := s.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	var out []Change
	for _, f := range folders {
		old, err := s.loadManifest(f)
		if err != nil {
			return out, err
		}
		if old.Pending == nil {
			continue
		}
		now, err := s.scan(f, old, skip)
		if err != nil {
			return out, fmt.Errorf("%s: %w", f, err)
		}
		cs := diff(old, now, old.Pending.Turn, old.Pending.Thread, s.now())
		if err := s.record(cs); err != nil {
			return out, err
		}
		out = append(out, cs...)
		if err := s.saveManifest(now); err != nil {
			return out, err
		}
	}
	s.pruneDaily()
	return out, nil
}

type fileCall struct {
	Turn     string    `json:"turn"`
	Thread   string    `json:"thread"`
	Folder   string    `json:"folder"`
	Path     string    `json:"path"`
	Ancestor string    `json:"ancestor"` // the nearest folder above the path that was there
	Before   State     `json:"before"`
	At       time.Time `json:"at"`
}

func (s *Store) callPath(key string) string {
	h := sha256.Sum256([]byte(key))
	return filepath.Join(s.dir, "calls", hex.EncodeToString(h[:12])+".json")
}

// BeforeFile is called before a file tool changes path, in folder: what it holds is kept, under
// key, the call's id.
func (s *Store) BeforeFile(key, folder, path, turn, thread string) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	e, _, err := s.stateOf(path, nil)
	if err != nil {
		return err
	}
	anc := filepath.Dir(path)
	for anc != folder && within(anc, folder) {
		if info, err := os.Stat(anc); err == nil && info.IsDir() {
			break
		}
		anc = filepath.Dir(anc)
	}
	return writeJSON(s.callPath(key), fileCall{Turn: turn, Thread: thread, Folder: folder, Path: path, Ancestor: anc, Before: e.State, At: s.now()})
}

// AfterFile is called after the file tool's call key: what it changed, the folders it created
// included, is recorded and returned.
func (s *Store) AfterFile(key string) ([]Change, error) {
	unlock, err := s.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	b, err := os.ReadFile(s.callPath(key))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var fc fileCall
	if err := json.Unmarshal(b, &fc); err != nil {
		return nil, err
	}
	at := s.now()
	var out []Change
	var made []string
	for d := filepath.Dir(fc.Path); d != fc.Ancestor && within(d, fc.Ancestor); d = filepath.Dir(d) {
		if info, err := os.Lstat(d); err == nil && info.IsDir() {
			made = append([]string{d}, made...)
		}
	}
	for _, d := range made {
		out = append(out, Change{At: at, Turn: fc.Turn, Thread: fc.Thread, Path: d, After: State{Kind: Folder}})
	}
	e, _, err := s.stateOf(fc.Path, nil)
	if err != nil {
		return nil, err
	}
	if !e.State.Same(fc.Before) {
		out = append(out, Change{At: at, Turn: fc.Turn, Thread: fc.Thread, Path: fc.Path, Before: fc.Before, After: e.State})
	}
	if err := s.record(out); err != nil {
		return nil, err
	}
	s.pruneDaily()
	return out, os.Remove(s.callPath(key))
}

func (s *Store) turnPath(id string) string { return filepath.Join(s.dir, "turns", id+".jsonl") }

func (s *Store) record(cs []Change) error {
	for _, c := range cs {
		if !ValidTurn(c.Turn) {
			return fmt.Errorf("%q is not a turn", c.Turn)
		}
		if err := os.MkdirAll(filepath.Join(s.dir, "turns"), 0o700); err != nil {
			return err
		}
		f, err := os.OpenFile(s.turnPath(c.Turn), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		b, _ := json.Marshal(c)
		_, err = f.Write(append(b, '\n'))
		if err := errors.Join(err, f.Close()); err != nil {
			return err
		}
	}
	return nil
}

// Turn is what one turn changed, in order.
type Turn struct {
	ID      string
	Thread  string
	At      time.Time // its first change
	Changes []Change
}

// Paths are the paths the turn changed, each once, with what it did from the first change to the
// last.
func (t Turn) Paths() []Change {
	var out []Change
	at := map[string]int{}
	for _, c := range t.Changes {
		if i, ok := at[c.Path]; ok {
			out[i].After = c.After
			continue
		}
		at[c.Path] = len(out)
		out = append(out, c)
	}
	n := 0
	for _, c := range out {
		if !c.Before.Same(c.After) {
			out[n] = c
			n++
		}
	}
	return out[:n]
}

// Load reads one turn's changes.
func (s *Store) Load(id string) (Turn, error) {
	if !ValidTurn(id) {
		return Turn{}, fmt.Errorf("%q is not a turn", id)
	}
	f, err := os.Open(s.turnPath(id))
	if errors.Is(err, fs.ErrNotExist) {
		return Turn{}, fmt.Errorf("no change of turn %s is kept", id)
	}
	if err != nil {
		return Turn{}, err
	}
	defer f.Close()
	t := Turn{ID: id}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		var c Change
		if err := json.Unmarshal(sc.Bytes(), &c); err != nil {
			return t, err
		}
		if len(t.Changes) == 0 {
			t.Thread, t.At = c.Thread, c.At
		}
		t.Changes = append(t.Changes, c)
	}
	return t, sc.Err()
}

// Turns are the turns whose changes are kept, the newest first.
func (s *Store) Turns() ([]Turn, error) {
	entries, err := os.ReadDir(filepath.Join(s.dir, "turns"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Turn
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".jsonl")
		if !ok || !ValidTurn(id) {
			continue
		}
		t, err := s.Load(id)
		if err != nil {
			return out, err
		}
		if len(t.Paths()) > 0 && s.now().Sub(t.At) < Keep {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out, nil
}

// Outcome is what taking a turn back did.
type Outcome struct {
	Back []Change // each path put back: from what it held to what it held before the turn
	Left []string // the paths left as they are, and why: changed since, or not the engine's to write
}

// Undo takes a turn back: each path it changed, still as the turn left it, is put back as it was
// before; a path changed since is left, and said. What it puts back is recorded under turn, so it
// can be taken back too. may says whether the engine may write a path now.
func (s *Store) Undo(id, turn, thread string, may func(string) bool) (Outcome, error) {
	t, err := s.Load(id)
	if err != nil {
		return Outcome{}, err
	}
	unlock, err := s.lock()
	if err != nil {
		return Outcome{}, err
	}
	defer unlock()
	paths := t.Paths()
	// What comes back is put back from the top down, what goes away from the bottom up.
	sort.SliceStable(paths, func(i, j int) bool {
		a, b := paths[i].Before.Kind != Absent, paths[j].Before.Kind != Absent
		if a != b {
			return a
		}
		if a {
			return paths[i].Path < paths[j].Path
		}
		return paths[i].Path > paths[j].Path
	})
	var o Outcome
	at := s.now()
	for _, c := range paths {
		if may != nil && !may(c.Path) {
			o.Left = append(o.Left, c.Path+": not in a folder given for writing now")
			continue
		}
		cur, _, err := s.stateOf(c.Path, nil)
		if err != nil {
			o.Left = append(o.Left, c.Path+": "+err.Error())
			continue
		}
		if cur.State.Same(c.Before) {
			continue // as it was already
		}
		if !cur.State.Same(c.After) {
			o.Left = append(o.Left, c.Path+": changed since")
			continue
		}
		if err := s.putBack(c.Path, cur.State, c.Before); err != nil {
			o.Left = append(o.Left, c.Path+": "+err.Error())
			continue
		}
		o.Back = append(o.Back, Change{At: at, Turn: turn, Thread: thread, Path: c.Path, Before: cur.State, After: c.Before})
	}
	return o, s.record(o.Back)
}

// putBack makes path hold want, from cur.
func (s *Store) putBack(path string, cur, want State) error {
	switch want.Kind {
	case Absent:
		return os.Remove(path) // a folder only when empty
	case Folder:
		if cur.Kind != Absent {
			if err := os.Remove(path); err != nil {
				return err
			}
		}
		return os.Mkdir(path, 0o755)
	case Link:
		if cur.Kind == Folder {
			return errors.New("a folder is there now")
		}
		if cur.Kind != Absent {
			if err := os.Remove(path); err != nil {
				return err
			}
		}
		return os.Symlink(want.Target, path)
	case File:
		if cur.Kind == Folder {
			return errors.New("a folder is there now")
		}
		src, err := os.Open(s.object(want.Sum))
		if err != nil {
			return fmt.Errorf("its copy is gone: %w", err)
		}
		defer src.Close()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		tmp, err := os.CreateTemp(filepath.Dir(path), ".undo-*")
		if err != nil {
			return err
		}
		defer os.Remove(tmp.Name())
		if _, err := io.Copy(tmp, src); err != nil {
			tmp.Close()
			return err
		}
		if err := errors.Join(tmp.Chmod(fs.FileMode(want.Mode)), tmp.Close()); err != nil {
			return err
		}
		if cur.Kind == Link {
			os.Remove(path)
		}
		return os.Rename(tmp.Name(), path)
	}
	return fmt.Errorf("cannot put back a %q", want.Kind)
}

// pruneDaily prunes at most once a day.
func (s *Store) pruneDaily() {
	stamp := filepath.Join(s.dir, "pruned")
	if info, err := os.Stat(stamp); err == nil && s.now().Sub(info.ModTime()) < 24*time.Hour {
		return
	}
	if s.prune() == nil {
		os.WriteFile(stamp, nil, 0o600)
		now := s.now()
		os.Chtimes(stamp, now, now)
	}
}

// prune forgets the turns older than Keep, the file calls whose end never came, and the copies
// nothing refers to any more. The store is locked.
func (s *Store) prune() error {
	keep := map[string]bool{}
	turns, _ := os.ReadDir(filepath.Join(s.dir, "turns"))
	for _, e := range turns {
		path := filepath.Join(s.dir, "turns", e.Name())
		id, _ := strings.CutSuffix(e.Name(), ".jsonl")
		t, err := s.Load(id)
		if err != nil {
			continue
		}
		last := t.At
		if n := len(t.Changes); n > 0 {
			last = t.Changes[n-1].At
		}
		if s.now().Sub(last) >= Keep {
			os.Remove(path)
			continue
		}
		for _, c := range t.Changes {
			keep[c.Before.Sum], keep[c.After.Sum] = true, true
		}
	}
	shells, _ := os.ReadDir(filepath.Join(s.dir, "shell"))
	for _, e := range shells {
		if info, err := e.Info(); err == nil && s.now().Sub(info.ModTime()) >= 24*time.Hour {
			os.Remove(filepath.Join(s.dir, "shell", e.Name()))
		}
	}
	calls, _ := os.ReadDir(filepath.Join(s.dir, "calls"))
	for _, e := range calls {
		path := filepath.Join(s.dir, "calls", e.Name())
		var fc fileCall
		b, err := os.ReadFile(path)
		if err == nil && json.Unmarshal(b, &fc) == nil && s.now().Sub(fc.At) < 24*time.Hour {
			keep[fc.Before.Sum] = true
			continue
		}
		os.Remove(path)
	}
	folders, _ := os.ReadDir(filepath.Join(s.dir, "folders"))
	for _, e := range folders {
		var m manifest
		b, err := os.ReadFile(filepath.Join(s.dir, "folders", e.Name()))
		if err != nil || json.Unmarshal(b, &m) != nil {
			continue
		}
		for _, f := range m.Files {
			keep[f.Sum] = true
		}
	}
	return filepath.WalkDir(filepath.Join(s.dir, "objects"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if !keep[d.Name()] && !strings.HasPrefix(d.Name(), "put-") {
			os.Remove(path)
		}
		return nil
	})
}

// SetShell notes the folders her shell writes in a turn, as the engine gave them when it started
// the turn: each is copied before her commands, and what they change recorded after.
func (s *Store) SetShell(turn string, folders []string) error {
	if !ValidTurn(turn) {
		return fmt.Errorf("%q is not a turn", turn)
	}
	return writeJSON(filepath.Join(s.dir, "shell", turn+".json"), folders)
}

// ShellFolders are the folders her shell writes in a turn; none when the engine noted none.
func (s *Store) ShellFolders(turn string) ([]string, error) {
	if !ValidTurn(turn) {
		return nil, nil
	}
	b, err := os.ReadFile(filepath.Join(s.dir, "shell", turn+".json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	return out, json.Unmarshal(b, &out)
}

// Once says whether something is said for the first time: a folder too big for her shell is told
// to the person once, not at every turn.
func (s *Store) Once(what string) bool {
	h := sha256.Sum256([]byte(what))
	path := filepath.Join(s.dir, "said", hex.EncodeToString(h[:12]))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return false
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return false
	}
	f.Close()
	return true
}

// Forget drops the copies of the folders not given for writing any more: their last look, and
// what only it kept.
func (s *Store) Forget(folders []string) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	given := map[string]bool{}
	for _, f := range folders {
		given[s.manifestPath(f)] = true
	}
	entries, _ := os.ReadDir(filepath.Join(s.dir, "folders"))
	for _, e := range entries {
		if path := filepath.Join(s.dir, "folders", e.Name()); !given[path] {
			os.Remove(path)
		}
	}
	return nil
}

func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
