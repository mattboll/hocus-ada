// Package send keeps the senders: for each sending tool of the person's servers, which of its
// arguments receives the recipients, the subject, the text, the attachments, in
// settings/senders.json, written on the person's click (I10). A sender sends nothing: a call of
// the tool is an exit, shown to the person whole and made on their click (docs/architecture.md
// § 3.5); the map tells the engine where the destinations are.
package send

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

	"github.com/mattboll/hocus-ada/internal/tools"
)

// File is the senders, in her folder.
const File = "settings/senders.json"

// The parts of a draft a sender may map to its tool's arguments.
const (
	To      = "to"
	Cc      = "cc"
	Bcc     = "bcc"
	Subject = "subject"
	Body    = "body"
	Reply   = "reply"
	Files   = "files"
	IDs     = "ids"
)

// Parts are the parts of a draft, in the order they are shown.
var Parts = []string{To, Cc, Bcc, Subject, Reply, Files, IDs, Body}

// How addresses and files are passed.
const (
	AddressList  = "list"    // a list of strings
	AddressComma = "comma"   // one string, separated by commas
	FilesPath    = "path"    // the file's absolute path
	FilesContent = "content" // {"name", "mime", "content"}, the content in base64
)

// MaxArgs bounds a sender's constant arguments, as JSON.
const MaxArgs = 4000

// Sender is a tool of one of her servers that sends, and how a draft is passed to it.
type Sender struct {
	Server    string            `json:"server"`
	Tool      string            `json:"tool"`
	Fields    map[string]string `json:"fields"`              // a draft's part → the tool's argument
	Addresses string            `json:"addresses,omitempty"` // list when empty
	FilesAs   string            `json:"files_as,omitempty"`  // path when empty
	Arguments map[string]any    `json:"arguments,omitempty"` // constants, passed as they are
}

// Senders is settings/senders.json: each sender by its name.
type Senders map[string]Sender

var (
	nameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
	toolRE = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)
	argRE  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]{0,63}$`)
)

// ValidName says whether name can name a sender.
func ValidName(name string) bool { return nameRE.MatchString(name) }

// Maps says whether the sender passes the part of a draft to its tool.
func (s Sender) Maps(part string) bool { return s.Fields[part] != "" }

// Check refuses a sender that is not well formed.
func (s Sender) Check() error {
	switch {
	case !tools.ValidServer(s.Server) || tools.IsConnector(s.Server):
		return fmt.Errorf("a sender's server is a server of mcp.json, not %q: the engine cannot call a connector", s.Server)
	case !toolRE.MatchString(s.Tool):
		return fmt.Errorf("%q is not a tool's name", s.Tool)
	case s.Addresses != "" && s.Addresses != AddressList && s.Addresses != AddressComma:
		return fmt.Errorf("addresses is %q or %q, not %q", AddressList, AddressComma, s.Addresses)
	case s.FilesAs != "" && s.FilesAs != FilesPath && s.FilesAs != FilesContent:
		return fmt.Errorf("files_as is %q or %q, not %q", FilesPath, FilesContent, s.FilesAs)
	case !s.Maps(To) || !s.Maps(Body):
		return errors.New(`a sender maps at least "to" and "body" to its tool's arguments`)
	}
	args := map[string]string{}
	for part, arg := range s.Fields {
		if !slices.Contains(Parts, part) {
			return fmt.Errorf("%q is not a part of a draft: %s", part, strings.Join(Parts, ", "))
		}
		if !argRE.MatchString(arg) {
			return fmt.Errorf("%q is not an argument's name", arg)
		}
		if other, ok := args[arg]; ok {
			return fmt.Errorf("%s and %s go to the same argument %s", other, part, arg)
		}
		args[arg] = part
	}
	for arg := range s.Arguments {
		if _, ok := args[arg]; ok {
			return fmt.Errorf("the argument %s is both a constant and a part of the draft", arg)
		}
		if !argRE.MatchString(arg) {
			return fmt.Errorf("%q is not an argument's name", arg)
		}
	}
	if b, _ := json.Marshal(s.Arguments); len(b) > MaxArgs {
		return fmt.Errorf("the arguments are at most %d characters", MaxArgs)
	}
	return nil
}

// CheckTools refuses a sender whose tool is not classified exit: a tool that sends carries
// something out, and one the person did not classify is denied (I12).
func (s Sender) CheckTools(c tools.Classification) error {
	srv, ok := c[s.Server]
	if !ok {
		return fmt.Errorf("the server %s is not classified yet (assistant tools propose %s)", s.Server, s.Server)
	}
	switch k := srv.Tools[s.Tool]; {
	case k == tools.Exit:
		return nil
	case k.Valid():
		return fmt.Errorf("the tool %s of %s is classified %s: a tool that sends is an exit", s.Tool, s.Server, k)
	}
	return fmt.Errorf("the tool %s of %s is not classified", s.Tool, s.Server)
}

// ParseOne reads one sender, as the operator proposes it.
func ParseOne(text string) (Sender, error) {
	var s Sender
	dec := json.NewDecoder(strings.NewReader(text))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		return s, fmt.Errorf(`a sender is {"server", "tool", "fields": {"to": …, "body": …}, "addresses", "files_as", "arguments"}: %w`, err)
	}
	return s, s.Check()
}

// Parse reads the senders.
func Parse(b []byte) (Senders, error) {
	ss := Senders{}
	if len(bytes.TrimSpace(b)) == 0 {
		return ss, nil
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&ss); err != nil {
		return nil, fmt.Errorf("%s: %w", File, err)
	}
	for name, s := range ss {
		if !ValidName(name) {
			return nil, fmt.Errorf("%s: %q is not a sender's name", File, name)
		}
		if err := s.Check(); err != nil {
			return nil, fmt.Errorf("%s: %s: %w", File, name, err)
		}
	}
	return ss, nil
}

// Load reads her senders; a missing file has none.
func Load(home string) (Senders, error) {
	b, err := os.ReadFile(filepath.Join(home, File))
	if errors.Is(err, os.ErrNotExist) {
		return Senders{}, nil
	}
	if err != nil {
		return nil, err
	}
	return Parse(b)
}

// Text is the senders as the file holds them.
func (ss Senders) Text() string {
	b, _ := json.MarshalIndent(ss, "", "  ")
	return string(b) + "\n"
}

// Text is one sender as the file holds it.
func (s Sender) Text() string {
	b, _ := json.MarshalIndent(s, "", "  ")
	return string(b) + "\n"
}

// With returns a copy of ss where name is s.
func (ss Senders) With(name string, s Sender) Senders {
	out := Senders{}
	for k, v := range ss {
		out[k] = v
	}
	out[name] = s
	return out
}

// Names returns the names, sorted.
func (ss Senders) Names() []string {
	out := make([]string, 0, len(ss))
	for n := range ss {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}
