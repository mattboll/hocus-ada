package rights

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/mcp"
	"github.com/mattboll/hocus-ada/internal/say"
	"github.com/mattboll/hocus-ada/internal/tools"
)

// Her setup on a card (#19): a server of mcp.json, and the desktop section of config.json. She
// proposes the exact entry; the engine writes it on the person's click, like every right (I10), so
// the person never edits a file or pastes a setting for her.

const (
	mcpFile    = "mcp.json"
	configFile = "config.json"
)

// reservedServers are the engine's own servers in her run: a server of hers by one of these names
// would never be loaded.
var reservedServers = []string{"assistant", "assistant-ask"}

// shells run whatever their arguments say: a server is a program, never a shell's command line.
var shells = []string{"sh", "bash", "zsh", "dash", "fish", "ksh", "mksh", "csh", "tcsh", "env", "sudo", "doas", "su", "pkexec", "xargs"}

// interpreters run code given inline with one of inlineFlags: a server is a program or a script
// file, never code written in its arguments.
var (
	interpreters = []string{"python", "python3", "node", "nodejs", "deno", "bun", "perl", "ruby", "php", "lua", "osascript"}
	inlineFlags  = []string{"-c", "-e", "-E", "-r", "--eval", "--command", "--print", "-p"}
)

// serverEntry is a server of mcp.json as she proposes it: the command the engine starts, and its
// arguments. No environment: a token never goes through her.
type serverEntry struct {
	Command string   `json:"command"`
	Args    []string `json:"args,omitempty"`
}

func (e serverEntry) line() string {
	return strings.TrimSpace(e.Command + " " + strings.Join(e.Args, " "))
}

func strict(text string, v any) error {
	dec := json.NewDecoder(strings.NewReader(text))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func printable(s string) bool { return strings.IndexFunc(s, unicode.IsControl) < 0 }

// checkServer refuses a server she may not propose, and writes its entry as the file will hold it.
func (r *Rights) checkServer(p *Proposal) error {
	if !tools.ValidServer(p.Name) || tools.IsConnector(p.Name) || slices.Contains(reservedServers, p.Name) {
		return fmt.Errorf("%q cannot be a server's name: letters, digits, _ and -, and not one of the engine's (%s)", p.Name, strings.Join(reservedServers, ", "))
	}
	var e serverEntry
	if err := strict(p.Content, &e); err != nil {
		return fmt.Errorf(`a server is {"command": "<program>", "args": ["…"]}: %w`, err)
	}
	e.Command = strings.TrimSpace(e.Command)
	if e.Command == "" || !printable(e.Command) {
		return errors.New("a server's command is the program to start")
	}
	for _, a := range e.Args {
		if !printable(a) {
			return errors.New("an argument holds a control character")
		}
	}
	base := filepath.Base(e.Command)
	if slices.Contains(shells, base) {
		return fmt.Errorf("%s is a shell: give the server's own program, not a command line", base)
	}
	if slices.ContainsFunc(interpreters, func(i string) bool { return base == i || strings.HasPrefix(base, i+".") }) &&
		slices.ContainsFunc(e.Args, func(a string) bool { return slices.Contains(inlineFlags, a) }) {
		return fmt.Errorf("%s with code in its arguments: give the server's script or package, not code", base)
	}
	if filepath.IsAbs(e.Command) {
		info, err := os.Stat(e.Command)
		if err != nil || info.IsDir() || info.Mode()&0o111 == 0 {
			return fmt.Errorf("%s is not a program on this computer", e.Command)
		}
	} else if _, err := exec.LookPath(e.Command); err != nil {
		return fmt.Errorf("%s is not a program on this computer (not in PATH): give its full path, or ask the person to install it", e.Command)
	}
	if _, err := mcp.Servers(r.Paths.Home); err != nil {
		return err
	}
	b, _ := json.Marshal(e)
	p.Content = string(b)
	return nil
}

// afterServer is mcp.json with the server set: every other key and server kept.
func afterServer(before, name, content string) (string, error) {
	top := map[string]json.RawMessage{}
	if strings.TrimSpace(before) != "" {
		if err := json.Unmarshal([]byte(before), &top); err != nil {
			return "", fmt.Errorf("%s: %w", mcpFile, err)
		}
	}
	servers := map[string]json.RawMessage{}
	if raw, ok := top["mcpServers"]; ok {
		if err := json.Unmarshal(raw, &servers); err != nil {
			return "", fmt.Errorf("%s: mcpServers: %w", mcpFile, err)
		}
	}
	servers[name] = json.RawMessage(content)
	top["mcpServers"], _ = json.Marshal(servers)
	return indented(top), nil
}

// checkDesktop refuses a desktop section that names a server she does not have, or tools it does
// not have, and writes it as the file will hold it.
func (r *Rights) checkDesktop(p *Proposal) error {
	var d home.Desktop
	if err := strict(p.Content, &d); err != nil {
		return fmt.Errorf(`the desktop is {"server": "<a server of mcp.json>", "tools": ["…"], "deny": ["…"]}: %w`, err)
	}
	servers, err := mcp.Servers(r.Paths.Home)
	if err != nil {
		return err
	}
	if _, ok := servers[d.Server]; !ok {
		return fmt.Errorf("%q is not a server of mcp.json: propose it first (kind: server)", d.Server)
	}
	if len(d.Tools) == 0 {
		return errors.New("name the tools a desk run may use")
	}
	now, err := r.list(d.Server)
	if err != nil {
		return err
	}
	has := map[string]bool{}
	for _, t := range now {
		has[t.Name] = true
	}
	for _, t := range append(slices.Clone(d.Tools), d.Deny...) {
		if !has[t] {
			return fmt.Errorf("the server %s has no tool %s", d.Server, t)
		}
	}
	b, _ := json.Marshal(d)
	p.Name, p.Content = d.Server, string(b)
	before, err := os.ReadFile(filepath.Join(r.Paths.Home, configFile))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	after, err := afterDesktop(string(before), p.Content)
	if err != nil {
		return err
	}
	// The configuration with it must still be read, as the engine reads it.
	c := home.Defaults()
	if err := json.Unmarshal([]byte(after), &c); err != nil {
		return fmt.Errorf("%s: %w", configFile, err)
	}
	if err := c.Validate(); err != nil {
		return fmt.Errorf("%s: %w", configFile, err)
	}
	return nil
}

// afterDesktop is config.json with its desktop section set: every other key kept.
func afterDesktop(before, content string) (string, error) {
	top := map[string]json.RawMessage{}
	if strings.TrimSpace(before) != "" {
		if err := json.Unmarshal([]byte(before), &top); err != nil {
			return "", fmt.Errorf("%s: %w", configFile, err)
		}
	}
	top["desktop"] = json.RawMessage(content)
	return indented(top), nil
}

func indented(v any) string {
	b, _ := json.Marshal(v)
	var out bytes.Buffer
	json.Indent(&out, b, "", "  ")
	return out.String() + "\n"
}

// serverWords is a server's proposal in the person's words: its command, what it was, and what
// accepting it does.
func serverWords(lang string, p Proposal) string {
	var now serverEntry
	json.Unmarshal([]byte(p.Content), &now)
	fs := []field{{"name", say.Say(lang, "srv_name"), p.Name}, {"command", say.Say(lang, "srv_command"), now.line()}}
	var was []field
	old, had := mcpEntry(p.Before, p.Name)
	if had {
		was = []field{{"name", say.Say(lang, "srv_name"), p.Name}, {"command", say.Say(lang, "srv_command"), old}}
	}
	return fieldsText(lang, fs, was, had) + say.Say(lang, "srv_means") + "\n"
}

// mcpEntry is a server of mcp.json as one line, when it has it.
func mcpEntry(file, name string) (string, bool) {
	var f struct {
		MCPServers map[string]mcp.Server `json:"mcpServers"`
	}
	if json.Unmarshal([]byte(file), &f) != nil {
		return "", false
	}
	s, ok := f.MCPServers[name]
	if !ok {
		return "", false
	}
	if s.URL != "" {
		return s.URL, true
	}
	return serverEntry{Command: s.Command, Args: s.Args}.line(), true
}

// desktopWords is the desktop's proposal in the person's words.
func desktopWords(lang string, p Proposal) string {
	var now home.Desktop
	json.Unmarshal([]byte(p.Content), &now)
	fields := func(d home.Desktop) []field {
		fs := []field{{"server", say.Say(lang, "desk_server"), d.Server}, {"tools", say.Say(lang, "desk_tools"), strings.Join(d.Tools, ", ")}}
		if len(d.Deny) > 0 {
			fs = append(fs, field{"deny", say.Say(lang, "desk_deny"), strings.Join(d.Deny, ", ")})
		}
		return fs
	}
	var was []field
	var top struct {
		Desktop *home.Desktop `json:"desktop"`
	}
	had := json.Unmarshal([]byte(p.Before), &top) == nil && top.Desktop != nil && top.Desktop.Set()
	if had {
		was = fields(*top.Desktop)
	}
	return fieldsText(lang, fields(now), was, had) + say.Say(lang, "desk_means") + "\n"
}
