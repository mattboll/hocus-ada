package deposit

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/mattboll/hocus-ada/internal/rclone"
	"github.com/mattboll/hocus-ada/internal/resources"
	"github.com/mattboll/hocus-ada/internal/say"
)

// Limits of an archive unpacked before its deposit.
const (
	MaxUnzipFiles = 500
	MaxUnzipBytes = 2 << 30
)

// item is a file to put in a folder of the drive: its local path, its name there, and its
// subfolder under the deposit's.
type item struct{ file, name, sub string }

// viaRclone deposits with the person's rclone (#64): each file copied, then read back; deposited
// means the drive holds exactly it. A name taken by another content gets a suffix; the same
// content already there is not copied again. No run, no model.
func (d *Deposits) viaRclone(ctx context.Context, rec Record, res resources.Resource) error {
	t, err := rclone.ParseTarget(res.Rclone)
	if err != nil {
		return d.failed(rec, err)
	}
	t = t.In(rec.Folder)
	items := []item{{file: rec.File, name: rec.Name}}
	if res.Unzip && isZip(rec.File) {
		dir, err := os.MkdirTemp(d.Paths.State, "unzip-")
		if err != nil {
			return d.failed(rec, err)
		}
		defer os.RemoveAll(dir)
		if items, err = unzip(rec.File, dir, plain(strings.TrimSuffix(rec.Name, filepath.Ext(rec.Name)))); err != nil {
			return d.failed(rec, err)
		}
	}
	lang := d.Config.Lang()
	var renamed []string
	for _, it := range items {
		as, err := put(ctx, it.file, t.In(it.sub), it.name)
		if err != nil {
			return d.failed(rec, err)
		}
		if as != it.name {
			renamed = append(renamed, say.Say(lang, "deposit_renamed", it.name, as))
		}
	}
	line := say.Say(lang, "deposit_done_rclone", rec.Name, t.String())
	if len(items) > 1 || items[0].file != rec.File {
		line = say.Say(lang, "deposit_done_unzip", len(items), rec.Name, t.String())
	}
	if len(renamed) > 0 {
		line += " " + strings.Join(renamed, " ")
	}
	return d.done(rec, line)
}

// put copies file to name in the target's folder and checks it is there, whole; it returns the
// name it has there.
func put(ctx context.Context, file string, t rclone.Target, name string) (string, error) {
	there, err := rclone.List(ctx, t)
	if err != nil {
		return "", err
	}
	stem, ext := strings.TrimSuffix(name, filepath.Ext(name)), filepath.Ext(name)
	as := name
	for n := 2; ; n++ {
		e, taken := there[as]
		if !taken {
			break
		}
		if same, _, err := rclone.Same(e, file); err != nil {
			return "", err
		} else if same {
			return as, nil // already there, as it is: not twice
		}
		if n > 100 {
			return "", fmt.Errorf("%s: too many files of that name", name)
		}
		as = fmt.Sprintf("%s (%d)%s", stem, n, ext)
	}
	info, err := os.Stat(file)
	if err != nil {
		return "", err
	}
	if err := rclone.Copy(ctx, file, info.Size(), t, as); err != nil {
		return "", err
	}
	now, err := rclone.List(ctx, t)
	if err != nil {
		return "", fmt.Errorf("copied, but not read back: %w", err)
	}
	e, ok := now[as]
	if !ok {
		return "", fmt.Errorf("copied, but %s is not in %s", as, t)
	}
	if same, how, err := rclone.Same(e, file); err != nil || !same {
		return "", errors.Join(err, fmt.Errorf("the drive's %s differs from the file's (%s)", as, how))
	}
	return as, nil
}

func isZip(file string) bool { return strings.EqualFold(filepath.Ext(file), ".zip") }

// unzip extracts the archive in dir, each file under a folder named sub, its folders and names
// made plain: no path out of it, no link, at most MaxUnzipFiles files and MaxUnzipBytes.
func unzip(archive, dir, sub string) ([]item, error) {
	z, err := zip.OpenReader(archive)
	if err != nil {
		return nil, fmt.Errorf("the archive does not open: %w", err)
	}
	defer z.Close()
	var out []item
	var total int64
	seen := map[string]bool{}
	for _, f := range z.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if !f.Mode().IsRegular() {
			return nil, fmt.Errorf("the archive holds %s, which is not a plain file", plain(path.Base(f.Name)))
		}
		name := path.Clean(strings.ReplaceAll(f.Name, "\\", "/"))
		if path.IsAbs(name) || name == ".." || strings.HasPrefix(name, "../") {
			return nil, errors.New("the archive holds a path out of its folder")
		}
		parts := strings.Split(name, "/")
		if parts[0] == "__MACOSX" || parts[len(parts)-1] == ".DS_Store" {
			continue
		}
		for i := range parts {
			parts[i] = plain(parts[i])
		}
		rel := strings.Join(parts, "/")
		if seen[rel] {
			return nil, fmt.Errorf("the archive holds %s twice", rel)
		}
		seen[rel] = true
		if len(out) >= MaxUnzipFiles {
			return nil, fmt.Errorf("the archive holds more than %d files", MaxUnzipFiles)
		}
		dst := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return nil, err
		}
		n, err := extract(f, dst, MaxUnzipBytes-total)
		if err != nil {
			return nil, err
		}
		total += n
		folder := path.Join(append([]string{sub}, parts[:len(parts)-1]...)...)
		out = append(out, item{file: dst, name: parts[len(parts)-1], sub: folder})
	}
	if len(out) == 0 {
		return nil, errors.New("the archive holds no file")
	}
	return out, nil
}

// extract writes one file of the archive, refusing more than left bytes.
func extract(f *zip.File, dst string, left int64) (int64, error) {
	r, err := f.Open()
	if err != nil {
		return 0, err
	}
	defer r.Close()
	w, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(w, io.LimitReader(r, left+1))
	if cerr := w.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > left {
		err = fmt.Errorf("the archive holds more than %d GB once unpacked", MaxUnzipBytes>>30)
	}
	return n, err
}

// plain is a name made of letters, digits, space, '-', '_' and '.', at most 100 characters, not
// starting with '.' or '-'.
func plain(name string) string {
	s := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("-_ .", r) {
			return r
		}
		return '_'
	}, name)
	if rs := []rune(s); len(rs) > 100 {
		s = string(rs[:100])
	}
	s = strings.TrimLeft(strings.TrimSpace(s), ".-")
	if s == "" {
		return "file"
	}
	return s
}
