// Package notify is the desktop notifications door, built into the engine: a short line, and a
// button that opens the thread in a terminal (docs/conversations.md § 3). It only alerts: the
// person does not answer there.
package notify

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/say"
)

// Script is the shell script that shows the notification and, on a click, opens the thread. It
// is built from quoted words only.
func Script(p home.Paths, c home.Config, title, text, thread string) string {
	opener := []string{}
	for _, w := range c.Terminal {
		opener = append(opener, quote(w))
	}
	opener = append(opener, quote(p.Engine), "chat")
	if thread != "" {
		opener = append(opener, quote(thread))
	}
	opener = append(opener, quote(p.Home))
	return fmt.Sprintf(`r=$(notify-send -a %s -A open=%s %s %s 2>/dev/null); [ "$r" = open ] && exec %s`,
		quote(title), quote(say.Say(c.Lang(), "open")), quote(title), quote(text), strings.Join(opener, " "))
}

// Notify shows a notification, or writes a line to fallback when the desktop has none.
func Notify(p home.Paths, c home.Config, title, text, thread string, fallback io.Writer) error {
	if _, err := exec.LookPath("notify-send"); err != nil || os.Getenv("ASSISTANT_NO_NOTIFY") != "" {
		_, err := fmt.Fprintf(fallback, "[%s] %s\n", title, text)
		return err
	}
	cmd := exec.Command("sh", "-c", Script(p, c, title, text, thread))
	return cmd.Start() // it waits for the click on its own
}

func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
