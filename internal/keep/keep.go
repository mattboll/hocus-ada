// Package keep checks a call of a keep tool against its rule, argument by argument: a call the rule
// covers goes without a click, any other is an exit (docs/architecture.md § 3.5).
package keep

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/mattboll/hocus-ada/internal/resources"
	"github.com/mattboll/hocus-ada/internal/tools"
)

// Check returns nil when the rule covers the call of a keep tool of server with args, else what
// it does not cover. home is her folder; mine are her resources.
func Check(home string, mine resources.Resources, server string, rule tools.KeepRule, args json.RawMessage) error {
	return CheckWith(home, rule, args, func(id string) error {
		for _, r := range mine {
			if r.Server == server && r.Read == resources.ReadYou && r.ID == id {
				return nil
			}
		}
		return errors.New("not one of her resources on this server read as the person's own")
	})
}

// CheckWith is Check with resource deciding on each argument of kind resource, given its id: an
// exit tool's rule takes a resource approved as a destination there (§ 3.5).
func CheckWith(home string, rule tools.KeepRule, args json.RawMessage, resource func(id string) error) error {
	if len(rule) == 0 {
		return errors.New("the tool has no keep rule")
	}
	var call map[string]json.RawMessage
	dec := json.NewDecoder(bytes.NewReader(args))
	dec.UseNumber()
	if err := dec.Decode(&call); err != nil || call == nil {
		return errors.New("its arguments are not an object")
	}
	names := make([]string, 0, len(call))
	for name := range call {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		kind, ok := rule[name]
		if !ok {
			return fmt.Errorf("%s: the rule does not name this argument", name)
		}
		var v any
		d := json.NewDecoder(bytes.NewReader(call[name]))
		d.UseNumber()
		if err := d.Decode(&v); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if err := check(home, resource, kind, v); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}

func check(home string, resource func(string) error, kind tools.Kind, v any) error {
	if v == nil {
		return nil
	}
	switch kind {
	case tools.Value, tools.Text:
		return each(v, func(s string) error {
			if kind == tools.Value {
				return plainValue(s)
			}
			return PlainText(s)
		})
	case tools.Path:
		s, ok := v.(string)
		if !ok {
			return errors.New("a path is a string")
		}
		return UnderHome(home, s)
	case tools.Resource:
		s, ok := v.(string)
		if !ok {
			return errors.New("a resource is its id")
		}
		return resource(s)
	}
	return fmt.Errorf("no kind %q", kind)
}

// each calls f on every string in v, an object's keys included.
func each(v any, f func(string) error) error {
	switch v := v.(type) {
	case string:
		return f(v)
	case []any:
		for _, x := range v {
			if err := each(x, f); err != nil {
				return err
			}
		}
	case map[string]any:
		for k, x := range v {
			if err := f(k); err != nil {
				return err
			}
			if err := each(x, f); err != nil {
				return err
			}
		}
	}
	// A number, a boolean or null is a plain value.
	return nil
}

// plainValue refuses what a sheet would read as a formula: a value that starts with =, +, - or @
// and is not a number (`=IMAGE(…)` makes the provider itself fetch a URL).
func plainValue(s string) error {
	t := strings.TrimLeft(s, " \t\r\n")
	if t == "" || !strings.ContainsRune("=+-@", rune(t[0])) {
		return nil
	}
	if _, err := strconv.ParseFloat(strings.TrimSpace(t), 64); err == nil {
		return nil
	}
	return errors.New("a formula, not a plain value")
}

var (
	tagRE   = regexp.MustCompile(`<[A-Za-z/!?]`)
	imageRE = regexp.MustCompile(`!\[[^\]]*\]\(`)
)

// PlainText refuses markup: a tag, or a markdown image, which a reader fetches when it opens it.
func PlainText(s string) error {
	if tagRE.MatchString(s) {
		return errors.New("markup, not plain text")
	}
	if imageRE.MatchString(s) {
		return errors.New("an image, not plain text")
	}
	return nil
}

// UnderHome refuses a path that is not a regular file under her folder, links resolved.
func UnderHome(home, p string) error {
	if !filepath.IsAbs(p) {
		return errors.New("not an absolute path")
	}
	root, err := filepath.EvalSymlinks(home)
	if err != nil {
		return err
	}
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		return errors.New("no such file")
	}
	if rel, err := filepath.Rel(root, real); err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return errors.New("not under her folder")
	}
	if fi, err := os.Stat(real); err != nil || !fi.Mode().IsRegular() {
		return errors.New("not a file")
	}
	return nil
}
