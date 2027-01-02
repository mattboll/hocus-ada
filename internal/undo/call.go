package undo

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

// Call is a tool call as Claude Code gives it to a hook, on its standard input.
type Call struct {
	Tool  string          `json:"tool_name"`
	Input json.RawMessage `json:"tool_input"`
	Cwd   string          `json:"cwd"`
	ID    string          `json:"tool_use_id"` // the same before and after the call
}

// ParseCall reads a call from a hook's standard input.
func ParseCall(b []byte) (Call, error) {
	var c Call
	if err := json.Unmarshal(b, &c); err != nil || c.Tool == "" {
		return c, errors.New("the engine could not read the call")
	}
	return c, nil
}

// FileTools are the file tools that change a file: what undo keeps a copy of (docs/architecture.md
// § 5.6).
var FileTools = map[string]bool{"Edit": true, "MultiEdit": true, "Write": true, "NotebookEdit": true}

// FileMatcher matches FileTools in a hook's settings.
const FileMatcher = "Edit|MultiEdit|Write|NotebookEdit"

// Target is the file a file tool changes, absolute, links resolved; "" for another tool. A relative
// path is taken from the call's working folder, or base.
func (c Call) Target(base string) string {
	if !FileTools[c.Tool] {
		return ""
	}
	var m map[string]any
	json.Unmarshal(c.Input, &m)
	key := "file_path"
	if c.Tool == "NotebookEdit" {
		key = "notebook_path"
	}
	path, _ := m[key].(string)
	if path == "" {
		return ""
	}
	if !filepath.IsAbs(path) {
		if c.Cwd != "" {
			base = c.Cwd
		}
		path = filepath.Join(base, path)
	}
	return Resolve(filepath.Clean(path))
}

// Resolve resolves the links of path, as far as it exists.
func Resolve(path string) string {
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

// Within says whether path is dir or inside it.
func Within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

var sessionRE = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// ValidSession says whether id can be a session's id in a hook.
func ValidSession(id string) bool { return sessionRE.MatchString(id) }

// HookCommand is the command Claude Code runs around each call of her file tools in a turn:
// `assistant hook-before` or `assistant hook-after`, with her folder, the thread, the session and
// the turn the copies are kept under.
func HookCommand(engine, home, hook, thread, session, turn string) (string, error) {
	for _, s := range []string{engine, home} {
		if s == "" || strings.ContainsAny(s, "'\n") {
			return "", fmt.Errorf("%q cannot be given to a hook", s)
		}
	}
	if (hook != "hook-before" && hook != "hook-after") || !threadRE.MatchString(thread) || !ValidSession(session) || !ValidTurn(turn) {
		return "", errors.New("a hook names a thread, a session and a turn")
	}
	return "'" + engine + "' " + hook + " '" + home + "' " + thread + " " + session + " " + turn, nil
}

var threadRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
