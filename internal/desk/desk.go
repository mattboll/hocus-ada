// Package desk holds the person's desktop in her run (docs/architecture.md § 3.10, #25): the
// desktop server config.json names, and the tools of it she calls herself, on any message of the
// person's, at any mark. The desktop holds what they could send or pay: each action in an
// application the person marked waits for their answer there. What she sees on the screen is
// outside content: each call of the desktop marks her conversation.
//
// It also keeps, for the turn it starts, the person's message as they wrote it: the brief of a
// web run or an agent she starts once marked is written from it (§ 3.3, § 3.6).
package desk

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/mcp"
	"github.com/mattboll/hocus-ada/internal/tools"
)

// Dir is where the engine keeps, in its state, the person's message that started each thread's
// turn: no run writes it.
const Dir = "desk"

// Ask is the person's message that started a thread's turn, as they wrote it.
type Ask struct {
	When time.Time `json:"when"`
	Text string    `json:"text"`
}

func askFile(p home.Paths, threadName string) (string, error) {
	if !door.ValidThread(threadName) {
		return "", errors.New("bad thread name")
	}
	return filepath.Join(p.State, Dir, threadName+".json"), nil
}

// SetAsk keeps the person's message that starts the thread's turn, for the brief of a web run or
// an agent of that turn (§ 3.3, § 3.6).
func SetAsk(p home.Paths, threadName string, a Ask) error {
	path, err := askFile(p, threadName)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(a)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path+".tmp", b, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

// ClearAsk forgets it when the turn ends: a turn not started by the person's message (a click, a
// form, a designation) gives a web run nothing of theirs.
func ClearAsk(p home.Paths, threadName string) error {
	path, err := askFile(p, threadName)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// AskOf returns the person's message that started the thread's turn, if one did.
func AskOf(p home.Paths, threadName string) (Ask, bool, error) {
	var a Ask
	path, err := askFile(p, threadName)
	if err != nil {
		return a, false, err
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return a, false, nil
	}
	if err != nil {
		return a, false, err
	}
	if err := json.Unmarshal(b, &a); err != nil {
		return a, false, err
	}
	return a, strings.TrimSpace(a.Text) != "", nil
}

// ErrNoDesktop means no desktop server is set in config.json.
var ErrNoDesktop = errors.New(`no desktop server is set: propose it (kind: desktop)`)

// Rules are the permission rules the desktop adds to her run: the desktop server's allowed tools,
// and those denied by name.
func Rules(c home.Config) (allow, deny []string) {
	dt := c.Desktop
	for _, t := range dt.Tools {
		if dt.Allows(t) {
			allow = append(allow, tools.Rule(dt.Server, t))
		}
	}
	for _, t := range dt.Deny {
		deny = append(deny, tools.Rule(dt.Server, t))
	}
	return allow, deny
}

// Server returns the desktop server of mcp.json.
func Server(p home.Paths, c home.Config) (mcp.Server, error) {
	if !c.Desktop.Set() {
		return mcp.Server{}, ErrNoDesktop
	}
	servers, err := mcp.Servers(p.Home)
	if err != nil {
		return mcp.Server{}, err
	}
	s, ok := servers[c.Desktop.Server]
	if !ok {
		return mcp.Server{}, fmt.Errorf("the desktop server %s is not in mcp.json", c.Desktop.Server)
	}
	return s, nil
}
