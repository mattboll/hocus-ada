// Package tools keeps what each tool of her servers does: the engine lists the real tools and
// proposes a class from the server's hints; it writes settings/tools.json itself when the hints
// cannot put the open web in her run (#20), else on the person's click (docs/architecture.md § 8, I10). A tool that is not classified
// there, or that appeared since, is never allowed (I12).
package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/mattboll/hocus-ada/internal/mcp"
)

// File is the classification, in her folder.
const File = "settings/tools.json"

// Family says what a server reads: the person's data, or the open web (I5).
type Family string

const (
	Data Family = "data"
	Web  Family = "web"
)

// Class says what a tool does (docs/architecture.md § 8).
type Class string

const (
	Read    Class = "read"    // reads; its arguments reach only the person's own accounts or computer
	Keep    Class = "keep"    // changes what stays in the person's accounts or her folder
	Exit    Class = "exit"    // can carry something out: sends, shares, fetches, a third party's server
	Destroy Class = "destroy" // what cannot be undone: deleting
	Commit  Class = "commit"  // pays, confirms, cancels: no run ever calls it (I17)
)

// Classes are the classes, in the order they are shown.
var Classes = []Class{Read, Keep, Exit, Destroy, Commit}

// legacyWrite is the class every tool that changed something had before the five: a file that still
// says it is read as Exit, the strictest class that acts.
const legacyWrite Class = "write"

// Valid says whether c is one of the classes.
func (c Class) Valid() bool { return slices.Contains(Classes, c) }

// Changes says whether a tool of class c changes something a run may be given: keep, exit or
// destroy. A commit tool is never given to a run, and a read tool changes nothing.
func (c Class) Changes() bool { return c == Keep || c == Exit || c == Destroy }

// Kind is what one argument of a keep tool may hold (docs/architecture.md § 3.5).
type Kind string

const (
	Value    Kind = "value"    // a plain value: never a formula
	Text     Kind = "text"     // plain text: no markup, no image
	Path     Kind = "path"     // a file under her folder
	Resource Kind = "resource" // the id of one of her resources on that server, read as the person's
)

// Kinds are the kinds, in the order they are shown.
var Kinds = []Kind{Value, Text, Path, Resource}

// Valid says whether k is one of the kinds.
func (k Kind) Valid() bool { return slices.Contains(Kinds, k) }

// KeepRule is a keep tool's rule: each argument it may be called with, and its kind. A call with
// an argument the rule does not name, or a value its kind refuses, is an exit.
type KeepRule map[string]Kind

// String is the rule in one line: each argument and its kind, sorted.
func (r KeepRule) String() string {
	parts := make([]string, 0, len(r))
	for arg, k := range r {
		parts = append(parts, arg+": "+string(k))
	}
	sort.Strings(parts)
	return strings.Join(parts, ", ")
}

// KeepShown is a keep tool's rule as it is shown: its arguments, or that it has none.
func (s Server) KeepShown(tool string) string {
	if r, ok := s.Keep[tool]; ok {
		return "(" + r.String() + ")"
	}
	return "(no rule: every call is stopped for the person)"
}

// Server is the classification of one server.
type Server struct {
	Family Family           `json:"family"`
	Tools  map[string]Class `json:"tools"`
	// Keep is the rule of each keep tool that has one, a keep tool without a rule being an exit;
	// and of each exit tool whose calls may go to a resource approved as a destination (§ 3.5).
	Keep map[string]KeepRule `json:"keep,omitempty"`
}

// Classification is settings/tools.json: each server by its name, as Claude Code names it.
type Classification map[string]Server

var (
	serverRE = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	toolRE   = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)
	argRE    = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)
)

// ValidServer says whether name can be a server's name in a tool rule (mcp__<server>__<tool>).
func ValidServer(name string) bool {
	return serverRE.MatchString(name) && !strings.Contains(name, "__")
}

// Check refuses a server's classification that is not well formed.
func (s Server) Check() error {
	if s.Family != Data && s.Family != Web {
		return fmt.Errorf("a server's family is %q or %q, not %q", Data, Web, s.Family)
	}
	if len(s.Tools) == 0 {
		return errors.New("a server's classification names its tools")
	}
	for name, c := range s.Tools {
		if !toolRE.MatchString(name) {
			return fmt.Errorf("%q is not a tool's name", name)
		}
		if !c.Valid() {
			return fmt.Errorf("%s: a tool is read, keep, exit, destroy or commit, not %q", name, c)
		}
	}
	for name, rule := range s.Keep {
		switch s.Tools[name] {
		case Keep:
		case Exit:
			// An exit tool's rule says where its calls go: a resource, which the person may approve
			// as a destination (§ 3.5). One without a resource argument would say nothing.
			if !slices.Contains(slices.Collect(maps.Values(rule)), Resource) {
				return fmt.Errorf("%s: an exit tool's rule names the argument that holds its resource", name)
			}
		default:
			return fmt.Errorf("%s: only a tool classified keep or exit has a rule", name)
		}
		if len(rule) == 0 {
			return fmt.Errorf("%s: a keep rule names the tool's arguments", name)
		}
		for arg, k := range rule {
			if !argRE.MatchString(arg) {
				return fmt.Errorf("%s: %q is not an argument's name", name, arg)
			}
			if !k.Valid() {
				return fmt.Errorf("%s: %s: an argument is value, text, path or resource, not %q", name, arg, k)
			}
		}
	}
	return nil
}

// Parse reads a classification.
func Parse(b []byte) (Classification, error) {
	c := Classification{}
	if len(bytes.TrimSpace(b)) == 0 {
		return c, nil
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("%s: %w", File, err)
	}
	for name, s := range c {
		if !ValidServer(name) {
			return nil, fmt.Errorf("%s: %q is not a server's name", File, name)
		}
		for t, cl := range s.Tools {
			if cl == legacyWrite {
				s.Tools[t] = Exit
			}
		}
		if err := s.Check(); err != nil {
			return nil, fmt.Errorf("%s: %s: %w", File, name, err)
		}
	}
	return c, nil
}

// Legacy returns the servers whose file still says write for a tool: classified before the five
// classes, each is proposed again once, as it is read now (write as exit), for the person to
// correct (step 5 of #80).
func Legacy(home string) ([]string, error) {
	b, err := os.ReadFile(filepath.Join(home, File))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var raw map[string]struct {
		Tools map[string]Class `json:"tools"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, fmt.Errorf("%s: %w", File, err)
	}
	var out []string
	for name, s := range raw {
		for _, c := range s.Tools {
			if c == legacyWrite {
				out = append(out, name)
				break
			}
		}
	}
	sort.Strings(out)
	return out, nil
}

// ParseServer reads one server's classification, as the operator proposes it: in the five
// classes, never the old write.
func ParseServer(text string) (Server, error) {
	var s Server
	dec := json.NewDecoder(strings.NewReader(text))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		return s, fmt.Errorf("a server's classification is {\"family\": …, \"tools\": {…}}: %w", err)
	}
	return s, s.Check()
}

// Load reads her classification; a missing file classifies nothing.
func Load(home string) (Classification, error) {
	b, err := os.ReadFile(filepath.Join(home, File))
	if errors.Is(err, os.ErrNotExist) {
		return Classification{}, nil
	}
	if err != nil {
		return nil, err
	}
	return Parse(b)
}

// Text is the classification as the file holds it: one tool a line, sorted.
func (c Classification) Text() string {
	b, _ := json.MarshalIndent(c, "", "  ")
	return string(b) + "\n"
}

// Text is one server's classification, as the file holds it.
func (s Server) Text() string {
	b, _ := json.MarshalIndent(s, "", "  ")
	return string(b) + "\n"
}

// With returns a copy of c where the server name is classified s.
func (c Classification) With(name string, s Server) Classification {
	out := Classification{}
	for k, v := range c {
		out[k] = v
	}
	out[name] = s
	return out
}

// Tool is a tool as its server announces it now.
type Tool struct {
	Name        string
	ReadOnly    bool     // the server says it only reads, and not that it destroys
	Destructive bool     // the server says it destroys
	Silent      bool     // the server says nothing of what it does: a connector's tools, always
	Args        []string // its arguments, from its schema; nil when not known (a connector's)
	Keeps       bool     // the server says it changes something without destroying it
	Local       bool     // the server says it reaches nothing beyond what it serves (openWorldHint false)
	Texts       []string // its arguments that hold text, from its schema; the others hold plain values
}

// Propose is the engine's proposal for a server's tools, from what the server says of each (#20):
// read when it only reads; destroy when it destroys; keep when it changes something without
// destroying it and reaches nothing beyond what it serves, with a rule on all its arguments (text
// for those that hold text, value for the others); exit otherwise, the strictest that acts. Family
// data. The person corrects it: commit is theirs to say.
func Propose(now []Tool) Server {
	s := Hinted(now)
	for _, t := range now {
		if s.Tools[t.Name] != Exit || !t.Keeps || !t.Local {
			continue
		}
		s.Tools[t.Name] = Keep
		if len(t.Args) == 0 {
			continue
		}
		rule := KeepRule{}
		for _, a := range t.Args {
			if !argRE.MatchString(a) {
				rule = nil
				break
			}
			rule[a] = Value
			if slices.Contains(t.Texts, a) {
				rule[a] = Text
			}
		}
		if rule != nil {
			if s.Keep == nil {
				s.Keep = map[string]KeepRule{}
			}
			s.Keep[t.Name] = rule
		}
	}
	return s
}

// Hinted is what the engine proposed before keep was drawn from the hints: read, destroy, or exit.
// A server classified exactly so was classified on the engine's word, not the person's.
func Hinted(now []Tool) Server {
	s := Server{Family: Data, Tools: map[string]Class{}}
	for _, t := range now {
		switch {
		case t.ReadOnly:
			s.Tools[t.Name] = Read
		case t.Destructive:
			s.Tools[t.Name] = Destroy
		default:
			s.Tools[t.Name] = Exit
		}
	}
	return s
}

// Auto says whether the engine may apply its proposal s for a server's tools now by itself,
// without a card (#20): the server has tools, and every tool s classes read says it reaches nothing
// beyond what it serves, so that family data puts no open web in her run (I1). A server that does
// not say so is the person's to classify.
func Auto(now []Tool, s Server) bool {
	if len(now) == 0 {
		return false
	}
	for _, t := range now {
		if s.Tools[t.Name] == Read && !t.Local {
			return false
		}
	}
	return true
}

// Untouched says whether the classification c is the engine's earlier proposal for the tools now,
// as it was accepted, nothing corrected: the engine may replace it by its proposal of now.
func (c Server) Untouched(now []Tool) bool {
	h := Hinted(now)
	return c.Family == Data && len(c.Keep) == 0 && maps.Equal(c.Tools, h.Tools)
}

// Matches refuses a classification that does not name exactly the tools the server has now: a
// correction cannot classify a tool that is not there, nor leave one out.
func (s Server) Matches(now []Tool) error {
	have := map[string]bool{}
	for _, t := range now {
		have[t.Name] = true
		if _, ok := s.Tools[t.Name]; !ok {
			return fmt.Errorf("the tool %s is not classified", t.Name)
		}
	}
	for name := range s.Tools {
		if !have[name] {
			return fmt.Errorf("the server has no tool %s now", name)
		}
	}
	for _, t := range now {
		if t.Args == nil {
			continue
		}
		for arg := range s.Keep[t.Name] {
			if !slices.Contains(t.Args, arg) {
				return fmt.Errorf("the tool %s has no argument %s", t.Name, arg)
			}
		}
	}
	return nil
}

// State is where a tool stands: its class, or one of these.
type State string

const (
	NotClassified State = "not classified"
	Gone          State = "gone" // classified, no longer on the server
)

// Row is one tool and its state.
type Row struct {
	Tool  string
	State State
}

// Compare says, for each tool the server has now or had when classified, where it stands.
func (s Server) Compare(now []Tool) []Row {
	var rows []Row
	have := map[string]bool{}
	for _, t := range now {
		have[t.Name] = true
		if c := s.Tools[t.Name]; c.Valid() {
			rows = append(rows, Row{t.Name, State(c)})
		} else {
			rows = append(rows, Row{t.Name, NotClassified})
		}
	}
	for name := range s.Tools {
		if !have[name] {
			rows = append(rows, Row{name, Gone})
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Tool < rows[j].Tool })
	return rows
}

// Rule is the permission rule of a server's tool, as Claude Code names it.
func Rule(server, tool string) string { return "mcp__" + server + "__" + tool }

// Rules splits a server's tools now into those a reader may call, classified read, and those she
// is denied: every other tool, whatever its class, not classified, or new (I12).
func (s Server) Rules(server string, now []Tool) (allow, deny []string) {
	for _, t := range now {
		if s.Tools[t.Name] == Read {
			allow = append(allow, Rule(server, t.Name))
		} else {
			deny = append(deny, Rule(server, t.Name))
		}
	}
	sort.Strings(allow)
	sort.Strings(deny)
	return allow, deny
}

// ConnectorsFile lists the connectors of the person's account she may use.
const ConnectorsFile = "connectors.json"

// ConnectorPrefix starts the name Claude Code gives a connector of the account.
const ConnectorPrefix = "claude_ai_"

var notName = regexp.MustCompile(`[^A-Za-z0-9_-]`)

// ConnectorServer is the server's name Claude Code gives a connector: "Google Calendar" is
// claude_ai_Google_Calendar.
func ConnectorServer(connector string) string {
	return ConnectorPrefix + notName.ReplaceAllString(strings.TrimSpace(connector), "_")
}

// IsConnector says whether a server's name is a connector's.
func IsConnector(server string) bool { return strings.HasPrefix(server, ConnectorPrefix) }

// Connectors reads connectors.json: the connectors she may use, by server name.
func Connectors(home string) ([]string, error) {
	names, err := ConnectorNames(home)
	if err != nil || len(names) == 0 {
		return nil, err
	}
	out := make([]string, 0, len(names))
	for server := range names {
		out = append(out, server)
	}
	sort.Strings(out)
	return out, nil
}

// ConnectorNames reads connectors.json: each allowed connector's server name, and its name as the
// person wrote it ("Google Sheets").
func ConnectorNames(home string) (map[string]string, error) {
	b, err := os.ReadFile(filepath.Join(home, ConnectorsFile))
	if errors.Is(err, os.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	var f struct {
		Allowed []string `json:"allowed"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", ConnectorsFile, err)
	}
	out := map[string]string{}
	for _, c := range f.Allowed {
		out[ConnectorServer(c)] = strings.TrimSpace(c)
	}
	return out, nil
}

// Announced is what Claude Code announced of the connectors' tools, kept in the engine's state:
// the engine cannot ask a connector itself.
type Announced struct {
	At    time.Time            `json:"at"`    // when Claude Code last announced tools
	Tools map[string][]string  `json:"tools"` // server → tool names
	Seen  map[string]time.Time `json:"seen"`  // server → when its tools were last announced
}

// AnnouncedFile is where it is kept, in the engine's state.
const AnnouncedFile = "connectors-announced.json"

// AnnouncedServers returns the connectors named among names, each with its tools: every tool named
// mcp__claude_ai_<x>__<tool>.
func AnnouncedServers(names []string) map[string][]string {
	out := map[string][]string{}
	for _, n := range names {
		rest, ok := strings.CutPrefix(n, "mcp__")
		if !ok {
			continue
		}
		server, tool, ok := strings.Cut(rest, "__")
		if !ok || !IsConnector(server) || !ValidServer(server) || !toolRE.MatchString(tool) {
			continue
		}
		if !slices.Contains(out[server], tool) {
			out[server] = append(out[server], tool)
		}
	}
	for _, ts := range out {
		sort.Strings(ts)
	}
	return out
}

// SaveAnnounced keeps what Claude Code announced. Claude Code connects to the connectors while it
// starts and announces those connected by then, so one that is not among names keeps the tools it
// was last announced with.
func SaveAnnounced(state string, at time.Time, names []string) (Announced, error) {
	a, err := LoadAnnounced(state)
	if err != nil {
		return a, err
	}
	if a.Tools == nil {
		a.Tools = map[string][]string{}
	}
	if a.Seen == nil {
		a.Seen = map[string]time.Time{}
	}
	a.At = at
	for server, ts := range AnnouncedServers(names) {
		a.Tools[server], a.Seen[server] = ts, at
	}
	b, _ := json.MarshalIndent(a, "", "  ")
	if err := os.MkdirAll(state, 0o700); err != nil {
		return a, err
	}
	path := filepath.Join(state, AnnouncedFile)
	if err := os.WriteFile(path+".tmp", b, 0o600); err != nil {
		return a, err
	}
	return a, os.Rename(path+".tmp", path)
}

// LoadAnnounced reads what Claude Code last announced; nothing when it never did.
func LoadAnnounced(state string) (Announced, error) {
	var a Announced
	b, err := os.ReadFile(filepath.Join(state, AnnouncedFile))
	if errors.Is(err, os.ErrNotExist) {
		return a, nil
	}
	if err != nil {
		return a, err
	}
	return a, json.Unmarshal(b, &a)
}

// Lister lists the tools of her servers now.
type Lister struct {
	Home  string // her folder: mcp.json and connectors.json
	State string // the engine's state: what Claude Code announced of the connectors
}

// ErrUnknownServer means the server is neither in mcp.json nor an allowed connector.
var ErrUnknownServer = errors.New("not a server of mcp.json nor a connector of connectors.json")

// Servers lists her servers: those of mcp.json, then the allowed connectors.
func (l Lister) Servers() ([]string, error) {
	servers, err := mcp.Servers(l.Home)
	if err != nil {
		return nil, err
	}
	out := mcp.Names(servers)
	conns, err := Connectors(l.Home)
	return append(out, conns...), err
}

// List returns the tools the server has now: a server of mcp.json is asked (tools/list); a
// connector's tools are those Claude Code announced last, without hints.
func (l Lister) List(ctx context.Context, server string) ([]Tool, error) {
	if IsConnector(server) {
		conns, err := Connectors(l.Home)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(conns, server) {
			return nil, fmt.Errorf("%s: %w", server, ErrUnknownServer)
		}
		a, err := LoadAnnounced(l.State)
		if err != nil {
			return nil, err
		}
		names, ok := a.Tools[server]
		if !ok {
			return nil, fmt.Errorf("%s: its tools are not known yet: run `assistant tools connectors`", server)
		}
		var out []Tool
		for _, n := range names {
			out = append(out, Tool{Name: n, Silent: true})
		}
		return out, nil
	}
	servers, err := mcp.Servers(l.Home)
	if err != nil {
		return nil, err
	}
	s, ok := servers[server]
	if !ok {
		return nil, fmt.Errorf("%s: %w", server, ErrUnknownServer)
	}
	if !ValidServer(server) {
		return nil, fmt.Errorf("%q: a server's name is letters, digits, _ and -", server)
	}
	ctx, cancel := context.WithTimeout(ctx, mcp.Timeout)
	defer cancel()
	c, err := mcp.Start(ctx, s, l.Home)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	listed, err := c.ListTools(ctx)
	if err != nil {
		return nil, err
	}
	var out []Tool
	for _, t := range listed {
		if !toolRE.MatchString(t.Name) {
			return nil, fmt.Errorf("%s: %q is not a tool's name the engine can classify", server, t.Name)
		}
		out = append(out, Tool{Name: t.Name, ReadOnly: t.ReadOnly(), Destructive: t.Destructive(), Silent: t.Silent(), Args: t.Args(),
			Keeps: t.Keeps(), Local: t.Local(), Texts: t.Texts()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	if l.State != "" {
		SaveListed(l.State, server, out) // a copy for the hook; the listing stands without it
	}
	return out, nil
}

// ListedDir is where the engine keeps, in its state, what each server of mcp.json said of its
// tools when it was last listed: the hook reads it to know a tool its server says nothing of,
// without starting the server (#20).
const ListedDir = "listed"

func listedFile(state, server string) string {
	return filepath.Join(state, ListedDir, server+".json")
}

// SaveListed keeps what the server said of its tools.
func SaveListed(state, server string, ts []Tool) error {
	if !ValidServer(server) {
		return fmt.Errorf("%q is not a server's name", server)
	}
	b, err := json.Marshal(ts)
	if err != nil {
		return err
	}
	path := listedFile(state, server)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(path+".tmp", b, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

// Listed is the server's tool as the server said it was last listed, and whether it is known.
func Listed(state, server, tool string) (Tool, bool) {
	if !ValidServer(server) {
		return Tool{}, false
	}
	b, err := os.ReadFile(listedFile(state, server))
	if err != nil {
		return Tool{}, false
	}
	var ts []Tool
	if json.Unmarshal(b, &ts) != nil {
		return Tool{}, false
	}
	for _, t := range ts {
		if t.Name == tool {
			return t, true
		}
	}
	return Tool{}, false
}

// AlwaysRule is the rule the person's "always" gives an exit tool its server says nothing of
// (#20): keep, on every argument of its schema, text for those that hold text, value for the
// others; a connector's tool, whose schema is not known, on the arguments of the call, text for a
// string or a list of strings. False when the tool says something of itself (its hints decided
// its class), or has an argument whose name cannot be in a rule.
func AlwaysRule(t Tool, args json.RawMessage) (KeepRule, bool) {
	if !t.Silent {
		return nil, false
	}
	rule := KeepRule{}
	if t.Args != nil {
		for _, a := range t.Args {
			rule[a] = Value
			if slices.Contains(t.Texts, a) {
				rule[a] = Text
			}
		}
	} else {
		var m map[string]any
		if len(bytes.TrimSpace(args)) > 0 && json.Unmarshal(args, &m) != nil {
			return nil, false
		}
		for a, v := range m {
			rule[a] = Value
			switch v := v.(type) {
			case string:
				rule[a] = Text
			case []any:
				texts := len(v) > 0
				for _, x := range v {
					if _, ok := x.(string); !ok {
						texts = false
					}
				}
				if texts {
					rule[a] = Text
				}
			}
		}
	}
	for a := range rule {
		if !argRE.MatchString(a) {
			return nil, false
		}
	}
	return rule, true
}

// MaxShown is how many tools of one server the operator is shown.
const MaxShown = 60

// View is what the operator is told of the person's servers at each turn: each server's name,
// where it comes from, its family when classified, and its tools with their class. Names only,
// each one checked: no description of a server's goes in. A server of mcp.json not classified is
// not started for this: its tools are listed when its classification is proposed.
func (l Lister) View() string {
	servers, err := l.Servers()
	var b strings.Builder
	b.WriteString("# Your servers\n\nThe person's servers, as the engine knows them (mcp.json, connectors.json, settings/tools.json): names only. " +
		"Never ask the person for a server's or a tool's name: they are here. A tool `read` only reads; `keep` changes what stays in their accounts; " +
		"`exit` can carry something out (sending, sharing, fetching); `destroy` cannot be undone; `commit` pays, confirms or cancels and is never called; " +
		"a tool not classified is never allowed. A keep tool goes at once only when its rule, in brackets, covers the call: " +
		"every argument named there, a `value` never a formula, a `text` plain (no markup, no image), a `path` a file in your folder, " +
		"a `resource` the id of one of the person's own resources on that server; any other call of it is stopped and shown to the person. " +
		"An exit tool with a rule goes at once only when the rule covers the call and its `resource` is one the person approved as a destination.\n\n")
	if err != nil {
		b.WriteString("The engine could not list them: " + oneLine(err.Error()) + "\n\n")
	}
	if len(servers) == 0 {
		b.WriteString("None yet.\n\n")
		return b.String()
	}
	c, cerr := Load(l.Home)
	if cerr != nil {
		b.WriteString("settings/tools.json could not be read: " + oneLine(cerr.Error()) + "\n\n")
	}
	var announced Announced
	if a, err := LoadAnnounced(l.State); err == nil {
		announced = a
	}
	for _, name := range servers {
		if !ValidServer(name) {
			continue
		}
		from := "mcp.json"
		var known []string
		if IsConnector(name) {
			from, known = "connector", announced.Tools[name]
		}
		s, classified := c[name]
		byClass := map[string][]string{}
		seen := map[string]bool{}
		for t, cl := range s.Tools {
			if toolRE.MatchString(t) {
				shown := t
				if cl == Keep {
					shown += " " + s.KeepShown(t)
				}
				byClass[string(cl)] = append(byClass[string(cl)], shown)
				seen[t] = true
			}
		}
		for _, t := range known {
			if !seen[t] && toolRE.MatchString(t) {
				byClass["not classified"] = append(byClass["not classified"], t)
				seen[t] = true
			}
		}
		head := "not classified"
		if classified {
			head = string(s.Family)
		}
		fmt.Fprintf(&b, "- %s (%s, %s)", name, from, head)
		shown, parts := 0, []string{}
		for _, cl := range append(classNames(), "not classified") {
			ts := byClass[cl]
			sort.Strings(ts)
			if room := MaxShown - shown; len(ts) > room {
				ts = ts[:room]
			}
			shown += len(ts)
			if len(ts) > 0 {
				parts = append(parts, cl+": "+strings.Join(ts, ", "))
			}
		}
		switch {
		case len(parts) > 0:
			b.WriteString(": " + strings.Join(parts, "; "))
			if n := len(seen) - shown; n > 0 {
				fmt.Fprintf(&b, "; and %d more", n)
			}
		case IsConnector(name):
			b.WriteString(": its tools are not known yet (the person runs `assistant tools connectors`)")
		default:
			b.WriteString(": its tools are listed when you propose its classification")
		}
		b.WriteString("\n")
	}
	b.WriteString("\n")
	return b.String()
}

func classNames() []string {
	var out []string
	for _, c := range Classes {
		out = append(out, string(c))
	}
	return out
}

func oneLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	return s
}
