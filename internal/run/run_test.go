package run

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/fakeclaude"
	"github.com/mattboll/hocus-ada/internal/fakemcp"
	"github.com/mattboll/hocus-ada/internal/home"
)

func TestMain(m *testing.M) {
	fakeclaude.Main()
	fakemcp.Main() // the real Claude Code's server, in real_claude_test.go
	os.Exit(m.Run())
}

func runner(t *testing.T, s fakeclaude.Script) (*Runner, *fakeclaude.Fake) {
	t.Helper()
	p := paths(t)
	if err := os.MkdirAll(p.Home, 0o700); err != nil {
		t.Fatal(err)
	}
	f := fakeclaude.Install(t, s)
	return &Runner{Paths: p, Config: home.Defaults()}, f
}

func spec() Spec {
	return Spec{Kind: "operator", Role: Operator, Prompt: "hello", MaxTurns: 5, Timeout: 10 * time.Second}
}

func TestArguments(t *testing.T) {
	r, f := runner(t, fakeclaude.Script{Result: "done", CostUSD: 0.02, Turns: 3})
	t.Setenv("SERVICE_API_TOKEN", "secret")
	t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", "login")
	s := spec()
	s.Tools = []string{"Read", "Grep"}
	s.Allow = []string{"Read(/" + r.Paths.Home + "/**)", "Grep"}
	s.MCPConfig = "/x/mcp.json"
	res, err := r.Start(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "done" || res.CostUSD != 0.02 || res.Turns != 3 || res.IsError {
		t.Errorf("result: %+v", res)
	}
	calls := f.Calls(t)
	if len(calls) != 1 {
		t.Fatalf("%d calls", len(calls))
	}
	c := calls[0]
	if c.Getenv("CLAUDE_CODE_DISABLE_AUTO_MEMORY") != "1" || c.Getenv("MCP_TOOL_TIMEOUT") != "1200000" {
		t.Error("automatic memory is not turned off, or the engine's tools may time out")
	}
	if c.Getenv("SERVICE_API_TOKEN") != "" || c.Getenv("CLAUDE_CODE_OAUTH_TOKEN") != "login" || c.Getenv("CLAUDE_CODE_SUBPROCESS_ENV_SCRUB") != "" {
		t.Error("her shell may get the environment's credentials, or her run lost its login")
	}
	want := map[string]string{
		"--setting-sources": "", "--permission-mode": "default", "--max-turns": "5",
		"--output-format": "json", "--mcp-config": "/x/mcp.json", "--tools": "Read,Grep",
		"--allowedTools": "Read(/" + r.Paths.Home + "/**)",
	}
	for k, v := range want {
		if got, ok := c.Flag(k); !ok || got != v {
			t.Errorf("%s = %q (given: %v), want %q", k, got, ok, v)
		}
	}
	for _, k := range []string{"-p", "--strict-mcp-config", "--no-session-persistence"} {
		if _, ok := c.Flag(k); !ok {
			t.Errorf("%s missing", k)
		}
	}
	if c.Args[len(c.Args)-1] != "Grep" {
		t.Errorf("allowed tools not last: %v", c.Args)
	}
	if _, ok := c.Flag("--model"); ok {
		t.Error("a model was given for a kind without one")
	}
	if c.Stdin != "hello" || c.Getenv("ASSISTANT_RUN") != "1" || c.Dir != r.Paths.Home {
		t.Errorf("stdin %q, ASSISTANT_RUN %q, dir %q", c.Stdin, c.Getenv("ASSISTANT_RUN"), c.Dir)
	}
	var st Settings
	if err := json.Unmarshal([]byte(c.Settings), &st); err != nil {
		t.Fatalf("settings: %v: %s", err, c.Settings)
	}
	if !slices.Contains(st.Permissions.Deny, "SendMessage") || len(st.Sandbox.Network.AllowedDomains) != 0 ||
		!slices.Contains(st.Sandbox.Filesystem.DenyWrite, filepath.Join(r.Paths.Home, "memory")) {
		t.Errorf("settings given to claude: %s", c.Settings)
	}
	if !strings.Contains(c.Prompt, "Ask instead of guessing") {
		t.Errorf("the role's prompt was not given: %q", c.Prompt)
	}
	sp, _ := c.Flag("--settings")
	if !strings.HasPrefix(sp, r.Paths.State+string(filepath.Separator)) {
		t.Errorf("the settings file %s is not in the engine's state", sp)
	}
	if _, err := os.Stat(sp); !os.IsNotExist(err) {
		t.Errorf("the run's files were not removed: %v", err)
	}
}

func TestModelAndSessions(t *testing.T) {
	r, f := runner(t, fakeclaude.Script{})
	s := spec()
	s.Kind = "dream"
	s.Role = Dream
	s.Session = Session{Mode: NewSession, ID: "11111111-1111-4111-8111-111111111111"}
	if _, err := r.Start(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	s.Session = Session{Mode: Resume, ID: "11111111-1111-4111-8111-111111111111"}
	s.Model = "haiku"
	if _, err := r.Start(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	c := f.Calls(t)
	if m, _ := c[0].Flag("--model"); m != "opus" {
		t.Errorf("the configuration's model for dream: %q", m)
	}
	if id, _ := c[0].Flag("--session-id"); id != s.Session.ID {
		t.Errorf("--session-id %q", id)
	}
	if m, _ := c[1].Flag("--model"); m != "haiku" {
		t.Errorf("the spec's model: %q", m)
	}
	if id, _ := c[1].Flag("--resume"); id != s.Session.ID {
		t.Errorf("--resume %q", id)
	}
	if _, ok := c[1].Flag("--no-session-persistence"); ok {
		t.Error("a resumed session was not persisted")
	}
}

func TestEveryRunHasLimits(t *testing.T) {
	r, f := runner(t, fakeclaude.Script{})
	for name, change := range map[string]func(*Spec){
		"no turns":   func(s *Spec) { s.MaxTurns = 0 },
		"no timeout": func(s *Spec) { s.Timeout = 0 },
		"no kind":    func(s *Spec) { s.Kind = "" },
		"no role":    func(s *Spec) { s.Role = "" },
		"no id":      func(s *Spec) { s.Session = Session{Mode: Resume} },
		// A run that writes a brief from the person's words has nothing to act or read with (#13).
		"a composer with a tool":    func(s *Spec) { s.Role, s.Tools = Composer, []string{"Read"} },
		"a composer with a rule":    func(s *Spec) { s.Role, s.Tools, s.Allow = Composer, nil, []string{"mcp__mail__search"} },
		"a composer with a server":  func(s *Spec) { s.Role, s.Tools, s.MCPConfig = Composer, nil, "/tmp/mcp.json" },
		"a composer with a network": func(s *Spec) { s.Role, s.Tools, s.AllowedDomains = Composer, nil, []string{"shop.example"} },
	} {
		s := spec()
		change(&s)
		if _, err := r.Start(context.Background(), s); err == nil {
			t.Errorf("%s: started", name)
		}
	}
	if n := len(f.Calls(t)); n != 0 {
		t.Errorf("claude was called %d times", n)
	}
}

func alive(pid int) bool {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return false
	}
	// A zombie waits for its parent to collect it: it is dead.
	f := strings.Fields(string(b))
	return len(f) > 2 && f[2] != "Z"
}

func childPID(t *testing.T, f *fakeclaude.Fake) int {
	t.Helper()
	for i := 0; i < 100; i++ {
		if b, err := os.ReadFile(filepath.Join(f.Dir, "child.pid")); err == nil && len(b) > 0 {
			pid, _ := strconv.Atoi(string(b))
			return pid
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the fake's child did not start")
	return 0
}

func gone(pid int) bool {
	for i := 0; i < 100; i++ {
		if !alive(pid) {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

func TestWhoLoadsTheConnectors(t *testing.T) {
	r, f := runner(t, fakeclaude.Script{Result: "DEPOSITED"})
	s := spec()
	s.Connectors = true
	if _, err := r.Start(context.Background(), s); err == nil {
		t.Error("an operator loaded the account's connectors without the engine's hook")
	}
	// The operator, with the hook that decides on each of her calls, beside her own servers.
	op := s
	op.Hook, op.MCPConfig = "/bin/true", "/x/mcp.json"
	if _, err := r.Start(context.Background(), op); err != nil {
		t.Fatal(err)
	}
	if c := f.Calls(t); len(c) != 1 || slices.Contains(c[0].Args, "--strict-mcp-config") || !slices.Contains(c[0].Args, "--mcp-config") {
		t.Errorf("%+v", c)
	}
	for _, role := range []Role{Reader, WebReader, Dream, Agent, Desk} {
		other := op
		other.Role = role
		if _, err := r.Start(context.Background(), other); err == nil {
			t.Errorf("%s loaded the account's connectors", role)
		}
	}
	s.Role, s.Kind = Depositor, "deposit"
	s.MCPConfig = "/x/mcp.json"
	if _, err := r.Start(context.Background(), s); err == nil {
		t.Error("a depositor loaded the connectors and a configuration")
	}
	s.MCPConfig = ""
	s.Allow = []string{"mcp__claude_ai_Drive__create_file"}
	if _, err := r.Start(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	c := f.Calls(t)
	if len(c) != 2 || slices.Contains(c[1].Args, "--strict-mcp-config") {
		t.Errorf("%+v", c)
	}
	if tools, _ := c[1].Flag("--tools"); tools != "" {
		t.Errorf("--tools %q", tools)
	}
}

func TestAnExiterLoadsTheConnectorsWithItsHook(t *testing.T) {
	r, f := runner(t, fakeclaude.Script{Result: "DONE"})
	s := spec()
	s.Role, s.Kind, s.Connectors = Exiter, "exit", true
	s.Allow = []string{"mcp__claude_ai_Sheets__append_values"}
	if _, err := r.Start(context.Background(), s); err == nil {
		t.Error("an exiter ran without its hook")
	}
	s.Hook = "/engine hook-exit /home p-1"
	if _, err := r.Start(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	c := f.Calls(t)
	if len(c) != 1 || slices.Contains(c[0].Args, "--strict-mcp-config") {
		t.Errorf("%+v", c)
	}
	// Claude Code waits for the connectors before the first turn.
	if c[0].Getenv("MCP_CONNECTION_NONBLOCKING") != "0" {
		t.Errorf("the run does not wait for the connectors: %q", c[0].Getenv("MCP_CONNECTION_NONBLOCKING"))
	}
}

func TestTimeoutKillsTheWholeGroup(t *testing.T) {
	r, f := runner(t, fakeclaude.Script{Sleep: "1h", Child: true})
	s := spec()
	s.Timeout = 300 * time.Millisecond
	start := time.Now()
	_, err := r.Start(context.Background(), s)
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("err = %v", err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("the timeout took %s", d)
	}
	if pid := childPID(t, f); !gone(pid) {
		syscall.Kill(pid, syscall.SIGKILL)
		t.Error("a process started by the run outlived its timeout")
	}
	costs, _ := Costs(r.Paths, time.Now())
	if _, ok := costs["operator"]; !ok {
		t.Error("a run that timed out was not recorded")
	}
}

func TestNothingOutlivesARun(t *testing.T) {
	r, f := runner(t, fakeclaude.Script{Child: true})
	if _, err := r.Start(context.Background(), spec()); err != nil {
		t.Fatal(err)
	}
	if pid := childPID(t, f); !gone(pid) {
		syscall.Kill(pid, syscall.SIGKILL)
		t.Error("a process started by the run outlived it")
	}
}

func TestMalformedOutput(t *testing.T) {
	for _, raw := range []string{"not json", `{"type":"assistant"}`, " "} {
		r, _ := runner(t, fakeclaude.Script{Raw: raw, Exit: 1})
		res, err := r.Start(context.Background(), spec())
		if !errors.Is(err, ErrMalformed) || !res.IsError {
			t.Errorf("%q: %+v, %v", raw, res, err)
		}
	}
}

func TestAnErrorResultIsReturned(t *testing.T) {
	r, _ := runner(t, fakeclaude.Script{Result: "max turns", IsError: true, Exit: 1})
	res, err := r.Start(context.Background(), spec())
	if err != nil || !res.IsError || res.Text != "max turns" {
		t.Errorf("%+v, %v", res, err)
	}
}

func TestCostsAndBudget(t *testing.T) {
	r, f := runner(t, fakeclaude.Script{CostUSD: 0.75})
	r.Config.DailyBudgetUSD = 1.5
	day := time.Date(2026, 3, 10, 9, 0, 0, 0, time.Local)
	r.Now = func() time.Time { return day }
	for i := 0; i < 2; i++ {
		if _, err := r.Start(context.Background(), spec()); err != nil {
			t.Fatal(err)
		}
	}
	s := spec()
	s.Kind = "reader-mail"
	if _, err := r.Start(context.Background(), s); !errors.Is(err, ErrBudget) {
		t.Fatalf("over budget: %v", err)
	}
	if n := len(f.Calls(t)); n != 2 {
		t.Errorf("claude was called %d times", n)
	}
	// An answer to the person is never refused, and counts apart.
	answer := spec()
	answer.Kind, answer.AnswersPerson = "conversation", true
	if _, err := r.Start(context.Background(), answer); err != nil {
		t.Fatalf("an answer to the person was refused: %v", err)
	}
	bg, person, _ := Spent(r.Paths, day)
	if bg != 1.5 || person != 0.75 {
		t.Errorf("spent: background %v, person %v", bg, person)
	}
	costs, err := Costs(r.Paths, day)
	if err != nil || costs["operator"] != 1.5 || len(costs) != 2 {
		t.Errorf("costs %v, %v", costs, err)
	}
	if other, _ := Costs(r.Paths, day.AddDate(0, 0, 1)); len(other) != 0 {
		t.Errorf("costs of the next day: %v", other)
	}
	r.Now = func() time.Time { return day.AddDate(0, 0, 1) }
	if _, err := r.Start(context.Background(), s); err != nil {
		t.Errorf("a new day, a new budget: %v", err)
	}
	if strings.HasPrefix(costsFile(r.Paths), r.Paths.Home) {
		t.Error("the costs are in her folder, where a run could lower them")
	}
}

func TestReaderSessionsLandInTheirOwnFolder(t *testing.T) {
	r, f := runner(t, fakeclaude.Script{})
	user, _ := os.UserHomeDir()
	s := spec()
	s.Kind, s.Role = "reader-mail", Reader
	s.Session = Session{Mode: NewSession, ID: "22222222-2222-4222-8222-222222222222"}
	if _, err := r.Start(context.Background(), s); err == nil || !strings.Contains(err.Error(), "setup-token") {
		t.Fatalf("a reader without a token: %v", err)
	}
	os.WriteFile(r.Paths.Token, []byte("tok-123\n"), 0o600)
	if _, err := r.Start(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	c := f.Calls(t)[0]
	if c.Getenv("CLAUDE_CONFIG_DIR") != r.Paths.Transcripts || c.Getenv("CLAUDE_CODE_OAUTH_TOKEN") != "tok-123" {
		t.Errorf("reader env: config %q, token %q", c.Getenv("CLAUDE_CONFIG_DIR"), c.Getenv("CLAUDE_CODE_OAUTH_TOKEN"))
	}
	found, _ := filepath.Glob(filepath.Join(r.Paths.Transcripts, "projects", "*", s.Session.ID+".jsonl"))
	if len(found) != 1 {
		t.Errorf("the reader's transcript is not in its folder: %v", found)
	}
	if mine, _ := filepath.Glob(filepath.Join(user, ".claude", "projects", "*", "*.jsonl")); len(mine) != 0 {
		t.Errorf("the reader's transcript is in the default folder: %v", mine)
	}
	// The operator keeps the default folder and gets no token.
	s = spec()
	s.Session = Session{Mode: NewSession, ID: "33333333-3333-4333-8333-333333333333"}
	if _, err := r.Start(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	c = f.Calls(t)[1]
	if c.Getenv("CLAUDE_CONFIG_DIR") != "" || c.Getenv("CLAUDE_CODE_OAUTH_TOKEN") != "" {
		t.Errorf("operator env: %q %q", c.Getenv("CLAUDE_CONFIG_DIR"), c.Getenv("CLAUDE_CODE_OAUTH_TOKEN"))
	}
}

func TestOldTranscriptsAreDeleted(t *testing.T) {
	r, _ := runner(t, fakeclaude.Script{})
	t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", "tok")
	old := filepath.Join(r.Paths.Transcripts, "projects", "p", "old.jsonl")
	recent := filepath.Join(r.Paths.Transcripts, "projects", "p", "recent.jsonl")
	login := filepath.Join(r.Paths.Transcripts, ".credentials.json")
	for _, p := range []string{old, recent, login} {
		os.MkdirAll(filepath.Dir(p), 0o700)
		os.WriteFile(p, []byte("x"), 0o600)
	}
	long := time.Now().AddDate(0, 0, -TranscriptDays-1)
	os.Chtimes(old, long, long)
	os.Chtimes(login, long, long)
	os.Chtimes(recent, time.Now().AddDate(0, 0, -TranscriptDays+1), time.Now())
	s := spec()
	s.Role = WebReader
	if _, err := r.Start(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Error("a transcript older than 30 days was kept")
	}
	for _, p := range []string{recent, login} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s was deleted", p)
		}
	}
}
