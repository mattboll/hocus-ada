// Package run starts her Claude Code runs: the settings and sandbox that hold the floor every run
// stands on, whatever its role, and the process itself (docs/architecture.md § 2, § 3.1).
package run

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/mattboll/hocus-ada/internal/home"
)

// Role is what a run is for. In this sprint it changes only what the floor requires; each
// role's tools come with the role itself.
type Role string

const (
	Operator  Role = "operator"   // reads only the person and typed facts, and acts
	Reader    Role = "reader"     // reads the person's data, does not act
	WebReader Role = "web-reader" // reads the open web, does not act
	Dream     Role = "dream"      // reads only the person's journal, her memory and the registry
	Agent     Role = "agent"      // works in a project, reads what it holds, pull requests included
	// Depositor puts one file in one resource: it reads only typed facts, has no file tool, and
	// calls one tool that writes (docs/architecture.md § 3.9).
	Depositor Role = "deposit"
	// Exiter makes one call the person approved, whole, on a card: it reads only that call, has no
	// file tool, and calls that one tool, its arguments checked by a hook (docs/architecture.md
	// § 3.5).
	Exiter Role = "exit"
	// Composer writes a web run's brief or an agent's instruction from the person's own messages,
	// when the conversation that asks read outside content: it reads only those messages, given
	// by the engine, and has no tool at all (docs/architecture.md § 3.3).
	Composer Role = "brief"
)

// Roles lists every role, for tests and checks.
var Roles = []Role{Operator, Reader, WebReader, Dream, Agent, Depositor, Exiter, Composer}

// LoadsConnectors says whether the role may load the account's connectors: those whose
// permissions allow only one resource's tools, and the operator, whose every call of a server's
// tool is decided by the engine's hook (docs/architecture.md § 3.5).
func (r Role) LoadsConnectors() bool {
	return r == Depositor || r == Exiter || r == Operator
}

func (r Role) valid() bool {
	for _, x := range Roles {
		if r == x {
			return true
		}
	}
	return false
}

// IsReader says whether the role reads outside content.
func (r Role) IsReader() bool { return r == Reader || r == WebReader }

// OwnConfig says whether the role's Claude Code has a configuration folder of its own, out of
// every run's reach, with its own token: the roles that read outside content (I14).
func (r Role) OwnConfig() bool { return r.IsReader() || r == Agent }

// checked says whether each call of the role's runs is checked by a hook of the engine.
func (r Role) checked() bool { return r == Exiter }

// Settings is the Claude Code settings file of a run.
type Settings struct {
	Permissions Permissions `json:"permissions"`
	Sandbox     Sandbox     `json:"sandbox"`
	// AutoMemoryEnabled is always false: Claude Code's automatic memory would keep text outside
	// her folder, where a later run reads it again (I14).
	AutoMemoryEnabled bool `json:"autoMemoryEnabled"`
	// Hooks are the engine's checks before a tool runs: a steward's (its resource), the operator's
	// and the dream's (the mark, docs/architecture.md § 3.2).
	Hooks map[string][]HookMatcher `json:"hooks,omitempty"`
}

// HookMatcher runs its hooks before the tools it matches.
type HookMatcher struct {
	Matcher string `json:"matcher"`
	Hooks   []Hook `json:"hooks"`
}

// Hook is a command Claude Code runs with the call on its standard input: exit 2 refuses it.
type Hook struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Timeout int    `json:"timeout,omitempty"`
}

type Permissions struct {
	Allow                        []string `json:"allow"`
	Deny                         []string `json:"deny"`
	DefaultMode                  string   `json:"defaultMode"`
	DisableBypassPermissionsMode string   `json:"disableBypassPermissionsMode"`
}

type Sandbox struct {
	Enabled                  bool       `json:"enabled"`
	AutoAllowBashIfSandboxed bool       `json:"autoAllowBashIfSandboxed"`
	AllowUnsandboxedCommands bool       `json:"allowUnsandboxedCommands"`
	FailIfUnavailable        bool       `json:"failIfUnavailable"`
	Filesystem               Filesystem `json:"filesystem"`
	Network                  Network    `json:"network"`
}

type Filesystem struct {
	DenyWrite []string `json:"denyWrite"`
	DenyRead  []string `json:"denyRead"`
	// AllowRead opens again, for reading, a folder under one DenyRead closes; DenyRead inside it
	// still wins.
	AllowRead []string `json:"allowRead,omitempty"`
	// AllowWrite opens, for writing, a folder besides the working folder: her shell's folders given
	// for writing (#23).
	AllowWrite []string `json:"allowWrite,omitempty"`
}

type Network struct {
	AllowedDomains []string `json:"allowedDomains"`
}

// A path the floor protects, absolute.
type guarded struct {
	path string
	dir  bool
}

// secrets are the person's credentials, relative to their home: no run reads them.
var secrets = []guarded{
	{".ssh", true}, {".gnupg", true}, {".password-store", true}, {".local/share/keyrings", true},
	{".aws", true}, {".azure", true}, {".config/gcloud", true}, {".kube", true}, {".docker", true},
	{".config/gh", true}, {".config/glab-cli", true}, {".git-credentials", false}, {".netrc", false},
	{".claude/.credentials.json", false}, {".claude.json", false},
}

// rules are, in her folder, what only the engine writes (I10, I21).
var rules = []guarded{
	{home.Marker, false}, {"config.json", false}, {"mcp.json", false}, {"connectors.json", false},
	{".gitignore", false}, {".claude", true}, {".git", true},
	{"journal", true}, {"registry", true}, {"settings", true},
	{"memory/skills", true}, {"memory/lists", true}, {"memory/threads.md", false},
}

// Floor is what every run is denied, whatever its role.
type Floor struct {
	NoRead  []guarded // neither read nor written
	NoWrite []guarded // read maybe, never written
}

// Paths returns every path the floor protects.
func (f Floor) Paths() []string {
	var out []string
	for _, g := range append(append([]guarded{}, f.NoRead...), f.NoWrite...) {
		out = append(out, g.path)
	}
	return out
}

// FloorOf computes the protected paths of the folder p.
func FloorOf(p home.Paths) (Floor, error) {
	user, err := os.UserHomeDir()
	if err != nil {
		return Floor{}, err
	}
	var f Floor
	for _, s := range secrets {
		f.NoRead = append(f.NoRead, guarded{filepath.Join(user, s.path), s.dir})
	}
	f.NoRead = append(f.NoRead,
		guarded{p.DoorConfig, true}, guarded{p.Browser, true},
		guarded{p.Outside, true}, guarded{p.Transcripts, true}, // I14
		guarded{filepath.Join(p.State, DraftsDir), true}, // drafts, written by readers (I2)
		guarded{filepath.Join(p.State, UndoDir), true},   // the copies that take her changes back (I25)
	)
	for _, r := range rules {
		f.NoWrite = append(f.NoWrite, guarded{filepath.Join(p.Home, r.path), r.dir})
	}
	f.NoWrite = append(f.NoWrite, guarded{p.State, true}, guarded{p.Engine, false},
		// The agents' git configuration: the engine writes it, an agent only reads it.
		guarded{p.Agents, true},
		// What the person sent: a draft may attach only those files, so no run adds one.
		guarded{filepath.Join(p.Home, Inbox), true})
	return f, nil
}

// Inbox is where the files the person sends are put: received documents, outside content.
const Inbox = "inbox"

// DraftsDir is where the engine keeps the drafts readers wrote, in its state: no run reads it.
const DraftsDir = "drafts"

// UndoDir is where the engine keeps the copies of what her runs change outside her folder, in its
// state: no run reads or writes it (#22).
const UndoDir = "undo"

// floorOf adds to the floor what the role may not read: the operator and the dream read only the
// person and typed facts (I1, I15), so not the files received in the inbox.
func floorOf(p home.Paths, role Role) (Floor, error) {
	f, err := FloorOf(p)
	if err != nil {
		return f, err
	}
	if role == Operator || role == Dream {
		f.NoRead = append(f.NoRead, guarded{filepath.Join(p.Home, Inbox), true})
	}
	if role == Agent {
		// An agent works in its project: her folder and the engine's state are not its business,
		// reading included (I18).
		f.NoRead = append(f.NoRead, guarded{p.Home, true}, guarded{p.State, true})
	}
	return f, nil
}

// Spec is what a run's settings depend on.
type SettingsSpec struct {
	Role           Role
	Allow          []string // permission rules the role needs, checked against the floor
	Deny           []string // tools denied besides the floor's: her servers' tools not classified read
	AllowedDomains []string // the network the sandbox lets through
	Hook           string   // a command that checks each tool call before it runs: a steward's, the operator's, the dream's
	// After is a command run after each call of her file tools and her shell: it records what
	// they changed outside her folder, to be taken back (#22). The operator's only.
	After string
	// ShellNoWrite are folders given for writing her shell does not write: too big for the engine
	// to keep a copy of before each command (#22). Her file tools still write them.
	ShellNoWrite []string
}

// AutoSettings are the settings of a run in auto mode (docs/architecture.md § 2): no floor, no
// sandbox, as in the person's own conversation; Claude Code's automatic memory off, her memory
// being her folder. before and after, when set, run around each call of her file tools: the
// copies that make her changes undoable (§ 5.6).
func AutoSettings(before, after string) Settings {
	// No list is null: Claude Code ignores a settings file it cannot validate, hooks included.
	s := Settings{Permissions: Permissions{Allow: []string{}, Deny: []string{}, DefaultMode: "auto",
		DisableBypassPermissionsMode: "disable"},
		Sandbox: Sandbox{Filesystem: Filesystem{DenyWrite: []string{}, DenyRead: []string{}}, Network: Network{AllowedDomains: []string{}}}}
	if before != "" && after != "" {
		s.Hooks = map[string][]HookMatcher{
			"PreToolUse":  {{Matcher: FileMatcher, Hooks: []Hook{{Type: "command", Command: before, Timeout: 120}}}},
			"PostToolUse": {{Matcher: FileMatcher, Hooks: []Hook{{Type: "command", Command: after, Timeout: 120}}}},
		}
	}
	return s
}

// FileMatcher are the file tools that change a file: the calls undo keeps a copy around.
const FileMatcher = "Edit|MultiEdit|Write|NotebookEdit"

// Build makes the settings of a run. It refuses an allow rule that touches what the floor
// protects, and a role it does not know.
func Build(p home.Paths, s SettingsSpec) (Settings, error) {
	if !s.Role.valid() {
		return Settings{}, fmt.Errorf("unknown role %q", s.Role)
	}
	f, err := floorOf(p, s.Role)
	if err != nil {
		return Settings{}, err
	}
	if err := checkAllow(p, f, s); err != nil {
		return Settings{}, err
	}
	deny := []string{"ListAgents", "SendMessage"} // I11
	if !s.Role.IsReader() {
		deny = append(deny, "Agent")
	}
	for _, d := range s.Deny {
		if !ruleRE.MatchString(d) {
			return Settings{}, fmt.Errorf("deny rule %q: not a rule", d)
		}
		deny = append(deny, d)
	}
	if s.Role == Operator && len(s.AllowedDomains) > 0 {
		// Her shell has no network: a command that reached it would be an exit no card shows (I23).
		return Settings{}, errors.New("her run has no network: her shell's is closed")
	}
	var denyRead, denyWrite, allowRead, allowWrite []string
	if len(s.ShellNoWrite) > 0 && s.Role != Operator {
		return Settings{}, errors.New("only her shell writes the folders given for writing")
	}
	if s.Role == Operator {
		// Her shell writes in her folder, never her memory: what a command read could reach her
		// clean notes, and the hook does not see what it writes (I23). Her file tools write it,
		// each call decided by the hook.
		denyWrite = append(denyWrite, sandboxPath(filepath.Join(p.Home, "memory")))
		// It reads what her file tools read: her folder and the folders given to her, what looks
		// like a secret in them left out; the rest of the people's folders is closed to it.
		denyRead, allowRead = shellReads(s)
		// It writes the folders given for writing her file tools write, but those too big to keep
		// a copy of, and never what looks like a secret in them (#23).
		allowWrite, denyWrite = shellWrites(p, s, denyWrite)
	}
	for _, g := range f.NoRead {
		deny = append(deny, rule("Read", g), rule("Edit", g))
		denyRead = append(denyRead, sandboxPath(g.path))
		denyWrite = append(denyWrite, sandboxPath(g.path))
	}
	for _, g := range f.NoWrite {
		deny = append(deny, rule("Edit", g))
		denyWrite = append(denyWrite, sandboxPath(g.path))
	}
	var hooks map[string][]HookMatcher
	switch {
	case s.Hook != "" && !s.Role.checked() && s.Role != Operator && s.Role != Dream:
		return Settings{}, errors.New("only a steward's, an exit's, the operator's and the dream's calls are checked by a hook")
	case s.Role.checked() && s.Hook == "":
		return Settings{}, fmt.Errorf("a %s's calls are checked by a hook", s.Role)
	case s.Hook != "":
		// The operator's hook may copy a folder given for writing before her shell's first command
		// there: it has more time.
		timeout := 30
		if s.Role == Operator {
			timeout = 120
		}
		hooks = map[string][]HookMatcher{"PreToolUse": {{Matcher: "*", Hooks: []Hook{{Type: "command", Command: s.Hook, Timeout: timeout}}}}}
	}
	if s.After != "" {
		if s.Role != Operator || s.Hook == "" {
			return Settings{}, errors.New("only the operator's calls are recorded after they run")
		}
		hooks["PostToolUse"] = []HookMatcher{{Matcher: AfterMatcher, Hooks: []Hook{{Type: "command", Command: s.After, Timeout: 120}}}}
	}
	return Settings{
		Hooks: hooks,
		Permissions: Permissions{
			Allow:                        orEmpty(s.Allow),
			Deny:                         deny,
			DefaultMode:                  "default",
			DisableBypassPermissionsMode: "disable",
		},
		Sandbox: Sandbox{
			Enabled: true,
			// An agent's commands that are not allowed go to the approval tool, sandboxed or not.
			AutoAllowBashIfSandboxed: s.Role != Agent,
			AllowUnsandboxedCommands: false,
			FailIfUnavailable:        true,
			Filesystem:               Filesystem{DenyWrite: denyWrite, DenyRead: denyRead, AllowRead: allowRead, AllowWrite: allowWrite},
			Network:                  Network{AllowedDomains: orEmpty(s.AllowedDomains)},
		},
	}, nil
}

// AfterMatcher are the tools whose calls are recorded after they run: those that write files.
const AfterMatcher = "Bash|Edit|Write|MultiEdit|NotebookEdit"

// closedToHerShell are where people keep their files: her shell reads none of them, but the
// folders her file tools read (I23).
var closedToHerShell = []string{"/home", "/root", "/mnt", "/media", "/srv", "/var/mail", "/run/user"}

// shellReads are, for her shell, the folders closed to it, and those opened again: the folders
// her file tools read, from their allow rules, and inside them what their deny rules leave out.
func shellReads(s SettingsSpec) (deny, allow []string) {
	deny = append(deny, closedToHerShell...)
	if user, err := os.UserHomeDir(); err == nil && !slices.ContainsFunc(closedToHerShell, func(c string) bool { return within(user, c) }) {
		deny = append(deny, user)
	}
	for _, a := range s.Allow {
		if path, ok := absoluteRule("Read", a); ok {
			allow = append(allow, strings.TrimSuffix(path, "/**"))
		}
	}
	for _, d := range s.Deny {
		if path, ok := absoluteRule("Read", d); ok {
			deny = append(deny, path)
		}
	}
	return deny, allow
}

// shellWrites are, for her shell, the folders opened for writing, from her file tools' allow rules,
// and those closed: the ones too big to keep a copy of, and what her file tools' deny rules keep
// from writing.
func shellWrites(p home.Paths, s SettingsSpec, deny []string) (allow, _ []string) {
	for _, a := range s.Allow {
		// Her folder is her shell's working folder already; her memory in it stays closed.
		if path, ok := absoluteRule("Edit", a); ok && !within(path, p.Home) {
			allow = append(allow, strings.TrimSuffix(path, "/**"))
		}
	}
	deny = append(deny, s.ShellNoWrite...)
	for _, d := range s.Deny {
		if path, ok := absoluteRule("Edit", d); ok {
			deny = append(deny, path)
		}
	}
	return allow, deny
}

// absoluteRule is the absolute path of a permission rule of tool written on one ("Tool(//…)").
func absoluteRule(tool, rule string) (string, bool) {
	inner, ok := strings.CutPrefix(rule, tool+"(//")
	if !ok || !strings.HasSuffix(inner, ")") {
		return "", false
	}
	return "/" + strings.TrimSuffix(inner, ")"), true
}

// rule writes a permission rule on an absolute path: Claude Code reads "//" as the root of the
// filesystem, and a single "/" as relative to the settings file.
func rule(tool string, g guarded) string {
	if g.dir {
		return tool + "(/" + g.path + "/**)"
	}
	return tool + "(/" + g.path + ")"
}

// sandboxPath writes an absolute path for the sandbox's filesystem lists, which, unlike
// permission rules, read a single leading "/" as the root. On Linux an entry for a path that does
// not exist has no effect: Prepare creates the folders before a run.
func sandboxPath(abs string) string { return abs }

// Prepare creates the protected folders that may not exist yet, so the sandbox's entries on
// them take effect.
func Prepare(p home.Paths) error {
	for _, d := range []string{p.Outside, p.Transcripts, p.Agents, p.State, filepath.Join(p.State, DraftsDir), filepath.Join(p.State, UndoDir), p.DoorConfig, p.Browser, filepath.Join(p.Home, Inbox)} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
	}
	return nil
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

var ruleRE = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9_-]*)(?:\((.*)\))?$`)

// checkAllow refuses an allow rule that grants a denied tool, or reads or writes a protected
// path or anything under it. A broader rule (her whole memory) is allowed: deny rules win over
// allow rules, and the floor denies the protected parts.
func checkAllow(p home.Paths, f Floor, s SettingsSpec) error {
	for _, a := range s.Allow {
		m := ruleRE.FindStringSubmatch(a)
		if m == nil {
			return fmt.Errorf("allow rule %q: not a rule", a)
		}
		tool, arg := m[1], m[2]
		switch tool {
		case "ListAgents", "SendMessage":
			return fmt.Errorf("allow rule %q: denied to every run", a)
		case "Agent":
			if !s.Role.IsReader() {
				return fmt.Errorf("allow rule %q: only readers start sub-agents", a)
			}
		case "Read", "Edit", "Write", "NotebookEdit", "Grep", "Glob":
			if arg == "" {
				continue
			}
			path, glob, err := absRule(p, arg)
			if err != nil {
				return fmt.Errorf("allow rule %q: %w", a, err)
			}
			guards := f.NoRead
			if tool != "Read" && tool != "Grep" && tool != "Glob" {
				guards = append(guards[:len(guards):len(guards)], f.NoWrite...)
			}
			for _, g := range guards {
				// A glob inside the path may reach anything under the folder it starts in.
				if within(path, g.path) || glob && within(g.path, path) {
					return fmt.Errorf("allow rule %q: touches %s, which no run may", a, g.path)
				}
			}
		}
	}
	return nil
}

// absRule resolves the path of a rule to an absolute path without its trailing glob. When a glob
// remains inside the path, it returns the folder the glob starts in, and glob true.
func absRule(p home.Paths, arg string) (string, bool, error) {
	arg = strings.TrimSuffix(strings.TrimSuffix(arg, "/**"), "/*")
	switch {
	case strings.HasPrefix(arg, "//"):
		arg = arg[1:]
	case strings.HasPrefix(arg, "~/"):
		user, err := os.UserHomeDir()
		if err != nil {
			return "", false, err
		}
		arg = filepath.Join(user, arg[2:])
	case strings.HasPrefix(arg, "/"):
		return "", false, fmt.Errorf("a single leading slash is relative to the settings file: write // for an absolute path")
	default:
		arg = filepath.Join(p.Home, arg)
	}
	if i := strings.IndexAny(arg, "*?[{"); i >= 0 {
		return filepath.Dir(arg[:i] + "x"), true, nil
	}
	return filepath.Clean(arg), false, nil
}

// within says whether path is base or under it.
func within(path, base string) bool {
	rel, err := filepath.Rel(base, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}
