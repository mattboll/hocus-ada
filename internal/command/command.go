// Package command keeps the person's named commands (#24): settings/commands.json, written by the
// engine on the person's click, and runs one as written. A command is a program and its arguments,
// fixed but for the placeholders the person named, each filled with a value of its kind, never
// free text and never through a shell. It runs with the person's rights, outside the shell's
// sandbox: they wrote it (docs/autonomy.md § 3).
package command

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"
)

// File is the person's named commands, in her folder.
const File = "settings/commands.json"

// Limits of one command and of a run.
const (
	MaxCommands = 50
	MaxArgs     = 20
	MaxValue    = 200
	MaxOutput   = 64 << 10
	Timeout     = 5 * time.Minute
)

// Kind is what a placeholder takes.
type Kind string

const (
	// Value is one plain word or phrase: no control character, never read as an option.
	Value Kind = "value"
	// Path is a file or folder that exists, in her folder or a folder the person gave her.
	Path Kind = "path"
)

// Command is one named command.
type Command struct {
	// Run is the program, then its arguments; an argument that is exactly {name} is filled with
	// the value given for name.
	Run []string `json:"run"`
	// Args are the placeholders, each with its kind.
	Args map[string]Kind `json:"args,omitempty"`
	// Network says the command reaches the network: what it prints is then outside content, and
	// a conversation that read outside content runs it only without arguments.
	Network bool `json:"network,omitempty"`
}

// Commands is settings/commands.json.
type Commands map[string]Command

var (
	nameRE        = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
	placeholderRE = regexp.MustCompile(`^\{([a-z][a-z0-9_]{0,31})\}$`)
)

// ValidName says whether name can be a command's.
func ValidName(name string) bool { return nameRE.MatchString(name) }

// Shells run whatever their arguments say: a command is a program, never a shell's command line.
var Shells = []string{"sh", "bash", "zsh", "dash", "fish", "ksh", "mksh", "csh", "tcsh", "env", "sudo", "doas", "su", "pkexec", "xargs", "nohup", "setsid", "timeout", "nice", "ionice", "stdbuf", "flock", "systemd-run", "script"}

// Interpreters run code given inline with one of InlineFlags: a command is a program or a script
// file, never code written in its arguments.
var (
	Interpreters = []string{"python", "python3", "node", "nodejs", "deno", "bun", "perl", "ruby", "php", "lua", "osascript", "awk", "gawk", "mawk"}
	InlineFlags  = []string{"-c", "-e", "-E", "-r", "--eval", "--command", "--print", "-p"}
)

// Shell says whether a program, by its name, runs a command line it is given.
func Shell(program string) bool { return slices.Contains(Shells, filepath.Base(program)) }

// InlineCode says whether a program is an interpreter given code in its arguments.
func InlineCode(program string, args []string) bool {
	base := filepath.Base(program)
	if !slices.ContainsFunc(Interpreters, func(i string) bool { return base == i || strings.HasPrefix(base, i+".") }) {
		return false
	}
	return slices.ContainsFunc(args, func(a string) bool { return slices.Contains(InlineFlags, a) })
}

func printable(s string) bool {
	return utf8.ValidString(s) && strings.IndexFunc(s, unicode.IsControl) < 0
}

// Check refuses a command that is not written as one: a program written /… or ~/…, no shell, no
// code in its arguments, each placeholder named once in args and used, each kind known. Whether
// the program exists is checked when it is proposed and when it runs.
func Check(name string, c Command) error {
	if !ValidName(name) {
		return fmt.Errorf("%q cannot be a command's name: lowercase letters, digits, _ and -", name)
	}
	if len(c.Run) == 0 {
		return errors.New("a command is its program, then its arguments")
	}
	prog := c.Run[0]
	if !strings.HasPrefix(prog, "/") && !strings.HasPrefix(prog, "~/") || filepath.Clean(prog) != prog {
		return fmt.Errorf("%q: give the program's full path, /… or ~/…", prog)
	}
	if Shell(prog) {
		return fmt.Errorf("%s runs a command line: give the script itself, with its arguments", filepath.Base(prog))
	}
	if InlineCode(prog, c.Run[1:]) {
		return fmt.Errorf("%s with code in its arguments: give a script file, not code", filepath.Base(prog))
	}
	if len(c.Args) > MaxArgs {
		return fmt.Errorf("at most %d arguments", MaxArgs)
	}
	used := map[string]bool{}
	for i, a := range c.Run {
		if !printable(a) {
			return errors.New("an argument holds a control character")
		}
		m := placeholderRE.FindStringSubmatch(a)
		if m == nil {
			if i > 0 && looseRE.MatchString(a) {
				return fmt.Errorf("%q: a placeholder is a whole argument, {name}", a)
			}
			continue
		}
		if i == 0 {
			return errors.New("the program cannot be a placeholder")
		}
		if _, ok := c.Args[m[1]]; !ok {
			return fmt.Errorf("{%s} is not one of its arguments", m[1])
		}
		used[m[1]] = true
	}
	for arg, kind := range c.Args {
		if kind != Value && kind != Path {
			return fmt.Errorf("%s: a kind is value or path, not %q", arg, kind)
		}
		if !used[arg] {
			return fmt.Errorf("%s is not used: put {%s} where it goes", arg, arg)
		}
	}
	return nil
}

var looseRE = regexp.MustCompile(`\{[a-z][a-z0-9_]{0,31}\}`)

// Env is the environment a command runs in: the engine's, without what Claude Code or the engine
// set for a run.
func Env() []string {
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "CLAUDE") || k == "ASSISTANT_RUN" || k == "MCP_TOOL_TIMEOUT" || k == "MCP_CONNECTION_NONBLOCKING" {
			continue
		}
		env = append(env, kv)
	}
	return env
}

// Parse reads settings/commands.json, checked.
func Parse(b []byte) (Commands, error) {
	cs := Commands{}
	if len(bytes.TrimSpace(b)) == 0 {
		return cs, nil
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cs); err != nil {
		return nil, fmt.Errorf("%s: %w", File, err)
	}
	if cs == nil {
		cs = Commands{}
	}
	if len(cs) > MaxCommands {
		return nil, fmt.Errorf("%s: at most %d commands", File, MaxCommands)
	}
	for name, c := range cs {
		if err := Check(name, c); err != nil {
			return nil, fmt.Errorf("%s: %s: %w", File, name, err)
		}
	}
	return cs, nil
}

// ParseOne reads one command, as a proposal holds it.
func ParseOne(text string) (Command, error) {
	var c Command
	dec := json.NewDecoder(strings.NewReader(text))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return Command{}, fmt.Errorf(`a command is {"run": ["<program>", "…", "{name}"], "args": {"name": "value" or "path"}, "network": true or false}: %w`, err)
	}
	return c, nil
}

// Load reads her folder's settings/commands.json; a missing one gives none.
func Load(homeDir string) (Commands, error) {
	b, err := os.ReadFile(filepath.Join(homeDir, File))
	if errors.Is(err, os.ErrNotExist) {
		return Commands{}, nil
	}
	if err != nil {
		return nil, err
	}
	return Parse(b)
}

// Text is the file, as the engine writes it.
func (cs Commands) Text() string {
	if cs == nil {
		cs = Commands{}
	}
	b, _ := json.MarshalIndent(cs, "", "  ")
	return string(b) + "\n"
}

// Text is one command, as a proposal holds it.
func (c Command) Text() string {
	b, _ := json.Marshal(c)
	return string(b)
}

// Line is the command as the person reads it.
func (c Command) Line() string {
	out := make([]string, len(c.Run))
	for i, a := range c.Run {
		if a == "" || strings.ContainsAny(a, " \t'\"") {
			a = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
		out[i] = a
	}
	return strings.Join(out, " ")
}

// Kinds is its arguments as the person reads them: "name (kind)", sorted.
func (c Command) Kinds() string {
	names := make([]string, 0, len(c.Args))
	for n := range c.Args {
		names = append(names, n)
	}
	sort.Strings(names)
	for i, n := range names {
		names[i] = n + " (" + string(c.Args[n]) + ")"
	}
	return strings.Join(names, ", ")
}

// With is the file with the command name set.
func (cs Commands) With(name string, c Command) Commands {
	out := Commands{}
	for k, v := range cs {
		out[k] = v
	}
	out[name] = c
	return out
}

// Program is the program's absolute path, ~/ expanded, refused when it is not an executable
// file.
func (c Command) Program() (string, error) {
	prog := c.Run[0]
	if rest, ok := strings.CutPrefix(prog, "~/"); ok {
		user, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		prog = filepath.Join(user, rest)
	}
	info, err := os.Stat(prog)
	if err != nil || info.IsDir() || info.Mode()&0o111 == 0 {
		return "", fmt.Errorf("%s is not a program on this computer", c.Run[0])
	}
	return prog, nil
}

// Argv is the command's arguments with each placeholder filled, after checking each value against
// its kind: a value is plain and never read as an option; a path exists in homeDir or one of
// folders, links resolved.
func (c Command) Argv(values map[string]string, homeDir string, folders []string) ([]string, error) {
	for name := range values {
		if _, ok := c.Args[name]; !ok {
			return nil, fmt.Errorf("%s is not one of its arguments (%s)", name, orNone(c.Kinds()))
		}
	}
	filled := map[string]string{}
	for name, kind := range c.Args {
		v, ok := values[name]
		if !ok {
			return nil, fmt.Errorf("%s is missing: give every argument (%s)", name, c.Kinds())
		}
		var err error
		switch kind {
		case Value:
			err = plainValue(v)
		case Path:
			v, err = givenPath(v, homeDir, folders)
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		filled[name] = v
	}
	out := make([]string, 0, len(c.Run)-1)
	for _, a := range c.Run[1:] {
		if m := placeholderRE.FindStringSubmatch(a); m != nil {
			a = filled[m[1]]
		}
		out = append(out, a)
	}
	return out, nil
}

func orNone(s string) string {
	if s == "" {
		return "it takes none"
	}
	return s
}

// plainValue refuses a value that is empty, too long, holds a control character, or starts with
// '-', which the program would read as an option.
func plainValue(v string) error {
	switch {
	case strings.TrimSpace(v) == "":
		return errors.New("empty")
	case len(v) > MaxValue:
		return fmt.Errorf("longer than %d characters", MaxValue)
	case !printable(v):
		return errors.New("holds a control character")
	case strings.HasPrefix(v, "-"):
		return errors.New("starts with '-': a value is never an option")
	}
	return nil
}

// givenPath resolves a path and refuses it when it is not in her folder or a folder given to her.
func givenPath(v, homeDir string, folders []string) (string, error) {
	if !filepath.IsAbs(v) {
		return "", errors.New("not an absolute path")
	}
	real, err := filepath.EvalSymlinks(v)
	if err != nil {
		return "", errors.New("no such file or folder")
	}
	for _, dir := range append([]string{homeDir}, folders...) {
		root, err := filepath.EvalSymlinks(dir)
		if err != nil {
			continue
		}
		if rel, err := filepath.Rel(root, real); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return real, nil
		}
	}
	return "", errors.New("not in her folder nor in a folder the person gave her")
}

// Result is what a run of a command gave.
type Result struct {
	Exit     int    `json:"exit"`
	Output   string `json:"output"`
	Cut      bool   `json:"cut,omitempty"`
	TimedOut bool   `json:"timed_out,omitempty"`
}

// Run runs the command with its arguments filled, in the person's home folder, with nothing on
// its standard input, and gives what it printed (standard output and error together, cut at
// MaxOutput). env is its environment.
func Run(ctx context.Context, c Command, argv, env []string) (Result, error) {
	prog, err := c.Program()
	if err != nil {
		return Result{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, prog, argv...)
	if user, err := os.UserHomeDir(); err == nil {
		cmd.Dir = user
	}
	cmd.Env = env
	out := &capped{max: MaxOutput}
	cmd.Stdout, cmd.Stderr = out, out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	cmd.WaitDelay = 2 * time.Second
	err = cmd.Run()
	res := Result{Output: strings.ToValidUTF8(out.b.String(), "?"), Cut: out.cut, TimedOut: ctx.Err() != nil}
	var exit *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exit):
		res.Exit = exit.ExitCode()
	case res.TimedOut:
		res.Exit = -1
	default:
		return res, err
	}
	return res, nil
}

// capped keeps the first max bytes written to it.
type capped struct {
	b   bytes.Buffer
	max int
	cut bool
}

func (c *capped) Write(p []byte) (int, error) {
	if room := c.max - c.b.Len(); room < len(p) {
		c.cut = true
		if room > 0 {
			c.b.Write(p[:room])
		}
		return len(p), nil
	}
	return c.b.Write(p)
}
