// Package fsutil holds the few file operations the engine needs to get right once: appending to
// a file that several processes write.
package fsutil

import (
	"os"
	"path/filepath"
	"syscall"
)

// Append adds data to the file at path under an exclusive lock, so that writers from several
// processes do not interleave, and syncs it to disk. When the file is new or empty, header is
// written first.
func Append(path, header string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if info.Size() == 0 && header != "" {
		data = append([]byte(header), data...)
	}
	if _, err := f.Write(data); err != nil {
		return err
	}
	return f.Sync()
}
