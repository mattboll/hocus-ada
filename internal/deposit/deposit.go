// Package deposit puts a file a reader returned in one of the person's resources: as soon as the
// form is validated for a resource written freely, on the person's click otherwise. The deposit
// is a short acting run that reads only typed facts: the file's path, its name, the resource's
// identifier (docs/architecture.md § 3.9).
package deposit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/journal"
	"github.com/mattboll/hocus-ada/internal/mcp"
	"github.com/mattboll/hocus-ada/internal/prompt"
	"github.com/mattboll/hocus-ada/internal/rclone"
	"github.com/mattboll/hocus-ada/internal/registry"
	"github.com/mattboll/hocus-ada/internal/resources"
	"github.com/mattboll/hocus-ada/internal/run"
	"github.com/mattboll/hocus-ada/internal/say"
	"github.com/mattboll/hocus-ada/internal/thread"
	"github.com/mattboll/hocus-ada/internal/tools"
)

// Limits of a deposit's run (I19).
const (
	Kind     = "deposit"
	MaxTurns = 6
	Timeout  = 5 * time.Minute
	Budget   = 0.5
)

// Dir is where the engine keeps the deposits, in its state.
const Dir = "deposits"

// State is where a deposit stands.
type State string

const (
	Waiting    State = "waiting"    // shown, until the person decides
	Depositing State = "depositing" // its run is going
	Done       State = "done"       // the run said the file is there
	Dropped    State = "dropped"    // the person said no
	Failed     State = "failed"     // it was not done: the engine said why
	Unknown    State = "unknown"    // its run did not finish: done or not, the engine cannot know
)

// Choices on a deposit's buttons.
const (
	ChoiceDeposit = "deposit"
	ChoiceDrop    = "drop"
)

// Record is a deposit kept in the engine's state.
type Record struct {
	ID       string    `json:"id"` // the id of the post that shows it, when it waits for the person
	Thread   string    `json:"thread"`
	Title    string    `json:"title,omitempty"`
	Skill    string    `json:"skill"`
	Label    string    `json:"label"`
	Resource string    `json:"resource"` // its name in settings/resources.json
	As       string    `json:"as"`       // the resource as shown: deposited only through it unchanged
	File     string    `json:"file"`     // its absolute path
	Name     string    `json:"name"`
	Size     int64     `json:"size"`
	Sum      string    `json:"sum"`              // its content's sha256: deposited only as it was, and once
	Folder   string    `json:"folder,omitempty"` // an rclone destination's subfolder, from its sort (#64)
	State    State     `json:"state"`
	Why      string    `json:"why,omitempty"` // the engine's words, when it failed
	Created  time.Time `json:"created"`
	Decided  time.Time `json:"decided,omitzero"`
}

// Deposits keeps the deposits of one folder.
type Deposits struct {
	Paths    home.Paths
	Config   home.Config
	Post     func(door.Command) // to the person, through their door
	Yours    journal.Yours
	Registry registry.Registry
	Runner   *run.Runner
	// Lock takes the folder's exchange lock, for a deposit on the person's click: her folder has
	// one writer at a time. A deposit that follows a form is already under it, or needs none.
	Lock func() (func(), error)
	Now  func() time.Time
}

// New returns the deposits of the folder p.
func New(p home.Paths, c home.Config, post func(door.Command)) *Deposits {
	return &Deposits{Paths: p, Config: c, Post: post, Yours: journal.OpenYours(p),
		Registry: registry.Open(p.Home), Runner: &run.Runner{Paths: p, Config: c}}
}

func (d *Deposits) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

// Start deposits the file a reader of the skill returned in the resource: at once when the
// resource is written freely, after the person's click otherwise. A file already deposited in the
// resource, or waiting to be, is not deposited again. values are the typed values an rclone
// destination's sort may name.
func (d *Deposits) Start(ctx context.Context, th thread.Thread, skill, label, resource, file string, values map[string]string) error {
	return d.start(ctx, th, skill, label, resource, file, values, false)
}

// Hers deposits a file of her inbox (one the person sent, or a mission fetched) in a folder of
// the drive, when she proposes it (#64): as the resource's setting says, but on a card whenever
// she gives the values its sort names, words of hers.
func (d *Deposits) Hers(ctx context.Context, th thread.Thread, resource, file string, values map[string]string) error {
	rs, err := resources.Load(d.Paths.Home)
	if err != nil {
		return err
	}
	if res, ok := rs[resource]; !ok || res.Rclone == "" {
		return fmt.Errorf("%s is not a folder of the person's drive: a deposit of yours goes to an rclone destination (kind resource)", resource)
	}
	inbox, err := filepath.EvalSymlinks(filepath.Join(d.Paths.Home, "inbox"))
	if err != nil {
		return errors.New("there is no file in your inbox")
	}
	if !filepath.IsAbs(file) {
		file = filepath.Join(d.Paths.Home, file)
	}
	file = filepath.Clean(file)
	if rel, err := filepath.Rel(inbox, file); err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return fmt.Errorf("%s is not a file of your inbox: you deposit only what the person sent or a mission fetched", file)
	}
	lang := d.Config.Lang()
	return d.start(ctx, th, "operator", say.Say(lang, "deposit_hers"), resource, file, values, len(values) > 0)
}

func (d *Deposits) start(ctx context.Context, th thread.Thread, skill, label, resource, file string, values map[string]string, ask bool) error {
	rs, err := resources.Load(d.Paths.Home)
	if err != nil {
		return err
	}
	res, ok := rs[resource]
	if !ok || res.Tool == "" && res.Rclone == "" {
		return fmt.Errorf("the resource %s has no tool that writes it", resource)
	}
	folder := ""
	if res.Rclone != "" {
		if folder, err = resources.SortFolder(res.Sort, d.now(), values); err != nil {
			return err
		}
	}
	file, err = d.safeName(file)
	if err != nil {
		return err
	}
	size, sum, err := facts(file)
	if err != nil {
		return err
	}
	rec := Record{ID: thread.NewPostID(), Thread: th.Name, Title: th.Title, Skill: skill, Label: label,
		Resource: resource, As: res.Text(), File: file, Name: filepath.Base(file), Size: size, Sum: sum,
		Folder: folder, State: Waiting, Created: d.now()}
	if res.Write == resources.WriteFree && !ask {
		rec.State = Depositing
	}
	again := false
	if err := d.update(func(all map[string]*Record) error {
		for _, o := range all {
			if o.Resource == resource && o.Sum == sum && o.State != Dropped && o.State != Failed {
				again = true
				return nil
			}
		}
		all[rec.ID] = &rec
		return nil
	}); err != nil {
		return err
	}
	lang := d.Config.Lang()
	if again {
		d.say(rec, "deposit_already", rec.Name, resource)
		return nil
	}
	if rec.State == Depositing {
		return d.deposit(ctx, rec, res, false)
	}
	head := say.Say(lang, "deposit_headline", rec.Name, resource)
	text := head + "\n\n" + d.where(rec, res)
	d.Post(door.Command{Type: door.Post, ID: rec.ID, Ask: rec.ID, Thread: th.Name, Title: th.Title,
		Label: say.Say(lang, "deposit_label", label), Headline: head,
		Text: text, Answer: say.Say(lang, "deposit_without_buttons", rec.ID),
		Buttons: []door.Button{{Choice: ChoiceDeposit, Label: say.Say(lang, "deposit_deposit"), Style: "primary"},
			{Choice: ChoiceDrop, Label: say.Say(lang, "deposit_drop")}}})
	return nil
}

// Decide applies the person's click on the deposit shown in the post id: Deposit deposits it,
// once; Drop leaves the file where it is. It returns false when id is not a deposit's post.
func (d *Deposits) Decide(ctx context.Context, id, choice string) (bool, error) {
	// Claimed at once: a second click on the same post finds nothing to deposit.
	var rec Record
	found, was := false, State("")
	if err := d.update(func(all map[string]*Record) error {
		if q, ok := all[id]; ok {
			found, was, rec = true, q.State, *q
			if q.State == Waiting {
				q.State = Depositing
			}
		}
		return nil
	}); err != nil || !found {
		return found, err
	}
	if was != Waiting {
		d.say(rec, "deposit_was_"+string(was))
		return true, nil
	}
	if d.Lock != nil {
		unlock, err := d.Lock()
		if err != nil {
			d.close(rec, Waiting, "")
			return true, err
		}
		defer unlock()
	}
	lang := d.Config.Lang()
	if choice != ChoiceDeposit {
		d.say(rec, "deposit_dropped", rec.Name)
		return true, errors.Join(d.close(rec, Dropped, ""),
			d.journal(rec, say.Say(lang, "journal_not_deposited", rec.Name, rec.Resource)), d.commit())
	}
	res, why := d.ready(rec)
	if why != nil {
		err := d.failed(rec, why)
		return true, errors.Join(err, d.commit())
	}
	return true, errors.Join(d.deposit(ctx, rec, res, true), d.commit())
}

// ready checks that what the person saw is still what would be deposited: the resource's
// settings unchanged, the file unchanged.
func (d *Deposits) ready(rec Record) (resources.Resource, error) {
	rs, err := resources.Load(d.Paths.Home)
	if err != nil {
		return resources.Resource{}, err
	}
	res, ok := rs[rec.Resource]
	if !ok || res.Text() != rec.As {
		return res, fmt.Errorf("the resource %s changed since", rec.Resource)
	}
	if _, sum, err := facts(rec.File); err != nil || sum != rec.Sum {
		return res, errors.New("the file changed since")
	}
	return res, nil
}

// where is the deposit's file and destination, as its card says them.
func (d *Deposits) where(rec Record, res resources.Resource) string {
	lang := d.Config.Lang()
	if res.Rclone != "" {
		t, _ := rclone.ParseTarget(res.Rclone)
		text := say.Say(lang, "deposit_text_rclone", rec.Name, size2(rec.Size), t.In(rec.Folder).String())
		if res.Unzip && isZip(rec.File) {
			text += "\n" + say.Say(lang, "deposit_unzip")
		}
		return text
	}
	return say.Say(lang, "deposit_text", rec.Name, size2(rec.Size), res.ID, res.Server)
}

// deposit runs the deposit: the engine with rclone for a folder of the drive; otherwise Claude
// Code with the resource's tool that writes, and nothing else.
func (d *Deposits) deposit(ctx context.Context, rec Record, res resources.Resource, clicked bool) error {
	if res.Rclone != "" {
		return d.viaRclone(ctx, rec, res)
	}
	spec, cleanup, err := d.spec(rec, res)
	if err != nil {
		return d.failed(rec, err)
	}
	defer cleanup()
	spec.AnswersPerson = clicked
	out, err := d.Runner.Start(ctx, spec)
	// A connector takes no file in her runs today (#64): rclone does, and the person is told.
	hint := ""
	if tools.IsConnector(res.Server) {
		hint = " " + say.Say(d.Config.Lang(), "deposit_try_rclone", rec.Resource)
	}
	switch {
	case errors.Is(err, run.ErrTimeout):
		return d.unknown(rec, hint)
	case err != nil:
		return d.failed(rec, errors.New("the deposit's run did not run"), hint)
	case out.IsError:
		return d.failed(rec, errors.New("the deposit's run stopped on an error"), hint)
	}
	switch strings.Trim(strings.TrimSpace(out.Text), ".*") {
	case "DEPOSITED":
	case "FAILED":
		return d.failed(rec, fmt.Errorf("%s.%s said it was not done", res.Server, res.Tool), hint)
	default:
		return d.unknown(rec, hint)
	}
	lang := d.Config.Lang()
	now := d.now()
	err = d.close(rec, Done, "")
	e := registry.Entry{At: now, From: registry.Deposit, Name: rec.Skill, Thread: rec.Thread,
		Values: map[string]any{"file": rec.Name, "resource": rec.Resource}}
	err = errors.Join(err, d.Registry.Record(e), d.journal(rec, say.Say(lang, "journal_deposited", rec.Name, rec.Resource)))
	d.say(rec, "deposit_done", rec.Name, rec.Resource)
	return err
}

// done closes a deposit the engine made and checked, says it in one line of typed values, and
// keeps it in the registry and your journal.
func (d *Deposits) done(rec Record, line string) error {
	lang := d.Config.Lang()
	e := registry.Entry{At: d.now(), From: registry.Deposit, Name: rec.Skill, Thread: rec.Thread,
		Values: map[string]any{"file": rec.Name, "resource": rec.Resource}}
	d.say(rec, "deposit_said", line)
	return errors.Join(d.close(rec, Done, ""), d.Registry.Record(e),
		d.journal(rec, say.Say(lang, "journal_deposited", rec.Name, rec.Resource)))
}

// spec is the deposit's run: the depositor's role, no file tool, the resource's tool that writes
// allowed and nothing else, and a task of typed facts only.
func (d *Deposits) spec(rec Record, res resources.Resource) (run.Spec, func(), error) {
	tool := "mcp__" + res.Server + "__" + res.Tool
	kind := mime.TypeByExtension(strings.ToLower(filepath.Ext(rec.File)))
	if kind == "" {
		kind = "application/octet-stream"
	}
	kind, _, _ = strings.Cut(kind, ";")
	task := prompt.Task("deposit", map[string]string{
		"TOOL": tool, "PATH": rec.File, "NAME": rec.Name, "TYPE": kind, "SIZE": strconv.FormatInt(rec.Size, 10),
		"REFERENCE": "sha256:" + rec.Sum + ":" + filepath.ToSlash(rec.File), "RESOURCE": res.ID, "SERVER": res.Server,
	})
	spec := run.Spec{Kind: Kind, Role: run.Depositor, Prompt: task, Allow: []string{tool},
		MaxTurns: MaxTurns, Timeout: Timeout, Budget: Budget, Session: run.Session{Mode: run.NoSession}}
	if tools.IsConnector(res.Server) {
		spec.Connectors = true
		return spec, func() {}, nil
	}
	servers, err := mcp.Servers(d.Paths.Home)
	if err != nil {
		return spec, func() {}, err
	}
	s, ok := servers[res.Server]
	if !ok {
		return spec, func() {}, fmt.Errorf("%s is not in mcp.json", res.Server)
	}
	b, err := json.MarshalIndent(map[string]any{"mcpServers": map[string]mcp.Server{res.Server: s}}, "", "  ")
	if err != nil {
		return spec, func() {}, err
	}
	dir := filepath.Join(d.Paths.State, "mcp")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return spec, func() {}, err
	}
	path := filepath.Join(dir, "deposit-"+rec.ID+".json")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		return spec, func() {}, err
	}
	spec.MCPConfig = path
	return spec, func() { os.Remove(path) }, nil
}

// failed closes the deposit, says why in the engine's words, and journals it.
func (d *Deposits) failed(rec Record, why error, hint ...string) error {
	lang := d.Config.Lang()
	d.say(rec, "deposit_said", say.Say(lang, "deposit_failed", rec.Name, rec.Resource, why.Error())+strings.Join(hint, ""))
	return errors.Join(d.close(rec, Failed, why.Error()),
		d.journal(rec, say.Say(lang, "journal_not_deposited", rec.Name, rec.Resource)))
}

// unknown closes a deposit whose run did not say how it ended: it is not done again.
func (d *Deposits) unknown(rec Record, hint ...string) error {
	d.say(rec, "deposit_said", say.Say(d.Config.Lang(), "deposit_unknown", rec.Name, rec.Resource, rec.Resource)+strings.Join(hint, ""))
	return errors.Join(d.close(rec, Unknown, ""),
		d.journal(rec, say.Say(d.Config.Lang(), "journal_not_deposited", rec.Name, rec.Resource)))
}

// Recover closes the deposits left going when the engine stopped: nobody knows whether they
// were done, so they are not done again, and the person is told.
func (d *Deposits) Recover() error {
	var stuck []Record
	err := d.update(func(all map[string]*Record) error {
		for _, q := range all {
			if q.State == Depositing {
				stuck = append(stuck, *q)
			}
		}
		return nil
	})
	for _, rec := range stuck {
		err = errors.Join(err, d.unknown(rec))
	}
	return err
}

func (d *Deposits) close(rec Record, state State, why string) error {
	now := d.now()
	return d.update(func(all map[string]*Record) error {
		if q, ok := all[rec.ID]; ok {
			q.State, q.Why = state, why
			if state != Waiting {
				q.Decided = now
			}
		}
		return nil
	})
}

// journal writes the deposit in your journal: the file's name and the resource's, typed values.
func (d *Deposits) journal(rec Record, text string) error {
	return d.Yours.Append(d.now(), thread.Who(thread.You, rec.Thread), text)
}

func (d *Deposits) commit() error {
	return journal.CommitPaths(d.Paths.Home, "a deposit", "journal", registry.Dir)
}

// say posts a short line of the engine's in the deposit's thread.
func (d *Deposits) say(rec Record, key string, args ...any) {
	msg := say.Say(d.Config.Lang(), key, args...)
	d.Post(door.Command{Type: door.Post, ID: thread.NewPostID(), Thread: rec.Thread, Title: rec.Title, Headline: msg, Text: msg})
}

// Waiting returns the deposits waiting for the person, oldest first.
func (d *Deposits) Waiting() ([]Record, error) {
	var out []Record
	err := d.update(func(all map[string]*Record) error {
		for _, r := range all {
			if r.State == Waiting {
				out = append(out, *r)
			}
		}
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Created.Before(out[j].Created) })
	return out, err
}

// Pending says whether id is a deposit's post, whatever its state: a click on it is the deposits'.
func (d *Deposits) Pending(id string) bool {
	_, ok := d.Get(id)
	return ok
}

// Get returns the deposit shown in the post id.
func (d *Deposits) Get(id string) (Record, bool) {
	var r Record
	found := false
	d.update(func(all map[string]*Record) error {
		if q, ok := all[id]; ok {
			r, found = *q, true
		}
		return nil
	})
	return r, found
}

// Text is a deposit as `assistant deposits` shows it, as its post did.
func (d *Deposits) Text(r Record) string {
	lang := d.Config.Lang()
	server := ""
	id := ""
	if rs, err := resources.Load(d.Paths.Home); err == nil {
		if res, ok := rs[r.Resource]; ok {
			server, id = res.Server, res.ID
		}
	}
	if rs, err := resources.Load(d.Paths.Home); err == nil {
		if res, ok := rs[r.Resource]; ok && res.Rclone != "" {
			return say.Say(lang, "deposit_headline", r.Name, r.Resource) + "\n" + d.where(r, res)
		}
	}
	return say.Say(lang, "deposit_headline", r.Name, r.Resource) + "\n" +
		say.Say(lang, "deposit_text", r.Name, size2(r.Size), id, server)
}

// safeName gives the file a name the deposit's task can hold as a fact: letters, digits and a few
// marks, at most 100 characters. A file named otherwise is renamed, beside itself.
func (d *Deposits) safeName(file string) (string, error) {
	if !filepath.IsAbs(file) {
		return "", fmt.Errorf("%q is not an absolute path", file)
	}
	base := filepath.Base(file)
	ext := filepath.Ext(base)
	if !plainName(ext, 10) {
		ext = ""
	}
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	clean := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("-_ ", r) {
			return r
		}
		return '_'
	}, stem)
	if rs := []rune(clean); len(rs) > 90 {
		clean = string(rs[:90])
	}
	clean = strings.TrimSpace(clean)
	if clean == "" {
		clean = "file"
	}
	if clean+ext == base {
		return file, nil
	}
	dir := filepath.Dir(file)
	dst := filepath.Join(dir, clean+ext)
	for n := 1; ; n++ {
		if _, err := os.Lstat(dst); os.IsNotExist(err) {
			break
		}
		dst = filepath.Join(dir, fmt.Sprintf("%s-%d%s", clean, n, ext))
	}
	return dst, os.Rename(file, dst)
}

func plainName(ext string, n int) bool {
	if ext == "" || len(ext) > n {
		return false
	}
	for _, r := range ext[1:] {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

// facts are a file's size and sha256: a plain file, not a link.
func facts(file string) (int64, string, error) {
	info, err := os.Lstat(file)
	if err != nil {
		return 0, "", err
	}
	if !info.Mode().IsRegular() {
		return 0, "", fmt.Errorf("%s is not a plain file", filepath.Base(file))
	}
	f, err := os.Open(file)
	if err != nil {
		return 0, "", err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return 0, "", err
	}
	return n, hex.EncodeToString(h.Sum(nil)), nil
}

// size2 is a file's size, for a person.
func size2(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", n>>10)
	}
	return fmt.Sprintf("%d B", n)
}

// update changes the deposits under a lock, in the engine's state.
func (d *Deposits) update(change func(map[string]*Record) error) error {
	dir := filepath.Join(d.Paths.State, Dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(dir, "deposits.json")
	lf, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lf.Close()
	if err := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(lf.Fd()), syscall.LOCK_UN)
	all := map[string]*Record{}
	if b, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(b, &all); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := change(all); err != nil {
		return err
	}
	b, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(path+".tmp", b, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}
