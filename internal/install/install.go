// Package install creates her folder and the engine's folders outside it
// (docs/architecture.md § 5).
package install

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/journal"
	"github.com/mattboll/hocus-ada/internal/run"
)

// Kinds are the kinds of her notes.
var Kinds = []string{"people", "organizations", "projects", "places", "things", "topics"}

// startingFiles are the files of her memory at birth.
var startingFiles = map[string]string{
	"memory/style.md":     "# Style\n\n",
	"memory/notes/you.md": "---\ntype: you\naliases: []\n---\n# You\n\n",
	"memory/MAP.md":       "# Map\n\n",
	"memory/questions.md": "# Questions\n\n",
	"memory/reminders.md": "# Reminders\n\n",
	"memory/to-tell.md":   "# To tell\n\n",
	"memory/leads.md":     "# Leads\n\n",
	"memory/sources.md":   "# Sources\n\n",
	"memory/threads.md":   "# Threads\n\n",
}

// Folders are the folders of a new folder, files aside.
func Folders() []string {
	f := []string{"memory/skills", "memory/lists", "registry", "journal", "settings", ".claude"}
	for _, k := range Kinds {
		f = append(f, "memory/notes/"+k)
	}
	return f
}

// The rules of the operator's role, for a Claude Code started by hand in her folder: read her
// folder, write her memory; the floor denies the rest.
func folderAllow(p home.Paths) []string {
	return []string{"Read(/" + p.Home + "/**)", "Grep", "Glob", "Edit(/" + p.Home + "/memory/**)"}
}

// Result says what Install did.
type Result struct {
	Paths   home.Paths
	Created bool // false when the folder was already hers
}

// Install creates her folder in dir. A folder that is already hers is left as it is; a folder
// that is not empty and not hers is refused, and so is a folder of the previous engine.
func Install(dir string) (Result, error) {
	p, err := home.Open(dir)
	if err == nil {
		return Result{Paths: p}, nil
	}
	if !errors.Is(err, home.ErrNotHers) {
		return Result{}, err
	}
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		return Result{}, fmt.Errorf("%s is not empty and is not an assistant's folder: leaving it alone", dir)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Result{}, err
	}

	id, err := newID()
	if err != nil {
		return Result{}, err
	}
	if p, err = home.For(dir, id); err != nil {
		return Result{}, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Result{}, err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return Result{}, err
	}
	for _, f := range Folders() {
		if err := os.MkdirAll(filepath.Join(dir, f), 0o700); err != nil {
			return Result{}, err
		}
	}
	files := map[string][]byte{}
	for name, text := range startingFiles {
		files[name] = []byte(text)
	}
	conf := home.Defaults()
	conf.Language = conf.Lang()
	if files["config.json"], err = indent(conf); err != nil {
		return Result{}, err
	}
	files["mcp.json"] = []byte("{\n  \"mcpServers\": {}\n}\n")
	files["connectors.json"] = []byte("{\n  \"allowed\": []\n}\n")
	files[".gitignore"] = []byte(".state/\ninbox/\n") // the files the person sends are not kept in git
	settings, err := run.Build(p, run.SettingsSpec{Role: run.Operator, Allow: folderAllow(p)})
	if err != nil {
		return Result{}, err
	}
	if files[".claude/settings.json"], err = indent(settings); err != nil {
		return Result{}, err
	}
	for name, b := range files {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			return Result{}, err
		}
	}
	if err := run.Prepare(p); err != nil {
		return Result{}, err
	}
	if err := initRepo(p.Outside, "the outside journal"); err != nil {
		return Result{}, err
	}
	// The marker comes last: a folder cut short by an error is not taken for hers.
	m, err := indent(map[string]any{"format": home.Format, "id": id, "created": time.Now().Format(time.RFC3339)})
	if err != nil {
		return Result{}, err
	}
	if err := os.WriteFile(filepath.Join(dir, home.Marker), m, 0o600); err != nil {
		return Result{}, err
	}
	if err := initRepo(dir, "birth"); err != nil {
		return Result{}, err
	}
	return Result{Paths: p, Created: true}, nil
}

func initRepo(dir, message string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		return nil
	}
	if err := journal.Git(dir, "init", "-q"); err != nil {
		return err
	}
	if err := journal.Git(dir, "add", "-A"); err != nil {
		return err
	}
	return journal.Git(dir, "commit", "-q", "--allow-empty", "-m", message)
}

func newID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func indent(v any) ([]byte, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	return append(b, '\n'), err
}
