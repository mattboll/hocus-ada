// Package resources keeps the settings of each resource the person hands her, a sheet, a
// calendar or a document on one of her servers, as the person accepted them: settings/
// resources.json, written by the engine on the person's click (docs/architecture.md § 9, I10,
// I13).
package resources

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/mattboll/hocus-ada/internal/rclone"
	"github.com/mattboll/hocus-ada/internal/tools"
)

// File is the settings, in her folder.
const File = "settings/resources.json"

// How a resource is read and written.
const (
	ReadOutside = "outside" // read as outside content: reading it marks her
	ReadYou     = "you"     // read as the person: a call naming it does not mark her (§ 3.2)
	WriteClick  = "click"   // a mission's deposit in it waits for the person's click
	WriteFree   = "free"    // a mission's deposit in it goes without asking (§ 3.9)
)

// MaxID is the longest identifier a resource has on its server.
const MaxID = 500

// Resource is one resource and its settings.
type Resource struct {
	Server string `json:"server"` // a server of mcp.json
	ID     string `json:"id"`     // its identifier there
	Read   string `json:"read"`
	Write  string `json:"write"`
	Tool   string `json:"tool,omitempty"` // the server's tool that writes it, classified keep or exit: a deposit's
	// Rclone is a folder of the person's drive, remote:folder, that the engine deposits in with
	// their rclone (#64): no server, no run. Sort files each deposit in a subfolder built from
	// typed values ({year}, {month}, {field:<name>}); Unzip extracts an archive first.
	Rclone string `json:"rclone,omitempty"`
	Sort   string `json:"sort,omitempty"`
	Unzip  bool   `json:"unzip,omitempty"`
	// Use named the tools an older engine's use called on it: kept in the file, no longer used.
	// She calls the resource's tools herself, a change going by a keep rule or a card (§ 3.5).
	Use []string `json:"use,omitempty"`
}

// Resources is settings/resources.json: each resource by its name.
type Resources map[string]Resource

var (
	nameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
	toolRE = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
)

// ValidName says whether name can name a resource.
func ValidName(name string) bool { return nameRE.MatchString(name) }

// Check refuses a resource that is not well formed, or whose settings are not possible yet.
func (r Resource) Check() error {
	if r.Rclone != "" {
		return r.checkRclone()
	}
	if r.Sort != "" || r.Unzip {
		return errors.New(`"sort" and "unzip" are an rclone destination's`)
	}
	if !tools.ValidServer(r.Server) {
		return fmt.Errorf("a resource is on a server of mcp.json or a connector, not %q", r.Server)
	}
	if r.Tool != "" && !toolRE.MatchString(r.Tool) {
		return fmt.Errorf("%q is not a tool's name", r.Tool)
	}
	if r.ID == "" || len(r.ID) > MaxID || strings.IndexFunc(r.ID, unicode.IsControl) >= 0 {
		return fmt.Errorf("a resource's id is one line, at most %d characters", MaxID)
	}
	for _, t := range r.Use {
		if !toolRE.MatchString(t) {
			return fmt.Errorf("%q is not a tool's name", t)
		}
	}
	switch r.Read {
	case ReadOutside:
		if len(r.Use) > 0 {
			return errors.New(`only a resource read "you" names tools to use it: one read "outside" is read by readers only`)
		}
	case ReadYou:
	default:
		return fmt.Errorf("read is %q or %q, not %q", ReadOutside, ReadYou, r.Read)
	}
	switch r.Write {
	case WriteClick:
	case WriteFree:
		// An older engine's use wrote a resource read "you" freely, without a tool: still read.
		if r.Tool == "" && r.Read != ReadYou {
			return errors.New(`write "free" names the tool that writes: only a mission's deposit writes without asking (§ 3.9)`)
		}
	default:
		return fmt.Errorf("write is %q or %q, not %q", WriteClick, WriteFree, r.Write)
	}
	return nil
}

// checkRclone refuses an rclone destination that is not well formed: remote:folder, nothing of a
// server's, a sort of typed values only.
func (r Resource) checkRclone() error {
	if _, err := rclone.ParseTarget(r.Rclone); err != nil {
		return err
	}
	if r.Server != "" || r.ID != "" || r.Tool != "" || len(r.Use) > 0 || r.Read != "" {
		return errors.New(`an rclone destination is {"rclone": "<remote>:<folder>", "write", "sort", "unzip"}: no server, id, tool or read`)
	}
	if r.Write != WriteClick && r.Write != WriteFree {
		return fmt.Errorf("write is %q or %q, not %q", WriteClick, WriteFree, r.Write)
	}
	_, err := SortFields(r.Sort)
	return err
}

var tokenRE = regexp.MustCompile(`\{([a-z]+)(?::([a-z0-9_-]{1,40}))?\}`)

// SortFields checks a sort, a folder path whose names may hold {year}, {month} and
// {field:<name>}, and returns the form's fields it names.
func SortFields(sort string) ([]string, error) {
	if sort == "" {
		return nil, nil
	}
	var fields []string
	bad := false
	plain := tokenRE.ReplaceAllStringFunc(sort, func(t string) string {
		m := tokenRE.FindStringSubmatch(t)
		switch {
		case (m[1] == "year" || m[1] == "month") && m[2] == "":
		case m[1] == "field" && m[2] != "":
			fields = append(fields, m[2])
		default:
			bad = true
		}
		return "x"
	})
	if bad || strings.ContainsAny(plain, "{}") {
		return nil, fmt.Errorf("a sort holds {year}, {month} or {field:<name>}, not %q", sort)
	}
	if err := rclone.CheckFolder(plain); err != nil {
		return nil, fmt.Errorf("sort: %w", err)
	}
	return fields, nil
}

// MaxValue bounds a form's value in a sort's folder name.
const MaxValue = 60

var valueRE = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} ._-]*$`)

// SortFolder is the subfolder a sort gives for a deposit at now with the form's values: each
// value one plain name of letters, digits, space, '.', '-' and '_'.
func SortFolder(sort string, now time.Time, values map[string]string) (string, error) {
	if _, err := SortFields(sort); err != nil {
		return "", err
	}
	var errs []error
	out := tokenRE.ReplaceAllStringFunc(sort, func(t string) string {
		m := tokenRE.FindStringSubmatch(t)
		switch m[1] {
		case "year":
			return now.Format("2006")
		case "month":
			return now.Format("2006-01")
		}
		v := strings.TrimSpace(values[m[2]])
		if v == "" || len([]rune(v)) > MaxValue || !valueRE.MatchString(v) || strings.HasSuffix(v, ".") {
			errs = append(errs, fmt.Errorf("the field %s has no value that can name a folder", m[2]))
			return "x"
		}
		return v
	})
	if err := errors.Join(errs...); err != nil {
		return "", err
	}
	return out, rclone.CheckFolder(out)
}

// CheckTool checks, against her tools' classification, that the tool that writes the resource is
// one of its server's, classified keep or exit.
func (r Resource) CheckTool(c tools.Classification) error {
	if r.Tool == "" {
		return nil
	}
	s, ok := c[r.Server]
	if !ok {
		return fmt.Errorf("the server %s is not classified yet: propose its tools first (kind tools, empty content: the engine's proposal), then this", r.Server)
	}
	if k := s.Tools[r.Tool]; k != tools.Keep && k != tools.Exit {
		return fmt.Errorf("the tool %s of %s is not classified keep or exit", r.Tool, r.Server)
	}
	return nil
}

// CheckNew refuses what only an older engine's file may hold: tools to use it, and a resource
// written freely without a tool. She changes her own resources by a keep rule or a card.
func (r Resource) CheckNew() error {
	if len(r.Use) > 0 {
		return errors.New(`"use" is no longer a setting: you call the resource's tools yourself; a change goes by a keep rule of kind resource (kind tools) or the person's click`)
	}
	if r.Write == WriteFree && r.Tool == "" && r.Rclone == "" {
		return errors.New(`write "free" names the tool a mission's deposit writes with`)
	}
	return nil
}

// ParseOne reads one resource, as the operator proposes it.
func ParseOne(text string) (Resource, error) {
	var r Resource
	dec := json.NewDecoder(strings.NewReader(text))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&r); err != nil {
		return r, fmt.Errorf(`a resource is {"server": …, "id": …, "read": "outside" or "you", "write": "click" or "free", "tool": …}, or a folder of the drive {"rclone": "<remote>:<folder>", "write", "sort", "unzip"}: %w`, err)
	}
	return r, r.Check()
}

// Parse reads the settings.
func Parse(b []byte) (Resources, error) {
	rs := Resources{}
	if len(bytes.TrimSpace(b)) == 0 {
		return rs, nil
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&rs); err != nil {
		return nil, fmt.Errorf("%s: %w", File, err)
	}
	for name, r := range rs {
		if !ValidName(name) {
			return nil, fmt.Errorf("%s: %q is not a resource's name", File, name)
		}
		if err := r.Check(); err != nil {
			return nil, fmt.Errorf("%s: %s: %w", File, name, err)
		}
	}
	return rs, nil
}

// Load reads her resources; a missing file has none.
func Load(home string) (Resources, error) {
	b, err := os.ReadFile(filepath.Join(home, File))
	if errors.Is(err, os.ErrNotExist) {
		return Resources{}, nil
	}
	if err != nil {
		return nil, err
	}
	return Parse(b)
}

// Text is the settings as the file holds them.
func (rs Resources) Text() string {
	b, _ := json.MarshalIndent(rs, "", "  ")
	return string(b) + "\n"
}

// Text is one resource as the file holds it.
func (r Resource) Text() string {
	b, _ := json.MarshalIndent(r, "", "  ")
	return string(b) + "\n"
}

// With returns a copy of rs where name is r.
func (rs Resources) With(name string, r Resource) Resources {
	out := Resources{}
	for k, v := range rs {
		out[k] = v
	}
	out[name] = r
	return out
}

// Names returns the names, sorted.
func (rs Resources) Names() []string {
	out := make([]string, 0, len(rs))
	for n := range rs {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}
