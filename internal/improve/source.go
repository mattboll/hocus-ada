package improve

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// FetchTimeout bounds fetching the engine's code.
const FetchTimeout = 2 * time.Minute

// sourceAge is how long a copy of the default branch is read before it is fetched again; a copy
// of a version is kept as long as that version is installed.
const sourceAge = 24 * time.Hour

var released = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

// Source is the engine's code as improving reads it: a folder, and what it holds.
type Source struct {
	Dir string // "" when the code could not be fetched
	Ref string // the version's tag, or "the default branch"
	Why string // why it could not be fetched
}

// refOf is the tag of an installed version, or "" for a build that is not a release: the default
// branch.
func refOf(version string) string {
	if released.MatchString(version) {
		return "v" + version
	}
	return ""
}

// fetchSource puts the engine's public code, at the installed version, in dir: a shallow clone of
// repository, kept from one run to the next and fetched again when the version changes. Nothing
// of the person is in it, and nothing is sent: the repository is public.
func fetchSource(ctx context.Context, repository, dir, version string) Source {
	ref := refOf(version)
	src := Source{Ref: ref}
	if ref == "" {
		src.Ref = "the default branch"
	}
	if !filepath.IsAbs(dir) || filepath.Base(dir) == string(filepath.Separator) {
		src.Why = "no folder to keep it in"
		return src
	}
	mark := filepath.Join(dir, ".git", "assistant-ref")
	if b, err := os.ReadFile(mark); err == nil && strings.TrimSpace(string(b)) == repository+" "+ref {
		if info, err := os.Stat(mark); err == nil && (ref != "" || time.Since(info.ModTime()) < sourceAge) {
			src.Dir = dir
			return src
		}
	}
	if _, err := exec.LookPath("git"); err != nil {
		src.Why = "git is not installed"
		return src
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		src.Why = err.Error()
		return src
	}
	// Cloned beside, then put in place: a fetch that fails leaves the last copy readable.
	tmp, err := os.MkdirTemp(filepath.Dir(dir), ".source-")
	if err != nil {
		src.Why = err.Error()
		return src
	}
	defer os.RemoveAll(tmp)
	ctx, cancel := context.WithTimeout(ctx, FetchTimeout)
	defer cancel()
	args := []string{"-c", "core.hooksPath=/dev/null", "-c", "advice.detachedHead=false", "clone", "--quiet", "--depth", "1", "--no-tags"}
	if ref != "" {
		args = append(args, "--branch", ref)
	}
	clone := filepath.Join(tmp, "clone")
	cmd := exec.CommandContext(ctx, "git", append(args, "--", repository, clone)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		src.Why = lastLine(string(out), err)
		if old, err := os.Stat(filepath.Join(dir, ".git")); err == nil && old.IsDir() && ref == "" {
			src.Dir = dir // the default branch, as last fetched
		}
		return src
	}
	if err := os.WriteFile(filepath.Join(clone, ".git", "assistant-ref"), []byte(repository+" "+ref+"\n"), 0o600); err != nil {
		src.Why = err.Error()
		return src
	}
	if err := os.RemoveAll(dir); err != nil {
		src.Why = err.Error()
		return src
	}
	if err := os.Rename(clone, dir); err != nil {
		src.Why = err.Error()
		return src
	}
	src.Dir, src.Why = dir, ""
	return src
}

func lastLine(out string, err error) string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if l := strings.TrimSpace(lines[len(lines)-1]); l != "" {
		if len(l) > 200 {
			l = l[:200]
		}
		return l
	}
	return err.Error()
}

// view is what improving is told about the engine's code.
func (s Source) view(repository string) string {
	if s.Dir == "" {
		return fmt.Sprintf("Its code is public, at %s, but could not be fetched this time (%s): say so, and rest on its packages, your prompts and what you can read on the web.", repository, s.Why)
	}
	return fmt.Sprintf("Its code (%s of %s) is in the folder you work in, %s: read it with Read, Grep and Glob, the files the axes name first. "+
		"It is the code you run on; do not look for it on the web.", s.Ref, repository, s.Dir)
}
