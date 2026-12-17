// Package home finds her folder and the engine's folders that live outside it, and reads her
// configuration (docs/architecture.md § 5).
package home

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Marker is the file that says a folder is hers. It holds the folder's format and id.
const Marker = ".assistant"

// Format is the layout this engine writes. Format 1 was the Python engine's.
const Format = 2

// Paths are her folder and the engine's folders outside it. None of the outside folders is
// readable or writable by a run (I10, I14, I21).
type Paths struct {
	Home        string // her folder
	ID          string // the folder's id, from its marker
	Outside     string // the outside journal, its own git repository
	Transcripts string // the Claude Code configuration folder of reader runs
	Agents      string // the git and gh configuration of agent runs: no secret, which agents read
	Source      string // the engine's public code, fetched for improving: nothing of the person's
	State       string // the engine's state: costs, the files of a running run
	Browser     string // her browser's profile
	DoorConfig  string // the doors' tokens
	Token       string // the Claude Code token of reader runs, which have their own configuration
	Engine      string // the engine's executable
}

// Dir resolves her folder: the argument, or ~/assistant.
func Dir(arg string) (string, error) {
	if arg == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		arg = filepath.Join(h, "assistant")
	}
	return filepath.Abs(arg)
}

type marker struct {
	Format  int    `json:"format"`
	ID      string `json:"id"`
	Created string `json:"created"`
}

// ErrNotHers means the folder has no marker.
var ErrNotHers = errors.New("not an assistant's folder")

// ErrOldFormat means the folder was made by the Python engine, which this engine does not read.
var ErrOldFormat = errors.New("a folder of the previous engine (Python), which this engine does not read")

// Open reads the marker of her folder and returns its paths.
func Open(dir string) (Paths, error) {
	b, err := os.ReadFile(filepath.Join(dir, Marker))
	if errors.Is(err, os.ErrNotExist) {
		return Paths{}, fmt.Errorf("%s: %w", dir, ErrNotHers)
	}
	if err != nil {
		return Paths{}, err
	}
	var m marker
	if err := json.Unmarshal(b, &m); err != nil {
		return Paths{}, fmt.Errorf("%s: unreadable marker: %w", dir, err)
	}
	if m.Format < Format {
		return Paths{}, fmt.Errorf("%s: %w", dir, ErrOldFormat)
	}
	if m.Format > Format {
		return Paths{}, fmt.Errorf("%s: written by a newer engine (format %d)", dir, m.Format)
	}
	if !validID(m.ID) {
		return Paths{}, fmt.Errorf("%s: marker without a valid id", dir)
	}
	return For(dir, m.ID)
}

// For computes the paths of the folder dir whose id is id.
func For(dir, id string) (Paths, error) {
	user, err := os.UserHomeDir()
	if err != nil {
		return Paths{}, err
	}
	data := xdg("XDG_DATA_HOME", filepath.Join(user, ".local", "share"))
	state := xdg("XDG_STATE_HOME", filepath.Join(user, ".local", "state"))
	conf := xdg("XDG_CONFIG_HOME", filepath.Join(user, ".config"))
	engine, err := os.Executable()
	if err == nil {
		engine, err = filepath.EvalSymlinks(engine)
	}
	if err != nil {
		return Paths{}, fmt.Errorf("the engine's executable: %w", err)
	}
	return Paths{
		Home:        dir,
		ID:          id,
		Outside:     filepath.Join(data, "assistant", "outside", id),
		Transcripts: filepath.Join(data, "assistant", "transcripts", id),
		Agents:      filepath.Join(data, "assistant", "agents", id),
		Source:      filepath.Join(data, "assistant", "source", id),
		State:       filepath.Join(state, "assistant", id),
		Browser:     filepath.Join(data, "assistant", "browser"),
		DoorConfig:  filepath.Join(conf, "assistant"),
		Token:       filepath.Join(conf, "assistant", "claude-token"),
		Engine:      engine,
	}, nil
}

func xdg(name, fallback string) string {
	if v := os.Getenv(name); filepath.IsAbs(v) {
		return v
	}
	return fallback
}

func validID(id string) bool {
	if len(id) < 8 || len(id) > 64 {
		return false
	}
	for _, c := range id {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
