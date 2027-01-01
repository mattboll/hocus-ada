// Package mark decides, before each call of a run that holds her folder, whether the call reads
// outside content, and what a run that read some may no longer do (docs/architecture.md § 3.2).
//
// The operator's run is marked at its first such call, and stays marked until its session ends
// (after the dream). A marked run writes only in memory/outside/, and gives an agent or a web run
// nothing but the person's message: what it read could steer those. A clean run (the dream,
// the digest) is refused any call that would mark it.
package mark

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/mattboll/hocus-ada/internal/command"
	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/journal"
	"github.com/mattboll/hocus-ada/internal/resources"
	"github.com/mattboll/hocus-ada/internal/undo"
)

// OutsideDir is where a marked run keeps what it wants to remember, relative to her folder: no
// clean run reads it.
const OutsideDir = "memory/outside"

// DeskTool is the engine's tool that drives the desktop: its answer is what a run saw on the
// screen, outside content.
const DeskTool = "mcp__assistant__desk"

// ReadTool is the engine's tool that starts a web run: on the person's words, its text comes back
// to her, outside content (#5).
const ReadTool = "mcp__assistant__read"

// CommandTool is the engine's tool that runs one of the person's named commands: what a command
// that reaches the network prints is outside content (#24).
const CommandTool = "mcp__assistant__run_command"

// The engine's own servers, as the operator's run names them: they read nothing from outside but
// the desk's answer and a web run's text.
var engineServers = []string{"assistant", "assistant-ask"}

// Call is a call as Claude Code gives it to a PreToolUse hook.
type Call struct {
	Tool  string          `json:"tool_name"`
	Input json.RawMessage `json:"tool_input"`
	Cwd   string          `json:"cwd"`
	ID    string          `json:"tool_use_id"` // the same before and after the call
}

// ParseCall reads a call from the hook's standard input.
func ParseCall(b []byte) (Call, error) {
	var c Call
	if err := json.Unmarshal(b, &c); err != nil || c.Tool == "" {
		return c, errors.New("the engine could not read the call")
	}
	return c, nil
}

func (c Call) args() map[string]any {
	m := map[string]any{}
	if len(c.Input) > 0 {
		json.Unmarshal(c.Input, &m)
	}
	return m
}

func (c Call) str(key string) string {
	s, _ := c.args()[key].(string)
	return s
}

// target is the path a file tool works on, absolute and with its links resolved as far as they
// exist; "" for a call that is not a file tool's.
func (c Call) target(p home.Paths) string {
	var path string
	switch c.Tool {
	case "Read", "Edit", "MultiEdit", "Write":
		path = c.str("file_path")
	case "NotebookEdit":
		path = c.str("notebook_path")
	case "Grep", "Glob":
		path = c.str("path")
		if path == "" {
			path = "."
		}
	default:
		return ""
	}
	if path == "" {
		return ""
	}
	if !filepath.IsAbs(path) {
		base := c.Cwd
		if base == "" {
			base = p.Home
		}
		path = filepath.Join(base, path)
	}
	return resolve(filepath.Clean(path))
}

// resolve follows the links of path's longest part that exists.
func resolve(path string) string {
	rest := ""
	for cur := path; ; cur = filepath.Dir(cur) {
		if r, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(r, rest)
		}
		if cur == filepath.Dir(cur) {
			return path
		}
		rest = filepath.Join(filepath.Base(cur), rest)
	}
}

// Layout is what the engine keeps at the top of her folder. Anything else there was written by her
// shell, which may have read outside content (I23): reading it is reading outside content.
var Layout = []string{home.Marker, "config.json", "mcp.json", "connectors.json", ".gitignore", ".claude", ".git",
	"journal", "registry", "settings", "memory", "inbox"}

// places are the paths whose reading is reading outside content: memory/outside/ when it holds
// anything, each day of your journal with an entry of a marked run, and what her shell wrote in her
// folder, out of her layout.
func places(p home.Paths) ([]string, error) {
	var out []string
	top, err := os.ReadDir(p.Home)
	if err != nil {
		return nil, err
	}
	for _, e := range top {
		if !slices.Contains(Layout, e.Name()) {
			out = append(out, resolve(filepath.Join(p.Home, e.Name())))
		}
	}
	dir := filepath.Join(p.Home, OutsideDir)
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		out = append(out, resolve(dir))
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	files, err := journal.MarkedFiles(journal.OpenYours(p).Dir())
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		out = append(out, resolve(f))
	}
	return out, nil
}

func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// ServerTool splits a call of a server's tool, other than the engine's own servers, into its
// server and its tool.
func ServerTool(name string) (server, tool string, ok bool) {
	rest, ok := strings.CutPrefix(name, "mcp__")
	if !ok {
		return "", "", false
	}
	server, tool, ok = strings.Cut(rest, "__")
	if !ok || tool == "" || slices.Contains(engineServers, server) {
		return "", "", false
	}
	return server, tool, true
}

// Reads says whether the call reads outside content: a file tool on a place that holds some
// (whether it reads it or lists it), a server's tool other than the engine's unless the call names
// one of the person's own resources on that server (read "you", § 3.2), the desk, a web run started
// on the person's words, the web, a shell.
// Writing a file reads nothing; editing one shows what it held.
func Reads(p home.Paths, c Call) (bool, error) {
	if c.Tool == "WebFetch" || c.Tool == "WebSearch" || c.Tool == "Bash" {
		return true, nil
	}
	if c.Tool == DeskTool {
		// What the desk run saw on the screen comes back to her (§ 3.10).
		return true, nil
	}
	if c.Tool == CommandTool {
		// A command the person said reaches the network prints outside content; one that cannot
		// be read counts as one that does (#24).
		cmd, err := namedCommand(p, c)
		return err != nil || cmd.Network, nil
	}
	if c.Tool == ReadTool {
		// A web run starts now, on the person's words or on hers, and its text comes back to her
		// (#5, #13).
		return true, nil
	}
	if rest, ok := strings.CutPrefix(c.Tool, "mcp__"); ok {
		server, _, _ := strings.Cut(rest, "__")
		if slices.Contains(engineServers, server) {
			return false, nil
		}
		mine, err := namesTheirs(p.Home, server, c)
		return !mine, err
	}
	if c.Tool == "Write" {
		return false, nil
	}
	t := c.target(p)
	if t == "" {
		return false, nil
	}
	// A file outside her folder is the person's, or another program's: outside content.
	if !within(t, resolve(p.Home)) {
		return true, nil
	}
	ps, err := places(p)
	if err != nil {
		return true, err
	}
	for _, place := range ps {
		if within(t, place) || within(place, t) {
			return true, nil
		}
	}
	return false, nil
}

// namedCommand is the person's command a call of run_command names.
func namedCommand(p home.Paths, c Call) (command.Command, error) {
	cs, err := command.Load(p.Home)
	if err != nil {
		return command.Command{}, err
	}
	cmd, ok := cs[c.str("name")]
	if !ok {
		return command.Command{}, errors.New("no such command")
	}
	return cmd, nil
}

// namesTheirs says whether a call of a server's tool names one of the person's own resources on
// that server: one of its arguments' values, at any depth, is the id of a resource read "you". Such
// a call reads what only they write: it does not mark her (§ 3.2), as a use did not.
func namesTheirs(homeDir, server string, c Call) (bool, error) {
	rs, err := resources.Load(homeDir)
	if err != nil {
		return false, err
	}
	var args any
	if len(c.Input) > 0 && json.Unmarshal(c.Input, &args) != nil {
		return false, nil
	}
	for _, r := range rs {
		if r.Server == server && r.Read == resources.ReadYou && names(args, r.ID) {
			return true, nil
		}
	}
	return false, nil
}

// names says whether one of v's values, at any depth, is id.
func names(v any, id string) bool {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x) == id
	case []any:
		for _, e := range x {
			if names(e, id) {
				return true
			}
		}
	case map[string]any:
		for _, e := range x {
			if names(e, id) {
				return true
			}
		}
	}
	return false
}

// FileRefused says why her run may not make a call of a file tool outside her folder, or "" when
// it may: only reading, searching or listing the folders of `files` (docs/architecture.md § 3.2).
// Target is the file or folder a built-in tool's call names, resolved; "" for any other call.
func (c Call) Target(p home.Paths) string { return c.target(p) }

func FileRefused(p home.Paths, c Call, folders, writes []string) string {
	t := c.target(p)
	if t == "" || within(t, resolve(p.Home)) {
		return ""
	}
	if c.Tool == "Read" || c.Tool == "Grep" || c.Tool == "Glob" {
		for _, f := range folders {
			if within(t, f) {
				return ""
			}
		}
		return "The engine refuses: outside your folder you read only the folders the person gave you, and " +
			t + " is not in one. Tell them, if it matters, which folder you need: you can propose it (kind: access)."
	}
	// Outside her folder she writes the folders given for writing, each change kept to be taken
	// back (#23, I25).
	if InAny(t, writes) {
		return ""
	}
	return "The engine refuses: outside your folder you write only in the folders the person gave you for writing, and " +
		t + " is not in one. If they want you to work there, propose it (kind: access, with \"write\": true)."
}

// InAny says whether path is in one of the folders.
func InAny(path string, folders []string) bool {
	for _, f := range folders {
		if within(path, f) {
			return true
		}
	}
	return false
}

// Refused says why a marked run may not make the call, or "" when it may. writes are the folders
// given for writing: a marked run writes them too, every change kept to be taken back (I8, #23).
func Refused(p home.Paths, c Call, writes []string) string {
	const why = "This conversation read outside content: until it ends, after tonight's dream, "
	switch c.Tool {
	case "Edit", "MultiEdit", "Write", "NotebookEdit":
		t := c.target(p)
		if t != "" && !within(t, resolve(p.Home)) && InAny(t, writes) {
			return ""
		}
		if t == "" || !within(t, resolve(filepath.Join(p.Home, OutsideDir))) {
			return why + "of your folder you write only in " + OutsideDir + "/. Write there what you want to remember. " +
				"What you read from outside reaches the person's notes only through their own words: " +
				"if they want it there, they say it in a new thread, which starts clean."
		}
	case "mcp__assistant__start_agent":
		// An agent gets the person's words, never words of hers written after outside content (§ 3.6).
		var q struct {
			Instruction string `json:"instruction"`
		}
		if json.Unmarshal(c.Input, &q) != nil || strings.TrimSpace(q.Instruction) != "" {
			return why + "an agent gets nothing of yours: call start_agent with the project alone, and the engine writes " +
				"the instruction from the person's own messages and your notes about them. If they do not say what to do, ask them to say it."
		}
	case CommandTool:
		// A command that reaches the network takes no argument of a run that read outside
		// content: the argument would be a way out (#24).
		cmd, err := namedCommand(p, c)
		var q struct {
			Args map[string]string `json:"args"`
		}
		if err != nil || json.Unmarshal(c.Input, &q) != nil || cmd.Network && len(q.Args) > 0 {
			return why + "a command that reaches the network runs without arguments: what you pass it could carry " +
				"what you read out. Run it without arguments if it takes none, or ask the person to ask again in a new thread, which starts clean."
		}
	case ReadTool:
		// A web run gets the person's words, never words of hers written after outside content (§ 3.3).
		var q struct {
			Brief   string   `json:"brief"`
			Targets []string `json:"targets"`
		}
		if json.Unmarshal(c.Input, &q) != nil || strings.TrimSpace(q.Brief) != "" || len(q.Targets) > 0 {
			return why + "a web run gets nothing of yours: call read with the skill alone, and the engine writes the brief " +
				"from the person's own messages and your notes about them. If they do not say what to search, ask them to name it."
		}
	}
	return ""
}

// Hook is the command Claude Code runs before each call of the operator's run in a thread: it
// marks the session at its first read of outside content, and narrows what it may do after.
func Hook(p home.Paths, thread, session, turn string) (string, error) {
	if !door.ValidThread(thread) || !sessionRE.MatchString(session) || !undo.ValidTurn(turn) {
		return "", errors.New("a hook names a thread, a session and a turn")
	}
	h, err := engine(p)
	return h + " operator " + thread + " " + session + " " + turn, err
}

// AfterHook is the command run after each call of her file tools and her shell in a session: it
// records what the call changed in the folders given for writing, to be taken back (#22).
func AfterHook(p home.Paths, thread, session, turn string) (string, error) {
	if !door.ValidThread(thread) || !sessionRE.MatchString(session) || !undo.ValidTurn(turn) {
		return "", errors.New("a hook names a thread, a session and a turn")
	}
	h, err := engine(p)
	return strings.Replace(h, " hook-mark ", " hook-after ", 1) + " " + thread + " " + session + " " + turn, err
}

// CleanHook is the command run before each call of a run that must stay clean: the dream, the
// digest. It refuses every call that would read outside content.
func CleanHook(p home.Paths) (string, error) {
	h, err := engine(p)
	return h + " clean", err
}

var sessionRE = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// ValidSession says whether id can be a session's id in a hook.
func ValidSession(id string) bool { return sessionRE.MatchString(id) }

func engine(p home.Paths) (string, error) {
	for _, s := range []string{p.Engine, p.Home} {
		if s == "" || strings.ContainsAny(s, "'\n") {
			return "", fmt.Errorf("%q cannot be given to a hook", s)
		}
	}
	return "'" + p.Engine + "' hook-mark '" + p.Home + "'", nil
}
