// Package rclone deposits a file in a folder of the person's drive through their rclone (#64):
// the engine runs it itself, with arguments, no shell, and no model. It never reads rclone's
// configuration: it lists the remotes' names, copies a file, and reads back what is there.
package rclone

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"os/exec"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// Bin is the rclone the engine runs: the person's, found in PATH.
var Bin = "rclone"

var remoteRE = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,63}$`)

// Target is a folder on a remote: remote:folder.
type Target struct{ Remote, Folder string }

// ParseTarget reads remote:folder, the folder a clean relative path (empty is the remote's root).
func ParseTarget(s string) (Target, error) {
	remote, folder, ok := strings.Cut(s, ":")
	if !ok || !remoteRE.MatchString(remote) {
		return Target{}, fmt.Errorf("%q is not remote:folder", s)
	}
	if err := CheckFolder(folder); err != nil {
		return Target{}, err
	}
	return Target{Remote: remote, Folder: folder}, nil
}

// CheckFolder refuses a folder that is not a clean relative path of plain names.
func CheckFolder(folder string) error {
	if folder == "" {
		return nil
	}
	if strings.HasPrefix(folder, "/") || path.Clean(folder) != folder || len(folder) > 500 {
		return fmt.Errorf("%q is not a clean folder path", folder)
	}
	for _, part := range strings.Split(folder, "/") {
		if err := CheckName(part); err != nil {
			return err
		}
	}
	return nil
}

// CheckName refuses a file or folder name that is not one plain name.
func CheckName(n string) error {
	if n == "" || n == "." || n == ".." || strings.HasPrefix(n, "-") || len(n) > 200 ||
		strings.ContainsAny(n, "/\\:*?\"<>|") || strings.IndexFunc(n, unicode.IsControl) >= 0 {
		return fmt.Errorf("%q is not a plain name", n)
	}
	return nil
}

// String is the target as rclone reads it.
func (t Target) String() string { return t.Remote + ":" + t.Folder }

// In is the target's subfolder sub.
func (t Target) In(sub string) Target {
	if sub == "" {
		return t
	}
	if t.Folder == "" {
		return Target{t.Remote, sub}
	}
	return Target{t.Remote, t.Folder + "/" + sub}
}

// File is the target's file name, as rclone reads it.
func (t Target) File(name string) string {
	if t.Folder == "" {
		return t.Remote + ":" + name
	}
	return t.Remote + ":" + t.Folder + "/" + name
}

// Remotes are the names of the person's rclone remotes.
func Remotes(ctx context.Context) ([]string, error) {
	out, err := runRclone(ctx, time.Minute, "listremotes")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, l := range strings.Split(string(out), "\n") {
		if n := strings.TrimSuffix(strings.TrimSpace(l), ":"); n != "" {
			names = append(names, n)
		}
	}
	return names, nil
}

// Entry is a file in a folder of a remote, as rclone lists it.
type Entry struct {
	Name   string            `json:"Name"`
	Size   int64             `json:"Size"`
	IsDir  bool              `json:"IsDir"`
	Hashes map[string]string `json:"Hashes"`
}

// List lists the files of the target's folder, with their hashes; a folder not there is empty.
func List(ctx context.Context, t Target) (map[string]Entry, error) {
	out, err := runRclone(ctx, 2*time.Minute, "lsjson", "--hash", "--files-only", "--max-depth", "1", "--", t.String())
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 3 { // directory not found
		return map[string]Entry{}, nil
	}
	if err != nil {
		return nil, err
	}
	var es []Entry
	if err := json.Unmarshal(out, &es); err != nil {
		return nil, fmt.Errorf("rclone lsjson: %w", err)
	}
	m := map[string]Entry{}
	for _, e := range es {
		if !e.IsDir {
			m[e.Name] = e
		}
	}
	return m, nil
}

// Copy copies the local file to name in the target's folder: the time it may take grows with
// its size.
func Copy(ctx context.Context, file string, size int64, t Target, name string) error {
	limit := 2*time.Minute + time.Duration(size/(10<<20))*time.Minute
	_, err := runRclone(ctx, limit, "copyto", "--", file, t.File(name))
	return err
}

// Same says whether the entry holds exactly the local file: a hash both have, else (a remote
// without hashes) its size; how says which.
func Same(e Entry, file string) (same bool, how string, err error) {
	for _, kind := range []string{"sha256", "sha1", "md5"} {
		want := strings.ToLower(e.Hashes[kind])
		if want == "" {
			continue
		}
		got, err := sum(file, kind)
		if err != nil {
			return false, "", err
		}
		return got == want, kind, nil
	}
	info, err := os.Stat(file)
	if err != nil {
		return false, "", err
	}
	return info.Size() == e.Size, "size", nil
}

func sum(file, kind string) (string, error) {
	var h hash.Hash
	switch kind {
	case "sha256":
		h = sha256.New()
	case "sha1":
		h = sha1.New()
	default:
		h = md5.New()
	}
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// runRclone runs rclone with args, its output; its error is rclone's last line, without the
// file's content or configuration.
func runRclone(ctx context.Context, limit time.Duration, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, Bin, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if ctx.Err() == context.DeadlineExceeded {
		return nil, fmt.Errorf("rclone %s took longer than %s", args[0], limit)
	}
	if err != nil {
		lines := strings.Split(strings.TrimSpace(stderr.String()), "\n")
		last := lines[len(lines)-1]
		if len(last) > 300 {
			last = last[:300]
		}
		return nil, &Error{Args: args[0], Line: last, Err: err}
	}
	return out, nil
}

// Error is rclone's failure: its command and the last line it said.
type Error struct {
	Args, Line string
	Err        error
}

func (e *Error) Error() string {
	if e.Line == "" {
		return "rclone " + e.Args + ": " + e.Err.Error()
	}
	return "rclone " + e.Args + ": " + e.Line
}

func (e *Error) Unwrap() error { return e.Err }
