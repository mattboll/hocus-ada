// Package fakerclone is a fake rclone for tests: one remote, "drive", whose folders are those of a
// temporary folder. It answers listremotes, lsjson (with md5 and sha1) and copyto.
package fakerclone

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mattboll/hocus-ada/internal/rclone"
)

const script = `#!/bin/bash
root="$FAKE_RCLONE_ROOT"
cmd="$1"; shift
args=(); for a in "$@"; do [ "$a" = "--" ] || args+=("$a"); done
case "$cmd" in
listremotes) echo "drive:" ;;
lsjson)
  target="${args[-1]}"; dir="$root/${target#drive:}"
  [ -d "$dir" ] || { echo "directory not found" >&2; exit 3; }
  first=1; printf '['
  for f in "$dir"/*; do
    [ -f "$f" ] || continue
    [ $first = 1 ] || printf ','; first=0
    n=$(basename "$f"); s=$(stat -c %s "$f")
    m=$(md5sum "$f" | cut -d' ' -f1); h=$(sha1sum "$f" | cut -d' ' -f1)
    printf '{"Name":"%s","Size":%s,"IsDir":false,"Hashes":{"md5":"%s","sha1":"%s"}}' "$n" "$s" "$m" "$h"
  done
  printf ']\n' ;;
copyto)
  [ -n "$FAKE_RCLONE_FAIL" ] && { echo "Failed to copy: $FAKE_RCLONE_FAIL" >&2; exit 1; }
  src="${args[0]}"; dst="$root/${args[1]#drive:}"
  mkdir -p "$(dirname "$dst")" && cp "$src" "$dst"
  [ -n "$FAKE_RCLONE_CORRUPT" ] && printf 'x' >> "$dst"
  echo "$dst" >> "$root/.copies" ;;
*) echo "unknown command $cmd" >&2; exit 1 ;;
esac
`

// Install puts the fake rclone in place of the person's for the test, and returns the folder that
// holds its remote's files.
func Install(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "rclone")
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(dir, "remote")
	os.MkdirAll(root, 0o700)
	t.Setenv("FAKE_RCLONE_ROOT", root)
	was := rclone.Bin
	rclone.Bin = bin
	t.Cleanup(func() { rclone.Bin = was })
	return root
}
