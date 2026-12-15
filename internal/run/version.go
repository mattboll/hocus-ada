package run

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"time"
)

// MinClaude is the oldest Claude Code version whose guarantees the project has tested
// (docs/security.md § 9). No run starts on an older one. Raise it, in the same change, whenever
// an advisory touches what the runs rely on (the sandbox, the permissions, the hooks).
const MinClaude = "2.1.322"

// VersionTimeout bounds `claude --version`.
const VersionTimeout = 10 * time.Second

// TooOldError says that the installed Claude Code is older than MinClaude.
type TooOldError struct {
	Have, Min string
}

func (e *TooOldError) Error() string {
	return fmt.Sprintf("Claude Code %s is older than %s, the oldest version tested: run `claude update`", e.Have, e.Min)
}

var versionRe = regexp.MustCompile(`\b(\d+)\.(\d+)\.(\d+)\b`)

// checked remembers a path's version check, as long as it leads to the same file, unchanged.
type checked struct {
	real string // the file the path leads to
	mod  time.Time
	size int64
	err  error
}

var versions = struct {
	sync.Mutex
	seen map[string]checked
}{seen: map[string]checked{}}

// claude returns the Claude Code to start, after checking its version: the executable is
// asked once, then again whenever it changes (an update replaces it). A version that cannot be
// read refuses the run, as an old one does.
func (r *Runner) claude(ctx context.Context) (string, error) {
	name := r.Claude
	if name == "" {
		name = "claude"
	}
	path, err := exec.LookPath(name)
	if err != nil {
		return "", fmt.Errorf("Claude Code is not found: %w", err)
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	fi, err := os.Stat(real)
	if err != nil {
		return "", err
	}
	versions.Lock()
	c, ok := versions.seen[path]
	versions.Unlock()
	if ok && c.real == real && c.mod.Equal(fi.ModTime()) && c.size == fi.Size() {
		return path, c.err
	}
	ctx, cancel := context.WithTimeout(ctx, VersionTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "--version").Output()
	if err != nil {
		// Not remembered: it may be a passing failure.
		return "", fmt.Errorf("Claude Code's version could not be read: %v", err)
	}
	err = checkVersion(string(out))
	versions.Lock()
	versions.seen[path] = checked{real: real, mod: fi.ModTime(), size: fi.Size(), err: err}
	versions.Unlock()
	return path, err
}

// checkVersion checks the output of `claude --version` against MinClaude.
func checkVersion(out string) error {
	have := versionRe.FindStringSubmatch(out)
	if have == nil {
		return fmt.Errorf("Claude Code's version is unreadable: %q", out)
	}
	min := versionRe.FindStringSubmatch(MinClaude)
	for i := 1; i <= 3; i++ {
		h, _ := strconv.Atoi(have[i])
		m, _ := strconv.Atoi(min[i])
		if h != m {
			if h < m {
				return &TooOldError{Have: have[0], Min: MinClaude}
			}
			return nil
		}
	}
	return nil
}

// IsTooOld reports whether err says that Claude Code is too old, and its version.
func IsTooOld(err error) (*TooOldError, bool) {
	var e *TooOldError
	ok := errors.As(err, &e)
	return e, ok
}
