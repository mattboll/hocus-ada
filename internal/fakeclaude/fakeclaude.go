// Package fakeclaude is a fake claude for tests: the test binary itself plays it, so no test
// ever starts the real Claude Code. A package that uses it calls Main first in its TestMain.
//
// The fake records each call (arguments, standard input, environment, working folder, the
// content of the settings and prompt files it was given) and answers from a script.
package fakeclaude

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	dirEnv   = "FAKE_CLAUDE_DIR"
	childEnv = "FAKE_CLAUDE_CHILD"
)

// Script is how the fake answers.
type Script struct {
	Result    string   `json:"result"`
	Results   []string `json:"results"` // when set, the nth call answers the nth, the last repeats
	CostUSD   float64  `json:"cost_usd"`
	IsError   bool     `json:"is_error"`
	SessionID string   `json:"session_id"` // when empty: the one asked for, or a made-up one
	Turns     int      `json:"turns"`
	Sleep     string   `json:"sleep"` // a duration to wait before answering, to simulate a timeout
	Child     bool     `json:"child"` // start a process that outlives the fake unless its group is killed
	Raw       string   `json:"raw"`   // printed instead of the JSON answer, to simulate malformed output
	Exit      int      `json:"exit"`  // exit status
	// Version is what `claude --version` prints; a recent one when empty. That call is not
	// recorded.
	Version string `json:"version"`
	// Files are written before answering, relative to the working folder, as a run's file tools
	// would; an empty content removes the file.
	Files map[string]string `json:"files"`
}

// Call is one recorded call.
type Call struct {
	Args     []string `json:"args"`
	Stdin    string   `json:"stdin"`
	Env      []string `json:"env"`
	Dir      string   `json:"dir"`
	Settings string   `json:"settings"` // the content of the --settings file
	Prompt   string   `json:"prompt"`   // the content of the --append-system-prompt-file file
}

// Getenv returns a variable of the call's environment.
func (c Call) Getenv(k string) string {
	v := ""
	for _, kv := range c.Env {
		if strings.HasPrefix(kv, k+"=") {
			v = kv[len(k)+1:]
		}
	}
	return v
}

// Flag returns the value after a flag, and whether the flag was given.
func (c Call) Flag(name string) (string, bool) {
	for i, a := range c.Args {
		if a == name {
			if i+1 < len(c.Args) {
				return c.Args[i+1], true
			}
			return "", true
		}
	}
	return "", false
}

// Fake is a fake claude put first on PATH for one test.
type Fake struct {
	Dir  string // where the fake keeps its script and calls
	Path string // the fake executable
}

// Install puts the fake first on PATH for the test t, answering with s.
func Install(t testing.TB, s Script) *Fake {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(filepath.Join(dir, "calls"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	f := &Fake{Dir: dir, Path: filepath.Join(bin, "claude")}
	if err := os.Symlink(exe, f.Path); err != nil {
		t.Fatal(err)
	}
	f.SetScript(t, s)
	t.Setenv(dirEnv, dir)
	t.Setenv("GORACE", "atexit_sleep_ms=0") // a fake built with -race would wait 1 s at exit
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return f
}

// SetScript changes how the fake answers next.
func (f *Fake) SetScript(t testing.TB, s Script) {
	t.Helper()
	b, _ := json.Marshal(s)
	if err := os.WriteFile(filepath.Join(f.Dir, "script.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// Calls returns the recorded calls, oldest first.
func (f *Fake) Calls(t testing.TB) []Call {
	t.Helper()
	names, err := filepath.Glob(filepath.Join(f.Dir, "calls", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(names)
	var calls []Call
	for _, n := range names {
		b, err := os.ReadFile(n)
		if err != nil {
			t.Fatal(err)
		}
		var c Call
		if err := json.Unmarshal(b, &c); err != nil {
			t.Fatal(err)
		}
		calls = append(calls, c)
	}
	return calls
}

// Main plays the fake when the test binary was started as claude, or as the fake's child, and
// returns otherwise. Call it first in TestMain.
func Main() {
	if pidFile := os.Getenv(childEnv); pidFile != "" {
		tmp := pidFile + ".tmp"
		os.WriteFile(tmp, []byte(strconv.Itoa(os.Getpid())), 0o600)
		os.Rename(tmp, pidFile)
		time.Sleep(time.Hour)
		os.Exit(0)
	}
	if filepath.Base(os.Args[0]) == "claude" {
		os.Exit(play())
	}
}

func play() int {
	dir := os.Getenv(dirEnv)
	if dir == "" {
		fmt.Fprintln(os.Stderr, "fake claude: "+dirEnv+" is not set")
		return 3
	}
	var s Script
	if b, err := os.ReadFile(filepath.Join(dir, "script.json")); err == nil {
		json.Unmarshal(b, &s)
	}
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		v := s.Version
		if v == "" {
			v = "2.1.999 (Claude Code)"
		}
		fmt.Println(v)
		return 0
	}
	stdin, _ := readAll(os.Stdin)
	wd, _ := os.Getwd()
	c := Call{Args: os.Args[1:], Stdin: stdin, Env: os.Environ(), Dir: wd}
	if p, ok := c.Flag("--settings"); ok {
		b, _ := os.ReadFile(p)
		c.Settings = string(b)
	}
	if p, ok := c.Flag("--append-system-prompt-file"); ok {
		b, _ := os.ReadFile(p)
		c.Prompt = string(b)
	}
	if n := len(s.Results); n > 0 {
		before, _ := filepath.Glob(filepath.Join(dir, "calls", "*.json"))
		s.Result = s.Results[min(len(before), n-1)]
	}
	b, _ := json.Marshal(c)
	name := fmt.Sprintf("%020d-%d.json", time.Now().UnixNano(), os.Getpid())
	if err := os.WriteFile(filepath.Join(dir, "calls", name), b, 0o600); err != nil {
		fmt.Fprintln(os.Stderr, "fake claude:", err)
		return 3
	}

	if s.Child {
		exe, _ := os.Executable()
		p, err := os.StartProcess(exe, []string{"fake-child"}, &os.ProcAttr{
			Env:   append(os.Environ(), childEnv+"="+filepath.Join(dir, "child.pid")),
			Files: []*os.File{nil, nil, nil},
		})
		if err == nil {
			p.Release()
			// Wait until the child is there, so a test can look for it after the run.
			for i := 0; i < 200; i++ {
				if b, _ := os.ReadFile(filepath.Join(dir, "child.pid")); len(b) > 0 {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
		}
	}
	for rel, content := range s.Files {
		path := filepath.Join(cwd(), rel)
		if content == "" {
			os.Remove(path)
			continue
		}
		os.MkdirAll(filepath.Dir(path), 0o700)
		os.WriteFile(path, []byte(content), 0o600)
	}
	if d, err := time.ParseDuration(s.Sleep); err == nil {
		time.Sleep(d)
	}

	session := s.SessionID
	if session == "" {
		session, _ = c.Flag("--session-id")
	}
	if session == "" {
		session, _ = c.Flag("--resume")
	}
	if session == "" {
		session = "00000000-0000-4000-8000-000000000000"
	}
	if _, off := c.Flag("--no-session-persistence"); !off {
		writeTranscript(wd, session, stdin)
	}

	if s.Raw != "" {
		fmt.Print(s.Raw)
		return s.Exit
	}
	turns := s.Turns
	if turns == 0 {
		turns = 1
	}
	out, _ := json.Marshal(map[string]any{
		"type": "result", "subtype": "success", "is_error": s.IsError, "result": s.Result,
		"session_id": session, "total_cost_usd": s.CostUSD, "num_turns": turns,
	})
	fmt.Println(string(out))
	return s.Exit
}

// writeTranscript writes a session where Claude Code does: in its configuration folder.
func writeTranscript(wd, session, stdin string) {
	conf := os.Getenv("CLAUDE_CONFIG_DIR")
	if conf == "" {
		h, _ := os.UserHomeDir()
		conf = filepath.Join(h, ".claude")
	}
	project := strings.NewReplacer("/", "-", ".", "-").Replace(wd)
	p := filepath.Join(conf, "projects", project, session+".jsonl")
	os.MkdirAll(filepath.Dir(p), 0o700)
	line, _ := json.Marshal(map[string]string{"type": "user", "content": stdin})
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err == nil {
		f.Write(append(line, '\n'))
		f.Close()
	}
}

func readAll(f *os.File) (string, error) {
	var sb strings.Builder
	buf := make([]byte, 32*1024)
	for {
		n, err := f.Read(buf)
		sb.Write(buf[:n])
		if err != nil {
			return sb.String(), nil
		}
	}
}

// Isolate gives the test a home and XDG folders of its own, so that nothing it runs reads or
// writes the person's real folders, and removes the variables that would point elsewhere. It
// returns the test's home.
func Isolate(t testing.TB) string {
	t.Helper()
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("XDG_DATA_HOME", filepath.Join(h, ".local", "share"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(h, ".local", "state"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	for _, k := range []string{"CLAUDE_CONFIG_DIR", "CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ASSISTANT_RUN"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
	return h
}

func cwd() string {
	d, _ := os.Getwd()
	return d
}
