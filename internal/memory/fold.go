package memory

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// OutsideDir is where an older engine kept apart what she wrote after reading outside content,
// relative to her folder. There is one memory now: the dream folds it in (docs/architecture.md § 8).
const OutsideDir = "memory/outside"

// FoldOutside moves every note of memory/outside/ into her memory, at the same place under
// memory/: a note that is not there yet is moved as it is; one that is gets the other's text
// added at its end, under a heading that says where it came from. Then memory/outside/ is
// removed. Nothing is lost; the caller commits. It returns how many notes it folded.
func FoldOutside(home string, now time.Time) (int, error) {
	dir := filepath.Join(home, OutsideDir)
	if _, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	n := 0
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if !d.Type().IsRegular() {
			return nil // a link or anything else stays, and is removed with the folder
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		dst := filepath.Join(home, "memory", rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return err
		}
		if _, err := os.Lstat(dst); errors.Is(err, fs.ErrNotExist) {
			n++
			return os.Rename(path, dst)
		}
		text, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		old, err := os.ReadFile(dst)
		if err != nil {
			return err
		}
		merged := strings.TrimRight(string(old), "\n") + "\n\n## From " + OutsideDir + "/ (folded in on " +
			now.Format("2006-01-02") + ")\n\n" + strings.TrimSpace(string(text)) + "\n"
		if err := os.WriteFile(dst, []byte(merged), 0o600); err != nil {
			return err
		}
		n++
		return os.Remove(path)
	})
	if err != nil {
		return n, err
	}
	return n, os.RemoveAll(dir)
}
