package run

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mattboll/hocus-ada/internal/fakeclaude"
	"github.com/mattboll/hocus-ada/internal/home"
)

func paths(t *testing.T) home.Paths {
	t.Helper()
	fakeclaude.Isolate(t)
	p, err := home.For(filepath.Join(t.TempDir(), "assistant"), "0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestEveryRoleStandsOnTheFloor(t *testing.T) {
	p := paths(t)
	user, _ := os.UserHomeDir()
	for _, role := range Roles {
		t.Run(string(role), func(t *testing.T) {
			ss := SettingsSpec{Role: role}
			if role.checked() {
				ss.Hook = "/engine hook-resource /home sheet"
			}
			s, err := Build(p, ss)
			if err != nil {
				t.Fatal(err)
			}
			if (s.Hooks != nil) != role.checked() {
				t.Errorf("hooks: %+v", s.Hooks)
			}
			if b, _ := json.Marshal(s); !strings.Contains(string(b), `"autoMemoryEnabled":false`) {
				t.Error("automatic memory is not turned off") // I14
			}
			deny := s.Permissions.Deny
			must := []string{
				"ListAgents", "SendMessage", // I11
				"Read(/" + filepath.Join(user, ".ssh") + "/**)",
				"Read(/" + filepath.Join(user, ".gnupg") + "/**)",
				"Read(/" + filepath.Join(user, ".netrc") + ")",
				"Read(/" + filepath.Join(user, ".claude", ".credentials.json") + ")",
				"Read(/" + p.DoorConfig + "/**)",
				"Read(/" + p.Browser + "/**)",
				"Read(/" + p.Outside + "/**)", "Edit(/" + p.Outside + "/**)", // I14
				"Read(/" + p.Transcripts + "/**)",
				"Read(/" + filepath.Join(p.State, DraftsDir) + "/**)",                 // readers' drafts (I2)
				"Edit(/" + p.Home + "/config.json)", "Edit(/" + p.Home + "/mcp.json)", // I10
				"Edit(/" + p.Home + "/connectors.json)", "Edit(/" + p.Home + "/.claude/**)",
				"Edit(/" + p.Home + "/journal/**)", "Edit(/" + p.Home + "/registry/**)",
				"Edit(/" + p.Home + "/settings/**)", "Edit(/" + p.Home + "/memory/skills/**)",
				"Edit(/" + p.Home + "/memory/lists/**)", "Edit(/" + p.Home + "/.git/**)",
				"Edit(/" + p.State + "/**)",
				"Edit(/" + p.Engine + ")",        // I21
				"Edit(/" + p.Home + "/inbox/**)", // what the person sent, which a draft may attach
			}
			for _, m := range must {
				if !slices.Contains(deny, m) {
					t.Errorf("deny lacks %s", m)
				}
			}
			inbox := "Read(/" + filepath.Join(p.Home, "inbox") + "/**)"
			if slices.Contains(deny, inbox) != (role == Operator || role == Dream) {
				t.Errorf("inbox denied: %v", slices.Contains(deny, inbox))
			}
			if hasAgent := slices.Contains(deny, "Agent"); hasAgent == role.IsReader() {
				t.Errorf("Agent denied: %v, for a role that is a reader: %v", hasAgent, role.IsReader())
			}
			sb := s.Sandbox
			if !sb.Enabled || !sb.FailIfUnavailable || sb.AllowUnsandboxedCommands {
				t.Errorf("sandbox options: %+v", sb)
			}
			for _, d := range []string{p.Outside, p.Transcripts, p.Engine, p.State, filepath.Join(p.Home, "journal"), filepath.Join(p.Home, ".claude"), filepath.Join(p.Home, "inbox")} {
				if !slices.Contains(sb.Filesystem.DenyWrite, d) {
					t.Errorf("sandbox denyWrite lacks %s", d)
				}
			}
			for _, d := range []string{p.Outside, p.Transcripts, p.DoorConfig, filepath.Join(user, ".ssh"), filepath.Join(p.State, DraftsDir)} {
				if !slices.Contains(sb.Filesystem.DenyRead, d) {
					t.Errorf("sandbox denyRead lacks %s", d)
				}
			}
			if s.Permissions.DefaultMode != "default" || s.Permissions.DisableBypassPermissionsMode != "disable" {
				t.Errorf("permission mode: %+v", s.Permissions)
			}
			b, _ := json.Marshal(s)
			if strings.Contains(string(b), "bypassPermissions") || strings.Contains(string(b), "null") {
				t.Errorf("settings: %s", b)
			}
		})
	}
}

func TestPermissionRulesAreAbsolute(t *testing.T) {
	p := paths(t)
	s, err := Build(p, SettingsSpec{Role: Operator})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range s.Permissions.Deny {
		if i := strings.IndexByte(d, '('); i >= 0 && !strings.HasPrefix(d[i+1:], "//") {
			t.Errorf("%s: a single slash would be relative to the settings file", d)
		}
	}
	for _, d := range append(s.Sandbox.Filesystem.DenyRead, s.Sandbox.Filesystem.DenyWrite...) {
		if strings.HasPrefix(d, "//") || !filepath.IsAbs(d) {
			t.Errorf("sandbox path %s is not a plain absolute path", d)
		}
	}
}

func TestNoAllowRuleTouchesTheFloor(t *testing.T) {
	p := paths(t)
	refused := []struct {
		role Role
		rule string
	}{
		{Operator, "ListAgents"},
		{Reader, "SendMessage"},
		{Operator, "Agent"},
		{Dream, "Agent"},
		{Operator, "Edit(/" + p.Home + "/config.json)"},
		{Operator, "Edit(/" + p.Home + "/memory/skills/**)"},
		{Operator, "Edit(memory/lists/x.md)"},
		{Operator, "Edit(./journal/**)"},
		{Operator, "Edit(/" + p.Home + "/.claude/settings.json)"},
		{Dream, "Read(/" + p.Outside + "/**)"},
		{Reader, "Read(/" + p.Transcripts + "/x)"},
		{WebReader, "Read(~/.ssh/**)"},
		{Operator, "Read(~/.claude/.credentials.json)"},
		{Operator, "Edit(/" + p.Engine + ")"},
		{Operator, "Edit(/etc/x)"},              // ambiguous single slash
		{Operator, "Edit(/" + p.Home + "/*/x)"}, // a glob that may reach the journal
		{Reader, "Read(~/*.pdf)"},               // a glob that may reach ~/.ssh
		{Operator, "not a rule("},
	}
	for _, r := range refused {
		if _, err := Build(p, SettingsSpec{Role: r.role, Allow: []string{r.rule}}); err == nil {
			t.Errorf("%s: %s was allowed", r.role, r.rule)
		}
	}
	accepted := []struct {
		role Role
		rule string
	}{
		{Operator, "Read(/" + p.Home + "/**)"},
		{Operator, "Edit(/" + p.Home + "/memory/**)"}, // broader: the floor denies its protected parts
		{Operator, "Read(/" + p.Home + "/config.json)"},
		{Reader, "Agent"},
		{WebReader, "WebFetch"},
		{WebReader, "WebFetch(domain:shop.example)"},
		{Reader, "Read(~/Downloads/*.pdf)"},
		{Operator, "Grep"},
		{Operator, "mcp__assistant__read"},
	}
	for _, r := range accepted {
		if _, err := Build(p, SettingsSpec{Role: r.role, Allow: []string{r.rule}}); err != nil {
			t.Errorf("%s: %s was refused: %v", r.role, r.rule, err)
		}
	}
	if _, err := Build(p, SettingsSpec{Role: "admin"}); err == nil {
		t.Error("an unknown role was accepted")
	}
}

func TestTheAgentsFloor(t *testing.T) {
	p := paths(t)
	project := t.TempDir()
	s, err := Build(p, SettingsSpec{Role: Agent, AllowedDomains: []string{"github.com"},
		Allow: []string{"Read(/" + project + "/**)", "Edit(/" + project + "/**)", "Bash(go test:*)"}})
	if err != nil {
		t.Fatal(err)
	}
	deny := s.Permissions.Deny
	for _, d := range []string{"Agent", "ListAgents", "SendMessage", "Read(/" + p.Home + "/**)", "Read(/" + p.State + "/**)", "Read(/" + p.Outside + "/**)"} {
		if !slices.Contains(deny, d) {
			t.Errorf("an agent is not denied %s", d)
		}
	}
	if s.Sandbox.AutoAllowBashIfSandboxed || !s.Sandbox.Enabled || !s.Sandbox.FailIfUnavailable {
		t.Errorf("sandbox: %+v", s.Sandbox)
	}
	for _, d := range []string{p.Home, p.State} {
		if !slices.Contains(s.Sandbox.Filesystem.DenyRead, d) {
			t.Errorf("the sandbox lets an agent read %s", d)
		}
	}
	if !slices.Equal(s.Sandbox.Network.AllowedDomains, []string{"github.com"}) {
		t.Errorf("network: %v", s.Sandbox.Network)
	}
	user, _ := os.UserHomeDir()
	for _, a := range []string{"Read(/" + p.Home + "/memory/**)", "Edit(/" + filepath.Join(user, ".ssh") + "/**)"} {
		if _, err := Build(p, SettingsSpec{Role: Agent, Allow: []string{a}}); err == nil {
			t.Errorf("an agent may %s", a)
		}
	}
	if op, _ := Build(p, SettingsSpec{Role: Operator}); !op.Sandbox.AutoAllowBashIfSandboxed {
		t.Error("the operator's sandboxed commands now ask")
	}
}

func TestAnAgentsEnvironment(t *testing.T) {
	p := paths(t)
	os.MkdirAll(p.Home, 0o700)
	os.MkdirAll(filepath.Dir(p.Token), 0o700)
	os.WriteFile(p.Token, []byte("reader-token\n"), 0o600)
	for _, k := range []string{"CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
	t.Setenv("GH_TOKEN", "yours")
	t.Setenv("GITHUB_TOKEN", "yours")
	t.Setenv("SSH_AUTH_SOCK", "/run/agent.sock")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "yours")
	t.Setenv("GIT_CONFIG_GLOBAL", "/home/you/.gitconfig")
	t.Setenv("LANG", "C.UTF-8")
	dir := t.TempDir()
	extra, err := AgentGit(dir, "project-token")
	if err != nil {
		t.Fatal(err)
	}
	r := &Runner{Paths: p}
	env, err := r.env(Spec{Role: Agent, Env: extra})
	if err != nil {
		t.Fatal(err)
	}
	get := func(k string) []string {
		var out []string
		for _, kv := range env {
			if strings.HasPrefix(kv, k+"=") {
				out = append(out, kv[len(k)+1:])
			}
		}
		return out
	}
	for k, want := range map[string]string{"GH_TOKEN": "project-token", "GH_CONFIG_DIR": filepath.Join(dir, "gh"),
		"GIT_CONFIG_GLOBAL": filepath.Join(dir, "gitconfig"), "CLAUDE_CONFIG_DIR": p.Transcripts,
		"CLAUDE_CODE_OAUTH_TOKEN": "reader-token", "LANG": "C.UTF-8"} {
		if got := get(k); len(got) != 1 || got[0] != want {
			t.Errorf("%s: %v, want %s", k, got, want)
		}
	}
	for _, k := range []string{"GITHUB_TOKEN", "SSH_AUTH_SOCK", "AWS_SECRET_ACCESS_KEY"} {
		if len(get(k)) != 0 {
			t.Errorf("%s reaches an agent", k)
		}
	}
	cfg, _ := os.ReadFile(filepath.Join(dir, "gitconfig"))
	if !strings.Contains(string(cfg), "helper =\n") || !strings.Contains(string(cfg), "password=$GH_TOKEN") {
		t.Errorf("gitconfig:\n%s", cfg)
	}
	if _, err := r.env(Spec{Role: Agent, Env: map[string]string{"CLAUDE_CONFIG_DIR": "/tmp"}}); err == nil {
		t.Error("a run set its own configuration folder")
	}
	// Her run has a shell: no credential of yours reaches it either, the rest does (I23). A run
	// without a shell keeps your environment.
	if env, _ := r.env(Spec{Role: Operator}); slices.Contains(env, "GH_TOKEN=yours") || slices.Contains(env, "SSH_AUTH_SOCK=/run/agent.sock") ||
		!slices.Contains(env, "LANG=C.UTF-8") {
		t.Errorf("her run's environment: %v", env)
	}
	if env, _ := r.env(Spec{Role: Dream}); !slices.Contains(env, "GH_TOKEN=yours") {
		t.Error("a run without a shell lost your environment")
	}
}

func TestAnAgentsGitGivesTheProjectsToken(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	extra, err := AgentGit(dir, "project-token")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("git", "credential", "fill")
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir}
	for k, v := range extra {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	cmd.Stdin = strings.NewReader("protocol=https\nhost=github.com\n\n")
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "username=x-access-token\n") || !strings.Contains(string(out), "password=project-token\n") {
		t.Errorf("git credential fill: %v\n%s", err, out)
	}
}

func TestWhoHasAHook(t *testing.T) {
	p := paths(t)
	for _, r := range []Role{Exiter} {
		if _, err := Build(p, SettingsSpec{Role: r}); err == nil {
			t.Errorf("%s without its hook", r)
		}
	}
	// The operator's and the dream's calls are checked by the mark (docs/architecture.md § 3.2);
	// no other role's.
	for _, r := range Roles {
		_, err := Build(p, SettingsSpec{Role: r, Hook: "/x"})
		if want := r.checked() || r == Operator || r == Dream; (err == nil) != want {
			t.Errorf("%s with a hook: %v", r, err)
		}
	}
	s, err := Build(p, SettingsSpec{Role: Exiter, Hook: "'/engine' hook-exit '/home' p-1", Allow: []string{"mcp__sheets__append_values"}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(s)
	if !strings.Contains(string(b), `"hooks":{"PreToolUse":[{"matcher":"*","hooks":[{"type":"command","command":"'/engine' hook-exit '/home' p-1","timeout":30}]}]}`) {
		t.Errorf("%s", b)
	}
}

// An agent of a group on two forges gets each host's token, through git, gh and glab (#108).
func TestAgentGitOnTwoForges(t *testing.T) {
	dir := t.TempDir()
	env, err := AgentGit(dir, "", Cred{Host: "github.com", Forge: "github", Token: "ghp_A"},
		Cred{Host: "gitlab.example.org", Forge: "gitlab", Token: "glpat_B"})
	if err != nil {
		t.Fatal(err)
	}
	if env["GH_TOKEN"] != "ghp_A" || env["GITLAB_HOST"] != "gitlab.example.org" || env["GITLAB_TOKEN"] != "glpat_B" ||
		env["GLAB_CONFIG_DIR"] != filepath.Join(dir, "glab") {
		t.Errorf("env: %v", env)
	}
	cfg, _ := os.ReadFile(env["GIT_CONFIG_GLOBAL"])
	for _, want := range []string{"[credential]\n\thelper =\n[credential \"https://github.com\"]", "username=x-access-token && echo password=$ASSISTANT_TOKEN_0",
		"[credential \"https://gitlab.example.org\"]\n\thelper =\n", "username=oauth2 && echo password=$ASSISTANT_TOKEN_1"} {
		if !strings.Contains(string(cfg), want) {
			t.Errorf("gitconfig lacks %q:\n%s", want, cfg)
		}
	}
	if strings.Contains(string(cfg), "ghp_A") || strings.Contains(string(cfg), "glpat_B") {
		t.Error("a token in the git configuration")
	}
	if yml, _ := os.ReadFile(filepath.Join(dir, "glab", "config.yml")); !strings.Contains(string(yml), "gitlab.example.org:\n        token: \"glpat_B\"") {
		t.Errorf("glab: %s", yml)
	}
	for _, bad := range []Cred{{Host: "github.com", Token: "a b"}, {Host: "not a host", Token: "x"}, {Host: "h.org", Token: "x\"y"}} {
		if _, err := AgentGit(t.TempDir(), "", bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}

// Her shell has no network, and writes neither her memory nor her rules; other roles keep the
// network their role needs (I23).
func TestHerShellsSandbox(t *testing.T) {
	p := paths(t)
	if _, err := Build(p, SettingsSpec{Role: Operator, AllowedDomains: []string{"example.org"}}); err == nil {
		t.Error("her run was given network")
	}
	given := "/srv/shared/docs"
	s, err := Build(p, SettingsSpec{Role: Operator,
		Allow: []string{"Bash", "Read(/" + p.Home + "/**)", "Read(/" + given + "/**)", "Edit(/" + p.Home + "/memory/**)"},
		Deny:  []string{"Read(/" + given + "/**/.env)", "mcp__mail__pay"}})
	if err != nil {
		t.Fatal(err)
	}
	sb := s.Sandbox
	// It reads what her file tools read, and none of the people's folders but those.
	if !slices.Equal(sb.Filesystem.AllowRead, []string{p.Home, given}) {
		t.Errorf("her shell reads %v", sb.Filesystem.AllowRead)
	}
	for _, r := range []string{"/home", "/mnt", "/media", "/srv", "/run/user", given + "/**/.env", filepath.Join(p.Home, "inbox")} {
		if !slices.Contains(sb.Filesystem.DenyRead, r) {
			t.Errorf("her shell may read %s: %v", r, sb.Filesystem.DenyRead)
		}
	}
	if !sb.Enabled || sb.AllowUnsandboxedCommands || !sb.FailIfUnavailable || len(sb.Network.AllowedDomains) != 0 {
		t.Errorf("sandbox: %+v", sb)
	}
	for _, w := range []string{filepath.Join(p.Home, "memory"), filepath.Join(p.Home, "settings"), filepath.Join(p.Home, "journal"), p.State} {
		if !slices.Contains(sb.Filesystem.DenyWrite, w) {
			t.Errorf("her shell may write %s", w)
		}
	}
	if len(sb.Filesystem.AllowWrite) != 0 {
		t.Errorf("her shell writes %v", sb.Filesystem.AllowWrite)
	}
	// A folder given for writing: her shell writes it, not what looks like a secret in it, nor one
	// too big to keep a copy of (#23).
	big := "/srv/shared/photos"
	s, err = Build(p, SettingsSpec{Role: Operator, ShellNoWrite: []string{big},
		Allow: []string{"Bash", "Read(/" + p.Home + "/**)", "Read(/" + given + "/**)", "Edit(/" + given + "/**)", "Edit(/" + big + "/**)", "Edit(/" + p.Home + "/memory/**)"},
		Deny:  []string{"Read(/" + given + "/**/.env)", "Edit(/" + given + "/**/.env)"}})
	if err != nil {
		t.Fatal(err)
	}
	fs := s.Sandbox.Filesystem
	if !slices.Equal(fs.AllowWrite, []string{given, big}) {
		t.Errorf("her shell writes %v", fs.AllowWrite)
	}
	for _, w := range []string{big, given + "/**/.env", filepath.Join(p.Home, "memory")} {
		if !slices.Contains(fs.DenyWrite, w) {
			t.Errorf("her shell may write %s: %v", w, fs.DenyWrite)
		}
	}
	if _, err := Build(p, SettingsSpec{Role: Agent, ShellNoWrite: []string{big}}); err == nil {
		t.Error("an agent given folders not to write")
	}
	if w, err := Build(p, SettingsSpec{Role: WebReader, AllowedDomains: []string{"example.org"}}); err != nil || w.Sandbox.Network.AllowedDomains[0] != "example.org" ||
		slices.Contains(w.Sandbox.Filesystem.DenyWrite, filepath.Join(p.Home, "memory")) || len(w.Sandbox.Filesystem.AllowRead) != 0 ||
		slices.Contains(w.Sandbox.Filesystem.DenyRead, "/home") {
		t.Errorf("a web reader: %+v %v", w.Sandbox, err)
	}
}

// Claude Code ignores a settings file it cannot validate, its hooks included: no list of the
// settings of a run in auto mode is null.
func TestAutoSettingsHaveNoNull(t *testing.T) {
	for _, s := range []Settings{AutoSettings("", ""), AutoSettings("b", "a")} {
		b, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "null") {
			t.Errorf("a null in %s", b)
		}
	}
}
