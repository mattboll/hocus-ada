package run

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/prompt"
)

// MCPToolTimeout is how long a call of the engine's tools may take: the operator's read waits for
// a reader.
const MCPToolTimeout = 20 * time.Minute

// TranscriptDays is how long the Claude Code transcripts of reader runs are kept (I14).
const TranscriptDays = 30

// SessionMode says whether a run keeps a Claude Code session.
type SessionMode int

const (
	NoSession  SessionMode = iota // nothing kept
	NewSession                    // a new session, with the given id
	Resume                        // the session with the given id, resumed
)

// Session is the session of a run.
type Session struct {
	Mode SessionMode
	ID   string
}

// Spec is what a run is started with. Every run has a maximum duration, number of turns and
// budget (I19): a spec without them is refused.
type Spec struct {
	Kind string // run kind, for the model, the costs and the logs
	Role Role   // what the floor and the prompt depend on
	// Auto is her turn as a Claude conversation of the person's (docs/architecture.md § 2), or an
	// agent as one of their own sessions (§ 5.4): Claude Code's auto mode, every built-in tool, no
	// floor, no sandbox, no hook; the servers of MCPConfig, and the account's connectors with
	// Connectors.
	Auto           bool
	Prompt         string   // sent on standard input
	Tools          []string // the tools Claude Code loads; none when empty
	Allow          []string // permission rules, checked against the floor
	Deny           []string // permission rules denied besides the floor: her servers' other tools (I12)
	AllowedDomains []string // the network the sandbox lets through
	MCPConfig      string   // an MCP configuration file; none when empty
	// Connectors loads what Claude Code loads by itself, the account's connectors among them (no
	// --strict-mcp-config): only for a depositor or a steward, whose permissions allow one
	// resource's tools.
	Connectors    bool
	Hook          string            // a steward's check of each call, run by Claude Code before it
	After         string            // the operator's record of what each call wrote, run after it (#22)
	ShellNoWrite  []string          // folders given for writing her shell does not write: too big to copy (#22)
	PromptTool    string            // the MCP tool that asks the person for Claude Code's approvals
	Env           map[string]string // an agent's own variables: its project's token, its git and gh configuration
	Dir           string            // the working folder, absolute; her folder when empty
	Budget        float64           // the most the run may cost, in dollars; none besides the daily budget when 0
	AnswersPerson bool              // the run answers a message of the person: never refused for budget
	Model         string            // overrides the configuration's model for the kind
	MaxTurns      int               // required
	Timeout       time.Duration     // required
	Session       Session
}

// Result is what a run returned.
type Result struct {
	Text      string
	IsError   bool
	SessionID string
	CostUSD   float64
	Turns     int
	Took      time.Duration
}

var (
	ErrBudget    = errors.New("the daily budget is reached")
	ErrTimeout   = errors.New("the run timed out")
	ErrMalformed = errors.New("claude's output is not the expected JSON")
)

// Runner starts runs for one folder.
type Runner struct {
	Paths  home.Paths
	Config home.Config
	Claude string           // the claude executable; "claude" on PATH when empty
	Now    func() time.Time // time.Now when nil
}

func (r *Runner) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (s Spec) check() error {
	switch {
	case s.Kind == "" || strings.ContainsAny(s.Kind, "\t\n"):
		return errors.New("a run needs a kind")
	case !s.Role.valid():
		return fmt.Errorf("unknown role %q", s.Role)
	case s.MaxTurns <= 0:
		return errors.New("a run needs a maximum number of turns")
	case s.Timeout <= 0:
		return errors.New("a run needs a maximum duration")
	case s.Session.Mode != NoSession && s.Session.ID == "":
		return errors.New("a session needs an id")
	case s.Dir != "" && (!filepath.IsAbs(s.Dir) || filepath.Clean(s.Dir) != s.Dir):
		return errors.New("a run's folder is absolute and clean")
	case s.Budget < 0:
		return errors.New("a run's budget is not negative")
	case s.Connectors && (!s.Role.LoadsConnectors() || s.MCPConfig != "" && s.Role != Operator):
		return errors.New("only the operator, a depositor, a steward or an exit loads the account's connectors, and only the operator with servers of its own")
	case s.Role == Composer && (len(s.Tools) > 0 || len(s.Allow) > 0 || s.MCPConfig != "" || s.Connectors || len(s.AllowedDomains) > 0):
		return errors.New("a run that writes a brief has no tool, no server and no network")
	case s.Auto && s.Role != Operator && s.Role != Agent:
		return errors.New("only her turn and an agent run in auto mode")
	case s.Connectors && s.Role == Operator && s.Hook == "" && !s.Auto:
		return errors.New("the operator loads the account's connectors only with the engine's hook")
	}
	return nil
}

// Start runs claude for spec and waits for it.
func (r *Runner) Start(ctx context.Context, spec Spec) (Result, error) {
	if err := spec.check(); err != nil {
		return Result{}, err
	}
	claude, err := r.claude(ctx)
	if err != nil {
		return Result{}, err
	}
	// The daily budget holds background runs; an answer to the person is never refused, and
	// conversations have their own counter (docs/conversations.md § 10).
	if budget := r.Config.DailyBudgetUSD; budget > 0 && !spec.AnswersPerson {
		background, _, err := Spent(r.Paths, r.now())
		if err != nil {
			return Result{}, err
		}
		if background >= budget {
			return Result{}, fmt.Errorf("%w (%.2f $)", ErrBudget, budget)
		}
	}
	if err := Prepare(r.Paths); err != nil {
		return Result{}, err
	}
	settings := AutoSettings(spec.Hook, spec.After)
	if !spec.Auto {
		settings, err = Build(r.Paths, SettingsSpec{Role: spec.Role, Allow: spec.Allow, Deny: spec.Deny, AllowedDomains: spec.AllowedDomains, Hook: spec.Hook, After: spec.After, ShellNoWrite: spec.ShellNoWrite})
		if err != nil {
			return Result{}, err
		}
	}
	env, err := r.env(spec)
	if err != nil {
		return Result{}, err
	}
	tmp, err := r.files(settings, spec.Role)
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(tmp)

	ctx, cancel := context.WithTimeout(ctx, spec.Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, claude, r.args(spec, tmp)...)
	cmd.Dir = r.Paths.Home
	if spec.Dir != "" {
		cmd.Dir = spec.Dir
	}
	cmd.Env = env
	cmd.Stdin = strings.NewReader(spec.Prompt)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = 2 * time.Second
	inGroup(cmd)

	start := r.now()
	began := time.Now()
	runErr := cmd.Run()
	killGroup(cmd) // nothing the run started outlives it
	took := time.Since(began)

	res, parseErr := parse(stdout.Bytes())
	res.Took = took
	if err := recordCost(r.Paths, start, spec.Kind, spec.AnswersPerson, res.CostUSD, took); err != nil {
		return res, fmt.Errorf("recording the cost: %w", err)
	}
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return res, fmt.Errorf("%w after %s", ErrTimeout, spec.Timeout)
	case parseErr != nil:
		return res, fmt.Errorf("%w: %v; %s", parseErr, runErr, tail(stderr.String(), 1000))
	}
	return res, nil
}

// files writes the settings and the role's prompt where no run can change them.
func (r *Runner) files(s Settings, role Role) (string, error) {
	dir := filepath.Join(r.Paths.State, "runs")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp(dir, "run-")
	if err != nil {
		return "", err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err == nil {
		err = os.WriteFile(filepath.Join(tmp, "settings.json"), b, 0o600)
	}
	if err == nil {
		err = os.WriteFile(filepath.Join(tmp, "prompt.md"), []byte(prompt.For(string(role))), 0o600)
	}
	if err != nil {
		os.RemoveAll(tmp)
		return "", err
	}
	return tmp, nil
}

func (r *Runner) args(s Spec, tmp string) []string {
	mode := "default"
	if s.Auto {
		mode = "auto"
	}
	a := []string{
		"-p",
		"--settings", filepath.Join(tmp, "settings.json"),
		"--setting-sources", "",
		"--permission-mode", mode,
		"--max-turns", strconv.Itoa(s.MaxTurns),
	}
	if s.Budget > 0 {
		a = append(a, "--max-budget-usd", strconv.FormatFloat(s.Budget, 'f', 2, 64))
	}
	a = append(a,
		"--output-format", "json",
		"--append-system-prompt-file", filepath.Join(tmp, "prompt.md"),
	)
	switch s.Session.Mode {
	case NoSession:
		a = append(a, "--no-session-persistence")
	case NewSession:
		a = append(a, "--session-id", s.Session.ID)
	case Resume:
		a = append(a, "--resume", s.Session.ID)
	}
	if model := s.Model; model != "" {
		a = append(a, "--model", model)
	} else if model := r.Config.Model(s.Kind); model != "" {
		a = append(a, "--model", model)
	}
	if !s.Connectors {
		a = append(a, "--strict-mcp-config")
	}
	if s.MCPConfig != "" {
		a = append(a, "--mcp-config", s.MCPConfig)
	}
	if s.PromptTool != "" {
		a = append(a, "--permission-prompt-tool", s.PromptTool)
	}
	if s.Auto {
		return a // every built-in tool, nothing allowed by name: auto mode decides
	}
	// The variadic flags come last: each takes the values up to the next flag.
	a = append(a, "--tools", strings.Join(s.Tools, ","))
	if len(s.Allow) > 0 {
		a = append(a, "--allowedTools")
		a = append(a, s.Allow...)
	}
	return a
}

// env is the engine's environment, marked as a run's. A reader's Claude Code keeps its
// configuration and transcripts in a folder of its own, out of every run's reach (I14); that
// folder holds no login, so the reader gets the token the person saved for readers.
func (r *Runner) env(s Spec) ([]string, error) {
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if engineEnv[k] || s.Env[k] != "" {
			continue
		}
		if s.Role.OwnConfig() && k == "CLAUDE_CONFIG_DIR" {
			continue
		}
		// An agent runs commands: none of your credentials reach them (I18). Nor her shell's
		// (I23), but the login of her own Claude Code. Not through Claude Code's scrub
		// (CLAUDE_CODE_SUBPROCESS_ENV_SCRUB): with it, the sandbox let a command write anywhere in
		// the home folder (docs/security.md § 9).
		// In auto mode, her shell is the person's, as in their own conversation: nothing is dropped.
		if s.Role == Agent && Credential(k) || s.Role == Operator && !s.Auto && Credential(k) && !claudeLogin[k] {
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "ASSISTANT_RUN=1",
		"CLAUDE_CODE_DISABLE_AUTO_MEMORY=1", // as well as the setting (I14)
		"MCP_TOOL_TIMEOUT="+strconv.Itoa(int(MCPToolTimeout/time.Millisecond)))
	if s.Connectors || s.Auto {
		// Claude Code starts the first turn without waiting for the account's connectors: the run
		// would have none of its tools, and a model may then say it did what it could not.
		env = append(env, "MCP_CONNECTION_NONBLOCKING=0")
	}
	for k, v := range s.Env {
		if !envName.MatchString(k) || engineEnv[k] || claudeLogin[k] || k == "CLAUDE_CONFIG_DIR" {
			return nil, fmt.Errorf("a run cannot set %q", k)
		}
		env = append(env, k+"="+v)
	}
	if !s.Role.OwnConfig() {
		return env, nil
	}
	if err := pruneTranscripts(r.Paths.Transcripts, r.now()); err != nil {
		return nil, err
	}
	env = append(env, "CLAUDE_CONFIG_DIR="+r.Paths.Transcripts)
	for _, k := range []string{"CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN"} {
		if v := os.Getenv(k); v != "" {
			if s.Role == Agent {
				env = append(env, k+"="+v) // dropped above with the other credentials
			}
			return env, nil
		}
	}
	tok, err := os.ReadFile(r.Paths.Token)
	if err != nil {
		return nil, fmt.Errorf("a reader has its own Claude Code configuration and needs a token: run `claude setup-token` and save it in %s (%w)", r.Paths.Token, err)
	}
	return append(env, "CLAUDE_CODE_OAUTH_TOKEN="+strings.TrimSpace(string(tok))), nil
}

var (
	envName     = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)
	credential  = regexp.MustCompile(`TOKEN|SECRET|PASSWORD|PASSWD|PASSPHRASE|CREDENTIAL|API_KEY|PRIVATE_KEY|AUTH`)
	claudeLogin = map[string]bool{"CLAUDE_CODE_OAUTH_TOKEN": true, "ANTHROPIC_API_KEY": true, "ANTHROPIC_AUTH_TOKEN": true}
)

// Credential says whether a variable of the environment may carry a credential, or reach one: an
// agent's commands get none of them. The variables of git and gh that point to a configuration
// are dropped too: the engine gives an agent its own.
func Credential(k string) bool {
	if credential.MatchString(strings.ToUpper(k)) {
		return true
	}
	for _, p := range []string{"AWS_", "AZURE_", "GOOGLE_", "GCLOUD_", "CLOUDSDK_", "GIT_", "GH_", "GITHUB_", "GLAB_", "GITLAB_", "NPM_CONFIG_", "DOCKER_", "KUBECONFIG", "VAULT_"} {
		if strings.HasPrefix(k, p) {
			return true
		}
	}
	switch k {
	case "SSH_AUTH_SOCK", "SSH_AGENT_PID", "GPG_AGENT_INFO", "GNUPGHOME", "DBUS_SESSION_BUS_ADDRESS", "NETRC", "PASSWORD_STORE_DIR":
		return true
	}
	return false
}

// engineEnv are the variables the engine sets itself, whatever it inherited.
var engineEnv = map[string]bool{"ASSISTANT_RUN": true, "CLAUDE_CODE_DISABLE_AUTO_MEMORY": true, "MCP_TOOL_TIMEOUT": true, "MCP_CONNECTION_NONBLOCKING": true}

// pruneTranscripts deletes what reader runs left in their configuration folder more than
// TranscriptDays ago, except the folder's own login and settings.
func pruneTranscripts(dir string, now time.Time) error {
	limit := now.AddDate(0, 0, -TranscriptDays)
	keep := map[string]bool{".credentials.json": true, ".claude.json": true, "settings.json": true}
	return filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if d.IsDir() || filepath.Dir(path) == dir && keep[d.Name()] {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.ModTime().Before(limit) {
			return os.Remove(path)
		}
		return nil
	})
}

type output struct {
	Type      string  `json:"type"`
	IsError   bool    `json:"is_error"`
	Result    string  `json:"result"`
	SessionID string  `json:"session_id"`
	Cost      float64 `json:"total_cost_usd"`
	Turns     int     `json:"num_turns"`
}

func parse(b []byte) (Result, error) {
	b = bytes.TrimSpace(b)
	if len(b) == 0 {
		return Result{IsError: true}, fmt.Errorf("%w: no output", ErrMalformed)
	}
	var o output
	if err := json.Unmarshal(b, &o); err != nil || o.Type != "result" {
		return Result{IsError: true, Text: tail(string(b), 2000)}, ErrMalformed
	}
	return Result{Text: o.Result, IsError: o.IsError, SessionID: o.SessionID, CostUSD: o.Cost, Turns: o.Turns}, nil
}

func tail(s string, n int) string {
	if len(s) > n {
		return "…" + s[len(s)-n:]
	}
	return s
}
