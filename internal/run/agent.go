package run

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/mattboll/hocus-ada/internal/forge"
)

// Cred is a forge host's token, for an agent whose project lives on several forges or on GitLab.
type Cred struct{ Host, Forge, Token string }

// AgentGit writes in dir, a folder of the run's own outside her folder and the engine's state,
// the git, gh and glab configuration of an agent: your name and email for its commits, and a
// credential helper that gives the project's token, read from the environment: token for any
// host, or each host's own (#108). It returns the variables that point git, gh and glab to it and
// give the tokens: none reaches your login (I18).
func AgentGit(dir, token string, hosts ...Cred) (map[string]string, error) {
	if token == "" && len(hosts) == 0 {
		return nil, fmt.Errorf("a project's token is one word")
	}
	word := func(t string) bool { return t != "" && !strings.ContainsAny(t, " \t\r\n\"\\'$`") }
	if token != "" && !word(token) {
		return nil, fmt.Errorf("a project's token is one word")
	}
	for _, h := range hosts {
		if !word(h.Token) || !forge.ValidHost(h.Host) {
			return nil, fmt.Errorf("a forge's token is one word, for a host's name")
		}
	}
	gh, glab := filepath.Join(dir, "gh"), filepath.Join(dir, "glab")
	for _, d := range []string{gh, glab} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, err
		}
	}
	var cfg strings.Builder
	name, email := gitGlobal("user.name"), gitGlobal("user.email")
	if name != "" || email != "" {
		cfg.WriteString("[user]\n")
		if name != "" {
			fmt.Fprintf(&cfg, "\tname = %s\n", quoteGit(name))
		}
		if email != "" {
			fmt.Fprintf(&cfg, "\temail = %s\n", quoteGit(email))
		}
	}
	env := map[string]string{
		"GH_CONFIG_DIR":       gh,
		"GH_PROMPT_DISABLED":  "1",
		"GLAB_CONFIG_DIR":     glab,
		"NO_PROMPT":           "1",
		"GIT_CONFIG_NOSYSTEM": "1",
		"GIT_TERMINAL_PROMPT": "0",
	}
	// An empty helper first: no helper of yours is used, only these.
	cfg.WriteString("[credential]\n\thelper =\n")
	if token != "" {
		cfg.WriteString("\thelper = \"!f() { test \\\"$1\\\" = get && echo username=x-access-token && echo password=$GH_TOKEN; }; f\"\n")
		env["GH_TOKEN"] = token
	}
	var glabHosts strings.Builder
	var gitlab []Cred
	for i, h := range hosts {
		v := fmt.Sprintf("ASSISTANT_TOKEN_%d", i)
		env[v] = h.Token
		user := "oauth2" // GitLab's, for any token
		if h.Forge == "github" {
			user = "x-access-token"
		}
		fmt.Fprintf(&cfg, "[credential \"https://%s\"]\n\thelper =\n\thelper = \"!f() { test \\\"$1\\\" = get && echo username=%s && echo password=$%s; }; f\"\n", h.Host, user, v)
		switch h.Forge {
		case "github":
			env["GH_TOKEN"] = h.Token
		case "gitlab":
			gitlab = append(gitlab, h)
			fmt.Fprintf(&glabHosts, "    %s:\n        token: %q\n        api_protocol: https\n        git_protocol: https\n", h.Host, h.Token)
		}
	}
	if len(gitlab) > 0 {
		yml := "check_update: false\nno_prompt: true\nhosts:\n" + glabHosts.String()
		if err := os.WriteFile(filepath.Join(glab, "config.yml"), []byte(yml), 0o600); err != nil {
			return nil, err
		}
	}
	// glab on a bare path goes to one host: the project's one GitLab host.
	if len(gitlab) == 1 {
		env["GITLAB_HOST"], env["GITLAB_TOKEN"] = gitlab[0].Host, gitlab[0].Token
	}
	path := filepath.Join(dir, "gitconfig")
	if err := os.WriteFile(path, []byte(cfg.String()), 0o600); err != nil {
		return nil, err
	}
	env["GIT_CONFIG_GLOBAL"] = path
	return env, nil
}

// gitGlobal reads a value of your global git configuration; "" when there is none.
func gitGlobal(key string) string {
	out, err := exec.Command("git", "config", "--global", "--get", key).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// quoteGit writes a value for a git configuration file.
func quoteGit(s string) string {
	s = strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "\n", " ").Replace(s)
	return "\"" + s + "\""
}
