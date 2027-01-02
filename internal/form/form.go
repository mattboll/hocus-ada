// Package form holds the types of the forms readers fill in, the lists they choose from, and the
// validation that stands between a reader and the operator: every value is checked against its
// type, nothing free goes through (docs/architecture.md § 7, I6, I7).
package form

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Kind is a field's type.
type Kind string

const (
	File     Kind = "file"
	ID       Kind = "id"
	Choice   Kind = "choice"
	Date     Kind = "date"
	Month    Kind = "month"
	Amount   Kind = "amount"
	Integer  Kind = "integer"
	Bool     Kind = "yes/no"
	Proposal Kind = "proposal"
	IDs      Kind = "ids" // a list of identifiers, at most MaxIDs
)

// MaxIDs is how many identifiers an ids field holds at most.
const MaxIDs = 20

// Field is one field of a form.
type Field struct {
	Name    string
	Kind    Kind
	Dir     string   // file: the folder it must be in, if any
	Options []string // choice: the values
	List    string   // choice: the list it comes from
	Unknown bool     // choice: "unknown" is allowed
	Spec    string   // as written
}

// Form is a form's fields, in order.
type Form []Field

var (
	nameRE     = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)
	listNameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
)

// ParseField reads a field written as in a skill: "file in ~/Downloads", "choice [a, b] |
// unknown", "choice list:suppliers", "date", "proposal"…
func ParseField(name, spec string) (Field, error) {
	if !nameRE.MatchString(name) {
		return Field{}, fmt.Errorf("field %q: a name is lower case letters, digits and _", name)
	}
	f := Field{Name: name, Spec: strings.TrimSpace(spec)}
	s := f.Spec
	if rest, ok := strings.CutSuffix(s, "| unknown"); ok {
		f.Unknown, s = true, strings.TrimSpace(rest)
	}
	word, rest, _ := strings.Cut(s, " ")
	rest = strings.TrimSpace(rest)
	f.Kind = Kind(word)
	switch f.Kind {
	case File:
		if rest != "" {
			dir, ok := strings.CutPrefix(rest, "in ")
			if !ok || strings.TrimSpace(dir) == "" {
				return Field{}, fmt.Errorf("field %s: file [in <folder>]", name)
			}
			f.Dir = strings.TrimSpace(dir)
		}
	case Choice:
		switch {
		case strings.HasPrefix(rest, "list:"):
			f.List = strings.TrimPrefix(rest, "list:")
			if !listNameRE.MatchString(f.List) {
				return Field{}, fmt.Errorf("field %s: bad list name %q", name, f.List)
			}
		case strings.HasPrefix(rest, "[") && strings.HasSuffix(rest, "]"):
			for _, o := range strings.Split(rest[1:len(rest)-1], ",") {
				if o = strings.TrimSpace(o); o != "" {
					f.Options = append(f.Options, o)
				}
			}
			if len(f.Options) == 0 {
				return Field{}, fmt.Errorf("field %s: a choice needs values", name)
			}
		default:
			return Field{}, fmt.Errorf("field %s: choice [a, b] or choice list:<name>", name)
		}
	case "yes/no", "bool":
		f.Kind = Bool
		fallthrough
	case ID, IDs, Date, Month, Amount, Integer, Proposal:
		if rest != "" {
			return Field{}, fmt.Errorf("field %s: %s takes nothing after it", name, f.Kind)
		}
	default:
		return Field{}, fmt.Errorf("field %s: unknown type %q", name, word)
	}
	if f.Unknown && f.Kind != Choice {
		return Field{}, fmt.Errorf("field %s: only a choice may be unknown", name)
	}
	return f, nil
}

// Lists reads the forms' lists of her folder.
type Lists struct{ Home string }

// Path is a list's file.
func (l Lists) Path(name string) string { return filepath.Join(l.Home, "memory", "lists", name+".md") }

// Items returns a list's items; a missing list is empty.
func (l Lists) Items(name string) ([]string, error) {
	if !listNameRE.MatchString(name) {
		return nil, fmt.Errorf("bad list name %q", name)
	}
	f, err := os.Open(l.Path(name))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if item, ok := strings.CutPrefix(strings.TrimSpace(sc.Text()), "- "); ok && strings.TrimSpace(item) != "" {
			out = append(out, strings.TrimSpace(item))
		}
	}
	return out, sc.Err()
}

// Result is a validated form, split by who may see what.
type Result struct {
	Values    map[string]any    // for the operator: validated values
	Rejected  map[string]string // for the operator: field → a closed reason, never the value
	Proposals map[string]string // for the person only (I7)
}

// ForOperator is what the operator receives: validated values and the names of rejected
// fields, with their closed reasons. Never a proposal, never a rejected value.
func (r Result) ForOperator() map[string]any {
	return map[string]any{"values": r.Values, "rejected": r.Rejected}
}

// Reasons a value is rejected.
const (
	Missing     = "missing"
	WrongType   = "wrong-type"
	NotInList   = "not-in-list"
	Outside     = "outside-its-folder"
	NotFound    = "not-found"
	NotAFile    = "not-a-file"
	BadFormat   = "bad-format"
	NoSuchDay   = "no-such-day"
	TooPrecise  = "too-many-decimals"
	UnknownList = "list-unreadable"
	// BeforeTheRun: a download in a shared folder that was there before the run (§ 3.8).
	BeforeTheRun = "there-before-the-run"
)

// Validate checks raw, the JSON object a reader returned, against the form.
func Validate(f Form, raw []byte, lists Lists) Result {
	r := Result{Values: map[string]any{}, Rejected: map[string]string{}, Proposals: map[string]string{}}
	var in map[string]any
	if json.Unmarshal(raw, &in) != nil {
		in = nil // not an object: every field is missing
	}
	for _, fd := range f {
		v, ok := in[fd.Name]
		if !ok || v == nil {
			if fd.Kind != Proposal {
				r.Rejected[fd.Name] = Missing
			}
			continue
		}
		val, reason := check(fd, v, lists)
		switch {
		case reason != "":
			r.Rejected[fd.Name] = reason
		case fd.Kind == Proposal:
			r.Proposals[fd.Name] = val.(string)
		default:
			r.Values[fd.Name] = val
		}
	}
	return r
}

var (
	idRE       = regexp.MustCompile(`^[A-Za-z0-9._:@/+=#-]{1,128}$`)
	proposalRE = regexp.MustCompile(`^[A-Za-z0-9]{1,20}$`)
	decimalsRE = regexp.MustCompile(`\.\d{3,}`)
	dateRE     = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	amountRE   = regexp.MustCompile(`^(?:([A-Z]{3}) )?(-?\d{1,12})(?:\.(\d{1,2}))?(?: ([A-Z]{3}))?$`)
)

// ValidID says whether s is an identifier, as the id type takes it: letters, digits and
// ._:@/+=#-, at most 128.
func ValidID(s string) bool { return idRE.MatchString(s) }

func check(f Field, v any, lists Lists) (any, string) {
	s, isString := v.(string)
	switch f.Kind {
	case Integer:
		if n, ok := v.(float64); ok && n == math.Trunc(n) && math.Abs(n) < 1e15 {
			return int64(n), ""
		}
		if isString {
			if n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil {
				return n, ""
			}
		}
		return nil, WrongType
	case Bool:
		if b, ok := v.(bool); ok {
			return b, ""
		}
		switch strings.ToLower(s) {
		case "yes", "true":
			return true, ""
		case "no", "false":
			return false, ""
		}
		return nil, WrongType
	case IDs:
		list, ok := v.([]any)
		if !ok || len(list) > MaxIDs {
			return nil, WrongType
		}
		out := []string{}
		for _, x := range list {
			s, ok := x.(string)
			if !ok || !idRE.MatchString(strings.TrimSpace(s)) {
				return nil, BadFormat
			}
			out = append(out, strings.TrimSpace(s))
		}
		return out, ""
	case Amount:
		if n, ok := v.(float64); ok {
			s, isString = strconv.FormatFloat(n, 'f', -1, 64), true
		}
		if !isString {
			return nil, WrongType
		}
		m := amountRE.FindStringSubmatch(strings.TrimSpace(s))
		if m == nil {
			if decimalsRE.MatchString(s) {
				return nil, TooPrecise
			}
			return nil, BadFormat
		}
		if m[1] != "" && m[4] != "" {
			return nil, BadFormat
		}
		out := m[2]
		if m[3] != "" {
			out += "." + m[3]
		}
		if cur := m[1] + m[4]; cur != "" {
			out += " " + cur
		}
		return out, ""
	}
	if !isString {
		return nil, WrongType
	}
	s = strings.TrimSpace(s)
	switch f.Kind {
	case ID:
		if !idRE.MatchString(s) {
			return nil, BadFormat
		}
		return s, ""
	case Proposal:
		if !proposalRE.MatchString(s) {
			return nil, BadFormat
		}
		return s, ""
	case Date:
		if !dateRE.MatchString(s) {
			return nil, BadFormat
		}
		if _, err := time.Parse("2006-01-02", s); err != nil {
			return nil, NoSuchDay
		}
		return s, ""
	case Month:
		if _, err := time.Parse("2006-01", s); err != nil || len(s) != 7 {
			return nil, BadFormat
		}
		return s, ""
	case Choice:
		if f.Unknown && s == "unknown" {
			return s, ""
		}
		options := f.Options
		if f.List != "" {
			items, err := lists.Items(f.List)
			if err != nil {
				return nil, UnknownList
			}
			options = items
		}
		for _, o := range options {
			if s == o {
				return s, ""
			}
		}
		return nil, NotInList
	case File:
		return checkFile(f, s)
	}
	return nil, WrongType
}

// ExpandHome turns a leading ~/ into the person's home.
func ExpandHome(p string) string {
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, rest)
		}
	}
	return p
}

func checkFile(f Field, s string) (any, string) {
	p := ExpandHome(s)
	if !filepath.IsAbs(p) {
		if f.Dir == "" {
			return nil, BadFormat
		}
		p = filepath.Join(ExpandHome(f.Dir), p)
	}
	p = filepath.Clean(p)
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		return nil, NotFound
	}
	info, err := os.Stat(real)
	if err != nil {
		return nil, NotFound
	}
	if !info.Mode().IsRegular() {
		return nil, NotAFile
	}
	if f.Dir != "" {
		dir, err := filepath.EvalSymlinks(filepath.Clean(ExpandHome(f.Dir)))
		if err != nil {
			return nil, Outside
		}
		rel, err := filepath.Rel(dir, real)
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			return nil, Outside
		}
	}
	return p, ""
}

// Split cuts a run's output into its message and its form: the last ```form block. The rest of the
// text, before and after it, is the message.
func Split(text string) (msg, raw string, ok bool) {
	i := strings.LastIndex(text, "```form")
	if i < 0 {
		return strings.TrimSpace(text), "", false
	}
	body := text[i+len("```form"):]
	after := ""
	if j := strings.Index(body, "```"); j >= 0 {
		body, after = body[:j], body[j+3:]
	}
	msg = strings.TrimSpace(strings.TrimSpace(text[:i]) + "\n\n" + strings.TrimSpace(after))
	return msg, strings.TrimSpace(body), true
}
