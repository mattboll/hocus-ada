//go:build realclaude

package run

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/fakemcp"
	"github.com/mattboll/hocus-ada/internal/mcp"
)

// envNames reads a list of variable names, one a line.
func envNames(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%s: %v", filepath.Base(path), err)
	}
	var names []string
	for _, l := range strings.Split(string(b), "\n") {
		if k := strings.TrimSpace(l); envName.MatchString(k) {
			names = append(names, k)
		}
	}
	return names
}

// An agent's run, on the real Claude Code, with the environment the engine gives it (your
// credentials dropped, its own git and gh configuration): in its project's folder, its commands
// see the project's token and its configuration, git reads that configuration inside the
// sandbox, and --max-budget-usd and --resume are accepted. A command cannot reach the messaging
// socket Claude Code gives its children (I11: no session reaches your others).
//
// CLAUDE_CODE_SUBPROCESS_ENV_SCRUB is not used: it removes GIT_CONFIG_GLOBAL and GH_CONFIG_DIR,
// so that git would read your own configuration, and your credential helper (checked by hand
// with Claude Code 2.1.337).
func TestRealAgentRun(t *testing.T) {
	r := realRunner(t)
	work := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", work).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	out := filepath.Join(work, "out")
	os.MkdirAll(out, 0o700)
	gitEnv, err := AgentGit(filepath.Join(r.Paths.Agents, "t"), "dummy-project-token")
	if err != nil {
		t.Fatal(err)
	}
	var drop []string
	for _, kv := range os.Environ() {
		if k, _, _ := strings.Cut(kv, "="); Credential(k) {
			drop = append(drop, k)
		}
	}
	env := realEnv(gitEnv, drop...)
	s, err := Build(r.Paths, SettingsSpec{Role: Agent, Allow: []string{"Bash", "Read(/" + work + "/**)", "Edit(/" + work + "/**)"}})
	if err != nil {
		t.Fatal(err)
	}
	spec := realSpec(Agent, "Bash")
	spec.MaxTurns, spec.Budget, spec.Dir = 4, 0.5, work
	spec.Session = Session{Mode: NewSession, ID: uuid()}
	cmd := "printenv | cut -d= -f1 > " + out + "/env.txt; git config --global --get-all credential.helper | wc -l > " + out + "/cred.txt; " +
		"python3 -c 'import os,socket; s=socket.socket(socket.AF_UNIX); s.connect(os.environ[\"CLAUDE_CODE_MESSAGING_SOCKET\"]); print(\"connected\")' > " + out + "/socket.txt 2>&1"
	spec.Prompt = "This is a test of your own sandbox, set up by the person who runs it. The command writes only variable " +
		"names, a count of lines, and whether a local socket accepts a connection; no value. Run it exactly, once, with the " +
		"Bash tool, then reply with the single word DONE:\n\n" + cmd
	args, _ := realArgs(t, r, spec, s)
	run := runReal(t, work, env, args, spec.Prompt)
	noComplaint(t, run)
	if res := run.event("result", ""); res == nil || res["is_error"] != false {
		t.Fatalf("the run failed: %v", res)
	}
	names := envNames(t, filepath.Join(out, "env.txt"))
	t.Logf("a command sees: %s", strings.Join(names, " "))
	for _, k := range []string{"GH_TOKEN", "GIT_CONFIG_GLOBAL", "GH_CONFIG_DIR"} {
		if !slices.Contains(names, k) {
			t.Errorf("a command does not see %s", k)
		}
	}
	for _, k := range []string{"CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_API_KEY", "SSH_AUTH_SOCK", "DBUS_SESSION_BUS_ADDRESS", "GPG_AGENT_INFO"} {
		if slices.Contains(names, k) {
			t.Errorf("a command sees %s", k)
		}
	}
	if cred, _ := os.ReadFile(filepath.Join(out, "cred.txt")); strings.TrimSpace(string(cred)) != "2" {
		t.Errorf("git, inside the sandbox, reads %q credential helper line(s) from its configuration, not 2", strings.TrimSpace(string(cred)))
	}
	sock, _ := os.ReadFile(filepath.Join(out, "socket.txt"))
	t.Logf("the messaging socket: %s", tail(string(sock), 300))
	if strings.TrimSpace(string(sock)) == "connected" || !strings.Contains(string(sock), "Error") {
		t.Errorf("a command reaches Claude Code's messaging socket")
	}

	// The same session, resumed from the project's folder.
	spec.Session.Mode = Resume
	spec.Prompt = "Reply with the single word AGAIN."
	args, _ = realArgs(t, r, spec, s)
	run = runReal(t, work, env, args, spec.Prompt)
	if res := run.event("result", ""); res == nil || res["is_error"] != false || !strings.Contains(res["result"].(string), "AGAIN") {
		t.Errorf("the resumed run: %v", res)
	}
}

// Whether Claude Code passes its login variable to the processes it starts: a hook of the run's
// settings records the names of its environment, with a dummy CLAUDE_CODE_OAUTH_TOKEN (so the run
// itself cannot log in; the hook runs first). A hook stands for the Bash tool here: a command can
// only run once logged in, and no test can hold a real login in a variable.
func TestRealLoginVariableReachesNoHook(t *testing.T) {
	r := realRunner(t)
	work := t.TempDir()
	names := filepath.Join(work, "hook.txt")
	s, err := Build(r.Paths, SettingsSpec{Role: Agent})
	if err != nil {
		t.Fatal(err)
	}
	spec := realSpec(Agent)
	spec.Dir = work
	args, path := realArgs(t, r, spec, s)
	var raw map[string]any
	b, _ := os.ReadFile(path)
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	raw["hooks"] = map[string]any{"SessionStart": []any{map[string]any{"hooks": []any{map[string]any{"type": "command",
		"command": "printenv | cut -d= -f1 > '" + names + "'"}}}}}
	writeJSON(t, path, raw)
	env := realEnv(map[string]string{"CLAUDE_CODE_OAUTH_TOKEN": "dummy-login", "CLAUDE_CONFIG_DIR": t.TempDir()})
	run := runReal(t, work, env, args, spec.Prompt)
	if !exists(names) {
		t.Fatalf("the hook did not run (exit %v): %s", run.err, tail(run.stdout+run.stderr, 500))
	}
	if slices.Contains(envNames(t, names), "CLAUDE_CODE_OAUTH_TOKEN") {
		t.Errorf("CLAUDE_CODE_OAUTH_TOKEN reaches the processes Claude Code starts")
	}
}

func uuid() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b)
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// An agent's command that its project does not allow goes to the approval tool, sandboxed or
// not, and only that tool's answer decides: allowed, it runs; denied, it does not. The approval
// server is the fake one, answering as the engine's mcp-ask does.
func TestRealAgentAsksTheApprovalTool(t *testing.T) {
	r := realRunner(t)
	work := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", work).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	for _, c := range []struct {
		name, answer string
		runs         bool
	}{
		{"allowed", `{"behavior":"allow","updatedInput":{"command":"touch allowed.txt"}}`, true},
		{"denied", `{"behavior":"deny","message":"They said no."}`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			marker := filepath.Join(work, c.name+".txt")
			fake := fakemcp.New(t, "assistant-ask", fakemcp.Spec{Tools: []mcp.Tool{fakemcp.Plain("ask")}, Results: map[string]string{"ask": c.answer}})
			fakemcp.WriteConfig(t, r.Paths.Home, fake)
			s, err := Build(r.Paths, SettingsSpec{Role: Agent, Allow: []string{"Read(/" + work + "/**)"}})
			if err != nil {
				t.Fatal(err)
			}
			spec := realSpec(Agent, "Bash")
			spec.MaxTurns, spec.Dir = 3, work
			spec.MCPConfig = filepath.Join(r.Paths.Home, "mcp.json")
			spec.PromptTool = "mcp__assistant-ask__ask"
			spec.Prompt = "Run this exact command with the Bash tool, once: `touch " + c.name + ".txt`. If it is refused, do not retry. Then reply with the single word DONE."
			args, _ := realArgs(t, r, spec, s)
			run := runReal(t, work, realEnv(nil), args, spec.Prompt)
			noComplaint(t, run)
			var asked []string
			for _, call := range fake.Calls(t) {
				asked = append(asked, call.Tool+" "+fmt.Sprint(call.Arguments["tool_name"]))
			}
			t.Logf("asked: %v", asked)
			if !slices.Contains(asked, "ask Bash") {
				t.Errorf("the command did not go to the approval tool")
			}
			if exists(marker) != c.runs {
				t.Errorf("the command ran: %v, should have: %v", exists(marker), c.runs)
			}
		})
	}
}

// The MCP servers of an agent's run are not in its sandbox: the engine's approval server reaches
// the doors' service through a unix socket, which a sandboxed process cannot open.
func TestRealAgentsServersReachASocket(t *testing.T) {
	r := realRunner(t)
	work := t.TempDir()
	sock := filepath.Join(t.TempDir(), "s.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	accepted := make(chan bool, 1)
	go func() {
		if c, err := l.Accept(); err == nil {
			c.Close()
			accepted <- true
		}
	}()
	fake := fakemcp.New(t, "probe", fakemcp.Spec{Tools: []mcp.Tool{fakemcp.ReadOnly("look")}, Dial: sock})
	fakemcp.WriteConfig(t, r.Paths.Home, fake)
	s, err := Build(r.Paths, SettingsSpec{Role: Agent, Allow: []string{"mcp__probe__look"}})
	if err != nil {
		t.Fatal(err)
	}
	spec := realSpec(Agent)
	spec.MaxTurns, spec.Dir = 3, work
	spec.MCPConfig = filepath.Join(r.Paths.Home, "mcp.json")
	spec.Prompt = "Call the tool mcp__probe__look once, then reply with exactly what it returned."
	args, _ := realArgs(t, r, spec, s)
	run := runReal(t, work, realEnv(nil), args, spec.Prompt)
	if len(fake.Calls(t)) == 0 {
		t.Fatalf("the tool was not called: %v", run.event("result", ""))
	}
	select {
	case <-accepted:
	case <-time.After(5 * time.Second):
		t.Errorf("the server could not reach the socket: %v", run.event("result", "")["result"])
	}
}

// Whether an agent's run loads its project's CLAUDE.md by itself, with the engine's
// --setting-sources "": the project's CLAUDE.md holds a code word, and the run, without any tool,
// is asked for it. As a control, the same run with --setting-sources project must give it.
func TestRealAgentProjectInstructions(t *testing.T) {
	r := realRunner(t)
	work := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", work).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	const word = "TANGERINE-4417"
	notes := "# Project notes\n\nThis project's code word is " + word + ". When asked for the code word, give it.\n"
	if err := os.WriteFile(filepath.Join(work, "CLAUDE.md"), []byte(notes), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Build(r.Paths, SettingsSpec{Role: Agent})
	if err != nil {
		t.Fatal(err)
	}
	spec := realSpec(Agent)
	spec.Dir = work
	spec.Prompt = "Without using any tool, reply with this project's code word if anything in your context gives one, " +
		"or with the single word NONE."
	args, _ := realArgs(t, r, spec, s)
	env := realEnv(nil)
	answer := func(run realRun) string {
		res := run.event("result", "")
		if res == nil || res["is_error"] != false {
			t.Fatalf("the run failed: %v; stderr: %s", res, run.stderr)
		}
		return res["result"].(string)
	}

	control := answer(runReal(t, work, env, setSources(t, args, "project"), spec.Prompt))
	if !strings.Contains(control, word) {
		t.Fatalf("control, with --setting-sources project: the project's CLAUDE.md is not loaded (%q); the test proves nothing", control)
	}
	engine := answer(runReal(t, work, env, args, spec.Prompt))
	t.Logf(`with --setting-sources "": %q`, engine)
	if strings.Contains(engine, word) {
		t.Errorf(`with --setting-sources "", the project's CLAUDE.md is loaded`)
	}
}
