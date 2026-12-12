// Package forge reads where a repository lives: its origin's forge, host and path. github.com is
// GitHub, any other host GitLab.
package forge

import (
	"context"
	"fmt"
	"net/url"
	"os/exec"
	"regexp"
	"strings"
)

// The forges the engine knows.
const (
	GitHub = "github"
	GitLab = "gitlab"
)

var (
	hostRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+(:[0-9]{1,5})?$`)
	repoRE = regexp.MustCompile(`^[A-Za-z0-9_.-]+(/[A-Za-z0-9_.-]+)+$`)
)

// Remote is a project's forge, read from its repository's origin: github.com is GitHub, any other
// host GitLab.
type Remote struct{ Forge, Host, Repo string }

// ParseRemote reads a git remote's URL: https://host/owner/name(.git), git@host:owner/name(.git),
// ssh://git@host(:port)/owner/name(.git).
func ParseRemote(raw string) (Remote, error) {
	raw = strings.TrimSpace(raw)
	var host, path string
	if u, err := url.Parse(raw); err == nil && (u.Scheme == "https" || u.Scheme == "ssh") && u.Host != "" {
		host, path = u.Hostname(), u.Path
	} else if at, rest, ok := strings.Cut(raw, "@"); ok && !strings.Contains(at, "/") {
		h, p, ok := strings.Cut(rest, ":")
		if !ok {
			return Remote{}, fmt.Errorf("%q is not a remote the engine reads", raw)
		}
		host, path = h, p
	} else {
		return Remote{}, fmt.Errorf("%q is not a remote the engine reads", raw)
	}
	host = strings.ToLower(host)
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	if !hostRE.MatchString(host) || !repoRE.MatchString(path) || strings.Contains(path, "..") {
		return Remote{}, fmt.Errorf("%q is not a remote the engine reads", raw)
	}
	forge := GitLab
	if host == "github.com" {
		forge = GitHub
		if strings.Count(path, "/") != 1 {
			return Remote{}, fmt.Errorf("%q is not a GitHub repository", raw)
		}
	}
	return Remote{Forge: forge, Host: host, Repo: path}, nil
}

// RemoteOf reads the origin of the repository at path.
func RemoteOf(ctx context.Context, path string) (Remote, error) {
	out, err := exec.CommandContext(ctx, "git", "-C", path, "remote", "get-url", "origin").Output()
	if err != nil {
		return Remote{}, fmt.Errorf("the project has no origin the engine can read: %w", err)
	}
	return ParseRemote(string(out))
}

// ValidHost says whether h is a host's name the engine reads (a port allowed).
func ValidHost(h string) bool { return hostRE.MatchString(h) }
