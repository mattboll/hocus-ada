// Package destination keeps the destinations the person approved, in settings/destinations.json,
// written on their click (I10): addresses, domains and resources a call classified exit may reach
// without a click. It finds a call's destinations through a sender's map of its arguments, or
// through its tool's rule, and says whether each is approved (docs/architecture.md § 3.5).
package destination

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/mattboll/hocus-ada/internal/keep"
	"github.com/mattboll/hocus-ada/internal/resources"
	"github.com/mattboll/hocus-ada/internal/send"
	"github.com/mattboll/hocus-ada/internal/tools"
)

// File is the approved destinations, in her folder.
const File = "settings/destinations.json"

// Destinations is settings/destinations.json.
type Destinations struct {
	Addresses []string `json:"addresses,omitempty"` // exact addresses, lower case
	Domains   []string `json:"domains,omitempty"`   // every address at exactly that domain, not its subdomains
	Resources []string `json:"resources,omitempty"` // names of settings/resources.json
}

// One is a single destination: exactly one of its fields is set. A proposal holds one as JSON.
type One struct {
	Address  string `json:"address,omitempty"`
	Domain   string `json:"domain,omitempty"`
	Resource string `json:"resource,omitempty"`
}

// String is the destination as the person reads it.
func (o One) String() string {
	switch {
	case o.Address != "":
		return o.Address
	case o.Domain != "":
		return "@" + o.Domain
	}
	return o.Resource
}

var (
	domainRE = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)
	nameRE   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
)

// Address reads an address as a destination: "Name <a@b.example>" or "a@b.example", lower case.
func Address(s string) (string, error) {
	s = strings.TrimSpace(s)
	if i := strings.LastIndexByte(s, '<'); i >= 0 && strings.HasSuffix(s, ">") {
		s = s[i+1 : len(s)-1]
	}
	s = strings.ToLower(strings.TrimSpace(s))
	local, domain, ok := strings.Cut(s, "@")
	if !ok || local == "" || strings.ContainsAny(local, "@<>,;\"") || strings.IndexFunc(s, unicode.IsSpace) >= 0 ||
		strings.IndexFunc(s, unicode.IsControl) >= 0 || !domainRE.MatchString(domain) || len(s) > 254 {
		return "", fmt.Errorf("%q is not an address", s)
	}
	return s, nil
}

// Check refuses a destination that is not well formed.
func (o One) Check() error {
	n := 0
	for _, f := range []string{o.Address, o.Domain, o.Resource} {
		if f != "" {
			n++
		}
	}
	if n != 1 {
		return errors.New(`a destination is one of {"address": …}, {"domain": …} or {"resource": …}`)
	}
	switch {
	case o.Address != "":
		a, err := Address(o.Address)
		if err != nil {
			return err
		}
		if a != o.Address {
			return fmt.Errorf("the address is written %q", a)
		}
	case o.Domain != "":
		if !domainRE.MatchString(o.Domain) {
			return fmt.Errorf("%q is not a domain, written in lower case, without @", o.Domain)
		}
	case !nameRE.MatchString(o.Resource):
		return fmt.Errorf("%q is not a resource's name", o.Resource)
	}
	return nil
}

// ParseOne reads one destination, as a proposal holds it.
func ParseOne(text string) (One, error) {
	var o One
	dec := json.NewDecoder(strings.NewReader(text))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&o); err != nil {
		return o, fmt.Errorf(`a destination is {"address": …}, {"domain": …} or {"resource": …}: %w`, err)
	}
	if o.Address != "" {
		if a, err := Address(o.Address); err == nil {
			o.Address = a
		}
	}
	o.Domain = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(o.Domain), "@"))
	return o, o.Check()
}

// Parse reads the destinations.
func Parse(b []byte) (Destinations, error) {
	var d Destinations
	if len(bytes.TrimSpace(b)) == 0 {
		return d, nil
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&d); err != nil {
		return d, fmt.Errorf("%s: %w", File, err)
	}
	for _, o := range d.all() {
		if err := o.Check(); err != nil {
			return d, fmt.Errorf("%s: %w", File, err)
		}
	}
	return d, nil
}

// Load reads her destinations; a missing file approves none.
func Load(home string) (Destinations, error) {
	b, err := os.ReadFile(filepath.Join(home, File))
	if errors.Is(err, os.ErrNotExist) {
		return Destinations{}, nil
	}
	if err != nil {
		return Destinations{}, err
	}
	return Parse(b)
}

func (d Destinations) all() []One {
	var out []One
	for _, a := range d.Addresses {
		out = append(out, One{Address: a})
	}
	for _, x := range d.Domains {
		out = append(out, One{Domain: x})
	}
	for _, r := range d.Resources {
		out = append(out, One{Resource: r})
	}
	return out
}

// Text is the destinations as the file holds them, sorted.
func (d Destinations) Text() string {
	for _, l := range [][]string{d.Addresses, d.Domains, d.Resources} {
		sort.Strings(l)
	}
	b, _ := json.MarshalIndent(d, "", "  ")
	return string(b) + "\n"
}

// With returns a copy of d where the destinations ones are approved.
func (d Destinations) With(ones ...One) Destinations {
	out := Destinations{Addresses: slices.Clone(d.Addresses), Domains: slices.Clone(d.Domains), Resources: slices.Clone(d.Resources)}
	for _, o := range ones {
		if out.Has(o) {
			continue
		}
		switch {
		case o.Address != "":
			out.Addresses = append(out.Addresses, o.Address)
		case o.Domain != "":
			out.Domains = append(out.Domains, o.Domain)
		case o.Resource != "":
			out.Resources = append(out.Resources, o.Resource)
		}
	}
	return out
}

// Has says whether the destination o is approved: an address by itself or by its domain.
func (d Destinations) Has(o One) bool {
	switch {
	case o.Address != "":
		if slices.Contains(d.Addresses, o.Address) {
			return true
		}
		_, domain, _ := strings.Cut(o.Address, "@")
		return slices.Contains(d.Domains, domain)
	case o.Domain != "":
		return slices.Contains(d.Domains, o.Domain)
	case o.Resource != "":
		return slices.Contains(d.Resources, o.Resource)
	}
	return false
}

// Missing returns the destinations of ones that are not approved.
func (d Destinations) Missing(ones []One) []One {
	var out []One
	for _, o := range ones {
		if !d.Has(o) && !slices.Contains(out, o) {
			out = append(out, o)
		}
	}
	return out
}

// Of returns the destinations of a call of server's tool, classified exit, with args: through a
// sender's map of the tool's arguments, else through the tool's rule. It returns an error when it
// cannot know them all: an argument no map or rule names, a reply whose recipients the server
// decides, markup in a text, a file outside her folder and the person's listed folders. Such a
// call always asks. folders are the folders the person listed.
func Of(home string, folders []string, srv tools.Server, server, tool string, args json.RawMessage) ([]One, error) {
	if srv.Tools[tool] != tools.Exit {
		return nil, errors.New("only a tool classified exit has destinations to approve")
	}
	senders, err := send.Load(home)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(senders))
	for name, s := range senders {
		if s.Server == server && s.Tool == tool {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	var why error
	for _, name := range names {
		ones, err := bySender(home, folders, senders[name], args)
		if err == nil {
			return ones, nil
		}
		why = errors.Join(why, err)
	}
	if rule, ok := srv.Keep[tool]; ok {
		return byRule(home, server, rule, args)
	}
	if why == nil {
		why = errors.New("no sender maps this tool's arguments, and it has no rule")
	}
	return nil, why
}

// bySender finds a call's addresses through a sender's map: every argument is one it maps or one
// of its constants, with its value; the subject and the text are plain text; files are under her
// folder or a listed folder; there is no reply, whose recipients the server would choose.
func bySender(home string, folders []string, s send.Sender, args json.RawMessage) ([]One, error) {
	var call map[string]any
	dec := json.NewDecoder(bytes.NewReader(args))
	dec.UseNumber()
	if err := dec.Decode(&call); err != nil || call == nil {
		return nil, errors.New("its arguments are not an object")
	}
	parts := map[string]string{}
	for part, arg := range s.Fields {
		parts[arg] = part
	}
	// The arguments in a fixed order, so that the same call always says the same thing, and the
	// recipients in the order a message shows them: to, then cc, then bcc.
	names := make([]string, 0, len(call))
	for arg := range call {
		names = append(names, arg)
	}
	sort.Strings(names)
	recipients := map[string][]One{}
	for _, arg := range names {
		v := call[arg]
		if c, ok := s.Arguments[arg]; ok {
			want, _ := json.Marshal(c)
			got, _ := json.Marshal(v)
			if !bytes.Equal(want, got) {
				return nil, fmt.Errorf("%s: not the sender's constant", arg)
			}
			continue
		}
		part, ok := parts[arg]
		if !ok {
			return nil, fmt.Errorf("%s: the sender does not map this argument", arg)
		}
		switch part {
		case send.To, send.Cc, send.Bcc:
			addrs, err := addresses(v, s.Addresses)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", arg, err)
			}
			for _, a := range addrs {
				recipients[part] = append(recipients[part], One{Address: a})
			}
		case send.Subject, send.Body:
			if v == nil {
				continue
			}
			t, ok := v.(string)
			if !ok {
				return nil, fmt.Errorf("%s: not a text", arg)
			}
			if err := keep.PlainText(t); err != nil {
				return nil, fmt.Errorf("%s: %w", arg, err)
			}
		case send.Reply:
			if v != nil && v != "" {
				return nil, fmt.Errorf("%s: a reply goes to whom the server chooses", arg)
			}
		case send.Files:
			if err := files(home, folders, v, s.FilesAs); err != nil {
				return nil, fmt.Errorf("%s: %w", arg, err)
			}
		case send.IDs:
			// Identifiers of what is sent, in the person's own account.
		default:
			return nil, fmt.Errorf("%s: %s is not known here", arg, part)
		}
	}
	var out []One
	for _, part := range []string{send.To, send.Cc, send.Bcc} {
		out = append(out, recipients[part]...)
	}
	if len(out) == 0 {
		return nil, errors.New("no recipient")
	}
	return out, nil
}

// addresses reads the recipients of an argument: a list of strings, or one string separated by
// commas, as the sender says.
func addresses(v any, how string) ([]string, error) {
	var raw []string
	switch v := v.(type) {
	case nil:
		return nil, nil
	case string:
		if how != send.AddressComma && strings.TrimSpace(v) != "" && !strings.Contains(v, ",") {
			raw = []string{v}
		} else {
			raw = strings.Split(v, ",")
		}
	case []any:
		for _, x := range v {
			s, ok := x.(string)
			if !ok {
				return nil, errors.New("a recipient is a string")
			}
			raw = append(raw, s)
		}
	default:
		return nil, errors.New("recipients are a list or a string")
	}
	var out []string
	for _, r := range raw {
		if strings.TrimSpace(r) == "" {
			continue
		}
		a, err := Address(r)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, nil
}

// files checks a call's attachments: paths under her folder or a folder the person listed; a
// content passed as it is goes to the approved recipients only.
func files(home string, folders []string, v any, how string) error {
	if v == nil {
		return nil
	}
	if how == send.FilesContent {
		return nil
	}
	var paths []string
	switch v := v.(type) {
	case string:
		paths = []string{v}
	case []any:
		for _, x := range v {
			s, ok := x.(string)
			if !ok {
				return errors.New("a file is its path")
			}
			paths = append(paths, s)
		}
	default:
		return errors.New("files are a path or a list of paths")
	}
	for _, p := range paths {
		ok := keep.UnderHome(home, p) == nil
		for _, f := range folders {
			ok = ok || keep.UnderHome(f, p) == nil
		}
		if !ok {
			return fmt.Errorf("%s is not a file under her folder or a folder the person listed", p)
		}
	}
	return nil
}

// byRule finds a call's resources through its tool's rule: the rule covers every argument, a
// value never a formula, a text plain, a path under her folder, and the resources are those its
// arguments of kind resource name, at least one.
func byRule(home, server string, rule tools.KeepRule, args json.RawMessage) ([]One, error) {
	mine, err := resources.Load(home)
	if err != nil {
		return nil, err
	}
	var out []One
	err = keep.CheckWith(home, rule, args, func(id string) error {
		var names []string
		for name, r := range mine {
			if r.Server == server && r.ID == id {
				names = append(names, name)
			}
		}
		if len(names) == 0 {
			return errors.New("not one of her resources on this server")
		}
		sort.Strings(names)
		out = append(out, One{Resource: names[0]})
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, errors.New("the call names no resource")
	}
	return out, nil
}

// Names are destinations as the person reads them, on one line.
func Names(ones []One) string {
	s := make([]string, len(ones))
	for i, o := range ones {
		s[i] = o.String()
	}
	return strings.Join(s, ", ")
}
