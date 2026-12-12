package home

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// secrets are the places, under the person's home, where credentials and other programs' keys are
// kept: no folder she reads is, holds or lies in one of them.
var secrets = []string{
	".claude", ".claude.json", ".ssh", ".gnupg", ".aws", ".netrc", ".git-credentials", ".password-store",
	".pki", ".docker", ".kube", ".mozilla", ".local/share/keyrings",
	".config/google-chrome", ".config/chromium", ".config/BraveSoftware", ".config/gh", ".config/glab-cli",
}

// Folders are the folders of `files` she may read (§ 3.2, step 5 of #80), ~ expanded and links
// resolved. A folder that does not exist is left out; one that is refused (Folder) is left out
// alone, and said in the error.
func (c Config) Folders(p Paths) ([]string, error) {
	var out []string
	var errs []error
	for _, f := range c.Files {
		real, err := p.Folder(f)
		switch {
		case errors.Is(err, os.ErrNotExist):
		case err != nil:
			errs = append(errs, fmt.Errorf("files: %w", err))
		default:
			out = append(out, real)
		}
	}
	return out, errors.Join(errs...)
}

// Folder is a folder the person gives her to read, ~ expanded and links resolved. It is refused
// when it is, holds or lies in her folder, the engine's data, state or doors' configuration, or a
// place where credentials are kept; an error wrapping os.ErrNotExist says it is not there.
func (p Paths) Folder(f string) (string, error) {
	user, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir, err := folder(f, user)
	if err != nil {
		return "", err
	}
	never := []string{p.Home, p.DoorConfig, filepath.Dir(p.State), filepath.Dir(filepath.Dir(p.Outside))}
	for _, s := range secrets {
		never = append(never, filepath.Join(user, s))
	}
	refused := func(d string) error {
		for _, n := range never {
			if n = resolved(n); Within(d, n) || Within(n, d) {
				return fmt.Errorf("%s: it is, holds or lies in %s, which she never reads", f, n)
			}
		}
		return nil
	}
	if err := refused(dir); err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(dir)
	if errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("%s: %w", f, os.ErrNotExist)
	}
	if err != nil {
		return "", fmt.Errorf("%s: %w", f, err)
	}
	if err := refused(real); err != nil {
		return "", err
	}
	if info, err := os.Stat(real); err != nil || !info.IsDir() {
		return "", fmt.Errorf("%s is not a folder", f)
	}
	return real, nil
}

// folder is a `files` entry as a clean absolute path, ~ expanded.
func folder(f, user string) (string, error) {
	if rest, ok := strings.CutPrefix(f, "~/"); ok {
		f = filepath.Join(user, rest)
	}
	if !filepath.IsAbs(f) {
		return "", fmt.Errorf("files: %q is not an absolute folder (/… or ~/…)", f)
	}
	return filepath.Clean(f), nil
}

// resolved follows the links of path when it exists.
func resolved(path string) string {
	if r, err := filepath.EvalSymlinks(path); err == nil {
		return r
	}
	return filepath.Clean(path)
}

// Within says whether path is dir or lies in it.
func Within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
