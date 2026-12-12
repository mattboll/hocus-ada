package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// SystemEntry and SystemBin are where the package puts the window's launcher and its program.
var (
	SystemEntry = "/usr/share/applications/assistant-desktop.desktop"
	SystemBin   = "/usr/bin"
)

// Setup puts the window among the person's applications and starts it at their login: a
// launcher, an autostart entry and the icon, in their own folders. exe is the program's path.
// It asks for nothing: no account, no token.
// A window installed by the package needs no entry of the person's own: the package's launcher and
// autostart entry already start this program (packaging/).
func Setup(exe string, icon []byte) error {
	if b, err := os.ReadFile(SystemEntry); err == nil && filepath.Dir(exe) == SystemBin &&
		string(b) == Entry(filepath.Base(exe), "assistant-desktop") {
		return nil
	}
	data := os.Getenv("XDG_DATA_HOME")
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	if data == "" {
		data = filepath.Join(home, ".local", "share")
	}
	config, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	iconPath := filepath.Join(data, "icons", "hicolor", "scalable", "apps", "assistant-desktop.svg")
	entry := Entry(exe, iconPath)
	for path, content := range map[string][]byte{
		iconPath: icon,
		filepath.Join(data, "applications", "assistant-desktop.desktop"): []byte(entry),
		filepath.Join(config, "autostart", "assistant-desktop.desktop"):  []byte(entry),
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, content, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// Entry is the window's desktop entry, for the launcher and for the autostart: the package's, with
// the program and the icon by name (packaging/), and Setup's, with their paths.
func Entry(exe, icon string) string {
	return fmt.Sprintf("[Desktop Entry]\nType=Application\nName=Assistant\nComment=Your assistant's threads\nExec=%s\nIcon=%s\nTerminal=false\nCategories=Office;Chat;\n",
		quoteExec(exe), icon)
}

// quoteExec quotes a path for a desktop entry's Exec key.
func quoteExec(p string) string {
	if !strings.ContainsAny(p, " \t\"'\\$`") {
		return p
	}
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "\\`", "$", `\$`)
	return `"` + r.Replace(p) + `"`
}
