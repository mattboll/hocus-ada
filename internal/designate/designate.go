// Package designate finds what the person designated with a gesture only they can make, a label
// on a mail for instance, and hands it to the operator: the engine calls a read tool of one of
// her servers itself, keeps the identifiers it finds at the given paths and nothing else, and
// starts an operator turn with them (docs/architecture.md § 6.5, I2, I3). No server, provider or
// label is known by the code: each designation says it, in settings/designations.json, written
// on the person's click (I10).
package designate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/form"
	"github.com/mattboll/hocus-ada/internal/mcp"
	"github.com/mattboll/hocus-ada/internal/registry"
	"github.com/mattboll/hocus-ada/internal/tools"
)

// File is the designations, in her folder.
const File = "settings/designations.json"

// Limits of a designation.
const (
	MaxEvery    = 24 * 60 // minutes
	MaxItems    = 20      // items handed in one turn; the others wait for the next run
	MaxAttached = 20      // attachments' ids per item
	MaxArgs     = 4000    // the arguments, as JSON
)

// Designation says where a gesture of the person is found: which read tool to call, with which
// arguments, and where the identifiers are in its answer.
type Designation struct {
	Server      string         `json:"server"`
	Tool        string         `json:"tool"`
	Arguments   map[string]any `json:"arguments,omitempty"`
	Items       string         `json:"items"`                 // the path to the list of items, from the answer
	ID          string         `json:"id"`                    // the path to an item's id, from the item
	Attachments string         `json:"attachments,omitempty"` // the path to its attachments' ids, from the item
	Thread      string         `json:"thread,omitempty"`      // where the operator is given it; general when empty
	Every       int            `json:"every"`                 // minutes between two looks
}

// Designations is settings/designations.json: each designation by its name.
type Designations map[string]Designation

var (
	nameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
	toolRE = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)
)

// ValidName says whether name can name a designation.
func ValidName(name string) bool { return nameRE.MatchString(name) }

// Check refuses a designation that is not well formed.
func (d Designation) Check() error {
	switch {
	case !tools.ValidServer(d.Server) || tools.IsConnector(d.Server):
		return fmt.Errorf("a designation's server is a server of mcp.json, not %q", d.Server)
	case !toolRE.MatchString(d.Tool):
		return fmt.Errorf("%q is not a tool's name", d.Tool)
	case d.Thread != "" && !door.ValidThread(d.Thread):
		return fmt.Errorf("%q is not a thread's name", d.Thread)
	case d.Every < 1 || d.Every > MaxEvery:
		return fmt.Errorf("every is a number of minutes, from 1 to %d", MaxEvery)
	}
	if b, _ := json.Marshal(d.Arguments); len(b) > MaxArgs {
		return fmt.Errorf("the arguments are at most %d characters", MaxArgs)
	}
	items, err := parsePath(d.Items)
	if err != nil {
		return fmt.Errorf("items: %w", err)
	}
	if !items[len(items)-1].list {
		return errors.New("items: the path ends with [], the list of items")
	}
	if _, err := parsePath(d.ID); err != nil {
		return fmt.Errorf("id: %w", err)
	}
	if d.Attachments != "" {
		if _, err := parsePath(d.Attachments); err != nil {
			return fmt.Errorf("attachments: %w", err)
		}
	}
	return nil
}

// CheckTools refuses a designation whose tool is not classified read on a server of the
// person's data (I12, I5).
func (d Designation) CheckTools(c tools.Classification) error {
	s, ok := c[d.Server]
	if !ok {
		return fmt.Errorf("the server %s is not classified yet (assistant tools propose %s)", d.Server, d.Server)
	}
	if s.Family != tools.Data {
		return fmt.Errorf("the server %s reads the open web: a designation is on a server of your data", d.Server)
	}
	if s.Tools[d.Tool] != tools.Read {
		return fmt.Errorf("the tool %s of %s is not classified read", d.Tool, d.Server)
	}
	return nil
}

// ParseOne reads one designation, as the operator proposes it.
func ParseOne(text string) (Designation, error) {
	var d Designation
	dec := json.NewDecoder(strings.NewReader(text))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&d); err != nil {
		return d, fmt.Errorf(`a designation is {"server", "tool", "arguments", "items", "id", "attachments", "thread", "every"}: %w`, err)
	}
	return d, d.Check()
}

// Parse reads the designations.
func Parse(b []byte) (Designations, error) {
	ds := Designations{}
	if len(bytes.TrimSpace(b)) == 0 {
		return ds, nil
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&ds); err != nil {
		return nil, fmt.Errorf("%s: %w", File, err)
	}
	for name, d := range ds {
		if !ValidName(name) {
			return nil, fmt.Errorf("%s: %q is not a designation's name", File, name)
		}
		if err := d.Check(); err != nil {
			return nil, fmt.Errorf("%s: %s: %w", File, name, err)
		}
	}
	return ds, nil
}

// Load reads her designations; a missing file has none.
func Load(home string) (Designations, error) {
	b, err := os.ReadFile(filepath.Join(home, File))
	if errors.Is(err, os.ErrNotExist) {
		return Designations{}, nil
	}
	if err != nil {
		return nil, err
	}
	return Parse(b)
}

// Text is the designations as the file holds them.
func (ds Designations) Text() string {
	b, _ := json.MarshalIndent(ds, "", "  ")
	return string(b) + "\n"
}

// Text is one designation as the file holds it.
func (d Designation) Text() string {
	b, _ := json.MarshalIndent(d, "", "  ")
	return string(b) + "\n"
}

// With returns a copy of ds where name is d.
func (ds Designations) With(name string, d Designation) Designations {
	out := Designations{}
	for k, v := range ds {
		out[k] = v
	}
	out[name] = d
	return out
}

// Names returns the names, sorted.
func (ds Designations) Names() []string {
	out := make([]string, 0, len(ds))
	for n := range ds {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// A path is dotted keys, each optionally followed by [] to go through a list: conversations[],
// attachments[].attachment, payload.id; [] alone is a list at that point.
type segment struct {
	key  string // "" for [] alone
	list bool
}

var keyRE = regexp.MustCompile(`^([A-Za-z0-9_-]*)(\[\])?$`)

func parsePath(p string) ([]segment, error) {
	if p == "" || len(p) > 200 {
		return nil, errors.New("a path is dotted keys, with [] to go through a list")
	}
	var out []segment
	for _, part := range strings.Split(p, ".") {
		m := keyRE.FindStringSubmatch(part)
		if m == nil || m[1] == "" && m[2] == "" {
			return nil, fmt.Errorf("%q: a path is dotted keys, with [] to go through a list", p)
		}
		out = append(out, segment{key: m[1], list: m[2] != ""})
	}
	return out, nil
}

// eval returns the values at path p in v, and false when a key is missing or a value is not
// what the path says.
func eval(v any, p []segment) ([]any, bool) {
	vals := []any{v}
	for _, s := range p {
		var next []any
		for _, x := range vals {
			if s.key != "" {
				m, ok := x.(map[string]any)
				if !ok {
					return nil, false
				}
				if x, ok = m[s.key]; !ok {
					return nil, false
				}
				if !s.list {
					next = append(next, x)
					continue
				}
			}
			list, ok := x.([]any)
			if !ok {
				return nil, false
			}
			next = append(next, list...)
		}
		vals = next
	}
	return vals, true
}

// Item is what the operator is given of one designated item: its id and its attachments' ids.
type Item struct {
	ID          string   `json:"id"`
	Attachments []string `json:"attachments,omitempty"`
}

// ErrNotFound means the path to the items finds nothing in the answer: the designation does not
// fit what the tool answers.
var ErrNotFound = errors.New("the items' path finds nothing in the tool's answer")

func id(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		s := strings.TrimSpace(x)
		return s, form.ValidID(s)
	case json.Number:
		return x.String(), form.ValidID(x.String())
	}
	return "", false
}

// Extract reads the items of a tool's answer: their ids and their attachments' ids, nothing else
// (I2). An id that is not one, as the id type takes it, is dropped and counted.
func (d Designation) Extract(answer string) (items []Item, dropped int, err error) {
	dec := json.NewDecoder(strings.NewReader(answer))
	dec.UseNumber()
	var root any
	if err := dec.Decode(&root); err != nil {
		return nil, 0, errors.New("the tool's answer is not JSON")
	}
	itemsPath, _ := parsePath(d.Items)
	idPath, _ := parsePath(d.ID)
	found, ok := eval(root, itemsPath)
	if !ok {
		return nil, 0, ErrNotFound
	}
	seen := map[string]bool{}
	for _, it := range found {
		ids, ok := eval(it, idPath)
		if !ok || len(ids) != 1 {
			dropped++
			continue
		}
		s, ok := id(ids[0])
		if !ok {
			dropped++
			continue
		}
		if seen[s] {
			continue
		}
		seen[s] = true
		item := Item{ID: s}
		if d.Attachments != "" {
			attPath, _ := parsePath(d.Attachments)
			atts, _ := eval(it, attPath) // an item without attachments has none
			for _, a := range atts {
				if s, ok := id(a); ok && len(item.Attachments) < MaxAttached {
					item.Attachments = append(item.Attachments, s)
				} else {
					dropped++
				}
			}
		}
		items = append(items, item)
	}
	return items, dropped, nil
}

// Find calls the designation's tool on its server, started from her folder, and extracts its
// items.
func Find(ctx context.Context, home string, d Designation) ([]Item, int, error) {
	servers, err := mcp.Servers(home)
	if err != nil {
		return nil, 0, err
	}
	s, ok := servers[d.Server]
	if !ok {
		return nil, 0, fmt.Errorf("the server %s is not in mcp.json", d.Server)
	}
	ctx, cancel := context.WithTimeout(ctx, mcp.Timeout)
	defer cancel()
	c, err := mcp.Start(ctx, s, home)
	if err != nil {
		return nil, 0, err
	}
	defer c.Close()
	text, isErr, err := c.CallTool(ctx, d.Tool, d.Arguments)
	if err != nil {
		return nil, 0, err
	}
	if isErr {
		return nil, 0, fmt.Errorf("the tool %s answered an error", d.Tool) // its text is outside content: not repeated
	}
	return d.Extract(text)
}

// Runs looks for what the person designated, in one folder.
type Runs struct {
	Home     string
	Registry registry.Registry
	// Hand starts an operator turn in the thread with what the person designated with name. An
	// error means she was not given it: it is looked for again at the next run.
	Hand func(ctx context.Context, thread, name, server string, items []Item) error
	// Find calls the tool; Find when nil.
	Find func(ctx context.Context, home string, d Designation) ([]Item, int, error)
	Now  func() time.Time
}

func (r *Runs) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// Run looks once for what the designation name finds, and hands the operator what was not
// handed yet, at most MaxItems: the others wait for the next run. It returns how many items it
// handed and how many identifiers it dropped.
func (r *Runs) Run(ctx context.Context, name string) (handed, dropped int, err error) {
	ds, err := Load(r.Home)
	if err != nil {
		return 0, 0, err
	}
	d, ok := ds[name]
	if !ok {
		return 0, 0, fmt.Errorf("no designation %s in %s", name, File)
	}
	c, err := tools.Load(r.Home)
	if err != nil {
		return 0, 0, err
	}
	if err := d.CheckTools(c); err != nil {
		return 0, 0, err
	}
	find := r.Find
	if find == nil {
		find = Find
	}
	items, dropped, err := find(ctx, r.Home, d)
	if err != nil {
		return 0, dropped, err
	}
	entries, err := r.Registry.Since(time.Time{})
	if err != nil {
		return 0, dropped, err
	}
	done := map[string]bool{}
	for _, e := range entries {
		if e.From == registry.Designation && e.Name == name {
			if s, ok := e.Values["id"].(string); ok {
				done[s] = true
			}
		}
	}
	var fresh []Item
	for _, it := range items {
		if !done[it.ID] && len(fresh) < MaxItems {
			fresh = append(fresh, it)
		}
	}
	if len(fresh) == 0 {
		return 0, dropped, nil
	}
	th := d.Thread
	if th == "" {
		th = door.General
	}
	if err := r.Hand(ctx, th, name, d.Server, fresh); err != nil {
		return 0, dropped, err
	}
	now := r.now()
	var errs []error
	for _, it := range fresh {
		values := map[string]any{"id": it.ID}
		if len(it.Attachments) > 0 {
			values["attachments"] = it.Attachments
		}
		errs = append(errs, r.Registry.Record(registry.Entry{At: now, From: registry.Designation, Name: name, Thread: th, Values: values}))
	}
	return len(fresh), dropped, errors.Join(errs...)
}
