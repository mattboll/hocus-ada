package slack

import (
	"bufio"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Manifest is the Slack app's template: its name, rights and events.
//
//go:embed manifest.json
var Manifest string

// Setup connects the door once: it shows the app's template, asks for the two tokens, checks
// them, finds the person, joins the general channel and writes them a first message. The tokens
// are kept in the configuration folder, mode 0600.
func Setup(dir, api string, in io.Reader, out io.Writer) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	os.Chmod(dir, 0o700)
	fmt.Fprintln(out, "1. At https://api.slack.com/apps, create an app \"from a manifest\" in your workspace, with this one:")
	fmt.Fprintln(out)
	fmt.Fprintln(out, Manifest)
	fmt.Fprintln(out, "2. Install it in your workspace; in Basic Information, create an App-Level Token with connections:write.")
	r := bufio.NewReader(in)
	bot := secretLine(r, in, out, "Bot User OAuth Token (xoxb-…): ")
	app := secretLine(r, in, out, "App-Level Token (xapp-…): ")
	client := &http.Client{Timeout: 60 * time.Second}
	me, err := call(client, api, bot, "auth.test", nil)
	if err == nil {
		_, err = call(client, api, app, "apps.connections.open", nil)
	}
	var users, channels map[string]any
	if err == nil {
		users, err = call(client, api, bot, "users.list", map[string]any{"limit": 1000})
	}
	if err == nil {
		channels, err = call(client, api, bot, "conversations.list", map[string]any{"types": "public_channel", "limit": 1000})
	}
	if err != nil {
		return fmt.Errorf("Slack refused: %w", err)
	}
	var humans []map[string]any
	for _, u := range list(users, "members") {
		if b, _ := u["is_bot"].(bool); b {
			continue
		}
		if del, _ := u["deleted"].(bool); del || str(u, "id") == "USLACKBOT" {
			continue
		}
		humans = append(humans, u)
	}
	if len(humans) == 0 {
		return fmt.Errorf("no person in this workspace")
	}
	owner := humans[0]
	if len(humans) > 1 {
		for i, u := range humans {
			fmt.Fprintf(out, "%d. %s (@%s)\n", i+1, str(u, "real_name"), str(u, "name"))
		}
		fmt.Fprint(out, "Which one are you? ")
		line, _ := r.ReadString('\n')
		n, err := strconv.Atoi(strings.TrimSpace(line))
		if err != nil || n < 1 || n > len(humans) {
			return fmt.Errorf("no such person")
		}
		owner = humans[n-1]
	}
	general := ""
	for _, c := range list(channels, "channels") {
		if g, _ := c["is_general"].(bool); g {
			general = str(c, "id")
		}
	}
	s := Secret{BotToken: bot, AppToken: app, Owner: str(owner, "id"), Team: str(me, "team_id"),
		BotUser: str(me, "user_id"), GeneralChannel: general}
	b, _ := json.MarshalIndent(s, "", "  ")
	p := filepath.Join(dir, SecretFile)
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	os.Chmod(p, 0o600)
	if general != "" {
		call(client, api, bot, "conversations.join", map[string]any{"channel": general})
		call(client, api, bot, "chat.postMessage", map[string]any{"channel": general,
			"text": "Connected: I will write to you here, one channel per thread.", "unfurl_links": false, "unfurl_media": false})
	}
	fmt.Fprintf(out, "Connected for %s.\n", str(owner, "real_name"))
	return nil
}

// secretLine reads a token without showing it when the input is a terminal.
func secretLine(r *bufio.Reader, in io.Reader, out io.Writer, prompt string) string {
	fmt.Fprint(out, prompt)
	if f, ok := in.(*os.File); ok && isTerminal(f) {
		stty := func(arg string) { c := exec.Command("stty", arg); c.Stdin = f; c.Run() }
		stty("-echo")
		defer func() { stty("echo"); fmt.Fprintln(out) }()
	}
	line, _ := r.ReadString('\n')
	return strings.TrimSpace(line)
}

func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}
