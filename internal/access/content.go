package access

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Holds are the patterns of a secret written in a file: private key headers and the prefixes of
// known tokens. Obvious ones only, never a guess on entropy: a key pasted in notes.txt is caught,
// one in an unknown format or encoded is not (docs/security.md).
var Holds = []string{
	`-----BEGIN ([A-Z0-9]+ )*PRIVATE KEY( BLOCK)?-----`,
	`\bgh[pousr]_[A-Za-z0-9]{36,}`, // GitHub
	`\bgithub_pat_[A-Za-z0-9_]{50,}`,
	`\bglpat-[A-Za-z0-9_-]{20,}`,      // GitLab
	`\bxox[abposr]-[A-Za-z0-9-]{10,}`, // Slack
	`\b(AKIA|ASIA)[A-Z0-9]{16}\b`,     // AWS
	`\bsk-ant-[A-Za-z0-9_-]{20,}`,     // Anthropic
	`\bAIza[0-9A-Za-z_-]{35}\b`,       // Google
	`\b[rs]k_live_[0-9A-Za-z]{20,}`,   // Stripe
}

// Ripgrep is the program that reads the contents; ContentDeadline how long one look may take,
// since her folders are looked at on each of her turns.
var (
	Ripgrep         = "rg"
	ContentDeadline = 5 * time.Second
)

// Found is what a look at contents found.
type Found struct {
	Files   map[string][]string // by folder, the files that hold a secret, by their path in it, sorted
	Missing bool                // ripgrep is not installed: no content was read
	Stopped bool                // the deadline passed: the files found until then
}

// rgArgs are ripgrep's arguments: every text file, those git ignores and the hidden ones included,
// since that is where secrets are; binaries skipped; the folders the engine skips, skipped.
func rgArgs() []string {
	args := []string{"--no-config", "--files-with-matches", "--null", "--no-ignore", "--hidden", "--no-messages"}
	for _, s := range skip {
		args = append(args, "--glob", "!"+s+"/")
	}
	for _, h := range Holds {
		args = append(args, "--regexp", h)
	}
	return append(args, "--")
}

// FindIn looks in the folders, resolved, for the files that hold a secret, in one run of ripgrep
// bounded by ContentDeadline.
func FindIn(dirs ...string) Found {
	f := Found{Files: map[string][]string{}}
	if len(dirs) == 0 {
		return f
	}
	bin, err := exec.LookPath(Ripgrep)
	if err != nil {
		f.Missing = true
		return f
	}
	ctx, cancel := context.WithTimeout(context.Background(), ContentDeadline)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, append(rgArgs(), dirs...)...)
	cmd.Stdin = nil
	var out bytes.Buffer
	cmd.Stdout = &out
	err = cmd.Run()
	if ctx.Err() != nil {
		f.Stopped = true
	}
	// ripgrep exits 1 when nothing matched, 2 when a file could not be read: what it listed holds.
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) && !f.Stopped {
		f.Missing = true
		return f
	}
	for _, p := range strings.Split(out.String(), "\x00") {
		if p == "" {
			continue
		}
		for _, d := range dirs {
			if rel, err := filepath.Rel(d, p); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
				f.Files[d] = append(f.Files[d], filepath.ToSlash(rel))
				break
			}
		}
	}
	for _, d := range dirs {
		sort.Strings(f.Files[d])
	}
	return f
}

// HoldsSecret says whether a file holds a secret, read when she is about to read it: it also covers
// a file written since the last look. Without ripgrep, or past the deadline, it says no: the cards
// say the contents were not checked.
func HoldsSecret(file string) bool {
	info, err := os.Stat(file)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	bin, err := exec.LookPath(Ripgrep)
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), ContentDeadline)
	defer cancel()
	return exec.CommandContext(ctx, bin, append(rgArgs(), file)...).Run() == nil
}
