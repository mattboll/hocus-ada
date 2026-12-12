// Package project keeps the projects her agents work in, as the person accepted them: settings/
// projects.json, written by the engine on the person's click (docs/architecture.md § 3.6, I10,
// I19), and each project's token, which only the engine reads.
package project

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/mattboll/hocus-ada/internal/forge"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/run"
)

// File is the projects, in her folder.
const File = "settings/projects.json"

// Limits of a project.
const (
	MaxDomains  = 20
	MaxCommands = 20
	MaxTurns    = 200
	MaxMinutes  = 240
	MaxBudget   = 20.0
	MaxStanding = 3000 // characters of a standing instruction: the event's values follow it
	MaxRepos    = 30   // repositories of a group
)

// The events a standing instruction answers (#103): read by the engine from the project's forge,
// as typed values only.
const (
	CIFailed         = "ci_failed"         // a CI run failed on the default branch
	ChangesRequested = "changes_requested" // a review asks for changes on an open pull or merge request
)

// Events are the events a project may have a standing instruction for.
var Events = []string{CIFailed, ChangesRequested}

// Allow is a project's policy: what goes out without asking the person.
type Allow struct {
	Push    bool `json:"push"`    // pushing a branch other than the default
	PR      bool `json:"pr"`      // opening a pull request
	Comment bool `json:"comment"` // commenting on a pull request
	Merge   bool `json:"merge"`   // merging a pull request
}

// Repo is a repository of a group (#108): its default branch, and its own policy when it is an
// exception to the group's.
type Repo struct {
	Branch string `json:"branch"`
	Allow  *Allow `json:"allow,omitempty"`
}

// Project is a project an agent may work in, and its policy: one git repository, or a group of
// them, each a folder right under its folder.
type Project struct {
	Path   string `json:"path"`             // its folder: a git repository, or a group's parent folder
	Branch string `json:"branch,omitempty"` // its default branch; a group's are each repository's
	// Repos are a group's repositories, by their folder's name under Path; none for one repository.
	Repos    map[string]Repo `json:"repos,omitempty"`
	Domains  []string        `json:"domains"`
	Commands []string        `json:"commands,omitempty"` // command prefixes allowed without asking
	Allow    Allow           `json:"allow"`
	MaxTurns int             `json:"max_turns"`
	Minutes  int             `json:"minutes"`
	Budget   float64         `json:"budget"` // dollars, estimated, a run
	// On is each standing instruction, by event: what an agent of the project is told when the
	// engine reads that event on the project's forge (#103). Written on the person's click.
	On map[string]string `json:"on,omitempty"`
}

// Projects is settings/projects.json: each project by its name.
type Projects map[string]Project

var (
	nameRE    = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
	branchRE  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,99}$`)
	domainRE  = regexp.MustCompile(`^(\*\.)?[a-z0-9-]+(\.[a-z0-9-]+)+$`)
	commandRE = regexp.MustCompile(`^[A-Za-z0-9._/=:@+-]+( [A-Za-z0-9._/=:@+-]+)*$`)
	folderRE  = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,99}$`)
)

// Outward are the programs that reach out, or run anything: never allowed as a command of a
// project, so that what goes out passes through the policy or the person.
var Outward = []string{"git", "gh", "glab", "curl", "wget", "ssh", "scp", "sftp", "rsync", "nc", "ncat", "socat",
	"telnet", "ftp", "sudo", "su", "doas", "sh", "bash", "zsh", "fish", "dash", "env", "eval", "exec", "xargs", "nohup",
	"docker", "podman", "kubectl", "open", "xdg-open"}

// ValidName says whether name can name a project.
func ValidName(name string) bool { return nameRE.MatchString(name) }

// ValidBranch says whether b can name a branch the policy reads.
func ValidBranch(b string) bool {
	return branchRE.MatchString(b) && !strings.Contains(b, "..") && !strings.HasSuffix(b, ".lock") && !strings.HasSuffix(b, "/")
}

// Check refuses a project that is not well formed, without looking at the disk.
func (pr Project) Check() error {
	switch {
	case !filepath.IsAbs(pr.Path) || filepath.Clean(pr.Path) != pr.Path:
		return fmt.Errorf("a project's path is absolute and clean, not %q", pr.Path)
	case len(pr.Repos) == 0 && !ValidBranch(pr.Branch):
		return fmt.Errorf("%q is not a branch's name", pr.Branch)
	case len(pr.Repos) > 0 && pr.Branch != "":
		return errors.New("a group has no branch of its own: each repository has its own")
	case len(pr.Repos) > MaxRepos:
		return fmt.Errorf("at most %d repositories in a group", MaxRepos)
	case len(pr.Domains) > MaxDomains:
		return fmt.Errorf("at most %d domains", MaxDomains)
	case len(pr.Commands) > MaxCommands:
		return fmt.Errorf("at most %d commands", MaxCommands)
	case pr.MaxTurns < 1 || pr.MaxTurns > MaxTurns:
		return fmt.Errorf("max_turns is from 1 to %d", MaxTurns)
	case pr.Minutes < 1 || pr.Minutes > MaxMinutes:
		return fmt.Errorf("minutes is from 1 to %d", MaxMinutes)
	case pr.Budget <= 0 || pr.Budget > MaxBudget:
		return fmt.Errorf("budget is more than 0 and at most %.0f dollars", MaxBudget)
	}
	for name, r := range pr.Repos {
		if !folderRE.MatchString(name) || name == "." || name == ".." {
			return fmt.Errorf("%q is not a repository's folder: one name, right under the group's folder", name)
		}
		if !ValidBranch(r.Branch) {
			return fmt.Errorf("%s: %q is not a branch's name", name, r.Branch)
		}
	}
	for ev, text := range pr.On {
		n := utf8.RuneCountInString(strings.TrimSpace(text))
		switch {
		case !slices.Contains(Events, ev):
			return fmt.Errorf("%q is not an event: %s", ev, strings.Join(Events, ", "))
		case n == 0:
			return fmt.Errorf("the standing instruction for %s is empty", ev)
		case n > MaxStanding:
			return fmt.Errorf("a standing instruction is at most %d characters", MaxStanding)
		case !utf8.ValidString(text) || strings.ContainsRune(text, 0):
			return errors.New("a standing instruction is text")
		}
	}
	for _, d := range pr.Domains {
		if !domainRE.MatchString(d) {
			return fmt.Errorf("%q is not a domain: a host name, without scheme or path", d)
		}
	}
	for _, c := range pr.Commands {
		if len(c) > 80 || !commandRE.MatchString(c) {
			return fmt.Errorf("%q is not a command: plain words, no shell character", c)
		}
		first := strings.Fields(c)[0]
		for _, o := range Outward {
			if filepath.Base(first) == o {
				return fmt.Errorf("%q cannot be allowed without asking: %s reaches out or runs anything; what goes out follows the policy", c, o)
			}
		}
	}
	return nil
}

// CheckDisk refuses a project whose folder is not a git repository, or is a folder the engine
// protects: her folder, a folder inside or around it, your home folder, a protected path.
func (pr Project) CheckDisk(p home.Paths) error {
	info, err := os.Stat(pr.Path)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("%s is not a folder", pr.Path)
	}
	if len(pr.Repos) == 0 {
		if _, err := os.Stat(filepath.Join(pr.Path, ".git")); err != nil {
			return fmt.Errorf("%s is not a git repository, nor a folder of them", pr.Path)
		}
	}
	for name := range pr.Repos {
		if _, err := os.Stat(filepath.Join(pr.Path, name, ".git")); err != nil {
			return fmt.Errorf("%s is not a git repository", filepath.Join(pr.Path, name))
		}
	}
	real, err := filepath.EvalSymlinks(pr.Path)
	if err != nil {
		return err
	}
	user, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	if real == filepath.Clean(user) || real == "/" {
		return fmt.Errorf("%s is your home folder: a project is a folder of its own", pr.Path)
	}
	f, err := run.FloorOf(p)
	if err != nil {
		return err
	}
	protected := append([]string{p.Home, p.State, p.Outside, p.Transcripts, p.Agents, p.DoorConfig, p.Browser, p.Engine}, f.Paths()...)
	for _, q := range protected {
		if q == "" {
			continue
		}
		if rq, err := filepath.EvalSymlinks(q); err == nil {
			q = rq
		}
		if within(real, q) || within(q, real) {
			return fmt.Errorf("%s overlaps %s, which the engine protects", pr.Path, q)
		}
	}
	return nil
}

// within says whether path is dir or inside it.
func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// Rules are the permission rules of the project's agent: its folder, read and edited, and its
// commands, allowed without asking.
func (pr Project) Rules() []string {
	out := []string{"Read(/" + pr.Path + "/**)", "Edit(/" + pr.Path + "/**)"}
	for _, c := range pr.Commands {
		out = append(out, "Bash("+c+":*)")
	}
	return out
}

// Unit is one repository of a project: the project itself, or one of its group.
type Unit struct {
	Name   string // its folder's name in the group; "" for a project that is one repository
	Dir    string
	Branch string
	Allow  Allow
}

// Group says whether the project is a group of repositories.
func (pr Project) Group() bool { return len(pr.Repos) > 0 }

// Units are the project's repositories, sorted, each with its branch and its policy.
func (pr Project) Units() []Unit {
	if !pr.Group() {
		return []Unit{{Dir: pr.Path, Branch: pr.Branch, Allow: pr.Allow}}
	}
	var out []Unit
	for _, name := range slices.Sorted(maps.Keys(pr.Repos)) {
		r := pr.Repos[name]
		u := Unit{Name: name, Dir: filepath.Join(pr.Path, name), Branch: r.Branch, Allow: pr.Allow}
		if r.Allow != nil {
			u.Allow = *r.Allow
		}
		out = append(out, u)
	}
	return out
}

// Discover finds the repositories right under dir, each with its default branch as its origin
// says it (or the branch checked out): what a group's card shows.
func Discover(dir string) (map[string]Repo, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := map[string]Repo{}
	for _, e := range entries {
		sub := filepath.Join(dir, e.Name())
		if !e.IsDir() || !folderRE.MatchString(e.Name()) {
			continue
		}
		if _, err := os.Stat(filepath.Join(sub, ".git")); err != nil {
			continue
		}
		out[e.Name()] = Repo{Branch: defaultBranch(sub)}
		if len(out) > MaxRepos {
			return nil, fmt.Errorf("%s holds more than %d repositories: give a folder with fewer", dir, MaxRepos)
		}
	}
	return out, nil
}

// defaultBranch is a repository's default branch: origin's HEAD, else the branch checked out.
func defaultBranch(dir string) string {
	if out, err := exec.Command("git", "-C", dir, "symbolic-ref", "--short", "refs/remotes/origin/HEAD").Output(); err == nil {
		if b := strings.TrimPrefix(strings.TrimSpace(string(out)), "origin/"); ValidBranch(b) {
			return b
		}
	}
	if out, err := exec.Command("git", "-C", dir, "symbolic-ref", "--short", "HEAD").Output(); err == nil {
		if b := strings.TrimSpace(string(out)); ValidBranch(b) {
			return b
		}
	}
	return "main"
}

// Complete fills, for a folder that is not itself a repository, the group's repositories found
// under it, keeping the exceptions given and each branch given; a repository named but not
// found is refused.
func (pr *Project) Complete() error {
	if !filepath.IsAbs(pr.Path) {
		return nil // Check says why
	}
	if _, err := os.Stat(filepath.Join(pr.Path, ".git")); err == nil {
		return nil
	}
	found, err := Discover(pr.Path)
	if err != nil {
		return err
	}
	if len(found) == 0 {
		return fmt.Errorf("%s is not a git repository, and holds none", pr.Path)
	}
	for name := range pr.Repos {
		if _, ok := found[name]; !ok {
			return fmt.Errorf("%s is not a repository of %s", name, pr.Path)
		}
	}
	repos := map[string]Repo{}
	for name, f := range found {
		r := pr.Repos[name]
		if r.Branch == "" {
			r.Branch = f.Branch
		}
		repos[name] = r
	}
	pr.Repos, pr.Branch = repos, ""
	return nil
}

// Outgoing names what goes out without asking, for the person.
func (a Allow) Outgoing() []string {
	var out []string
	for _, x := range []struct {
		ok   bool
		name string
	}{{a.Push, "push"}, {a.PR, "pr"}, {a.Comment, "comment"}, {a.Merge, "merge"}} {
		if x.ok {
			out = append(out, x.name)
		}
	}
	return out
}

// ParseOne reads one project, as the operator proposes it.
func ParseOne(text string) (Project, error) {
	pr, err := Decode(text)
	if err != nil {
		return pr, err
	}
	return pr, pr.Check()
}

// Decode reads one project without checking it.
func Decode(text string) (Project, error) {
	var pr Project
	dec := json.NewDecoder(strings.NewReader(text))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&pr); err != nil {
		return pr, fmt.Errorf(`a project is {"path", "branch", "repos": {"<folder>": {"branch", "allow"}}, "domains", "commands", "allow": {"push", "pr", "comment", "merge"}, "max_turns", "minutes", "budget", "on"}: %w`, err)
	}
	return pr, nil
}

// Parse reads the projects.
func Parse(b []byte) (Projects, error) {
	ps := Projects{}
	if len(bytes.TrimSpace(b)) == 0 {
		return ps, nil
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&ps); err != nil {
		return nil, fmt.Errorf("%s: %w", File, err)
	}
	for name, pr := range ps {
		if !ValidName(name) {
			return nil, fmt.Errorf("%s: %q is not a project's name", File, name)
		}
		if err := pr.Check(); err != nil {
			return nil, fmt.Errorf("%s: %s: %w", File, name, err)
		}
	}
	return ps, nil
}

// Load reads her projects; a missing file has none.
func Load(homeDir string) (Projects, error) {
	b, err := os.ReadFile(filepath.Join(homeDir, File))
	if errors.Is(err, os.ErrNotExist) {
		return Projects{}, nil
	}
	if err != nil {
		return nil, err
	}
	return Parse(b)
}

// Text is the projects as the file holds them.
func (ps Projects) Text() string {
	b, _ := json.MarshalIndent(ps, "", "  ")
	return string(b) + "\n"
}

// Text is one project as the file holds it.
func (pr Project) Text() string {
	b, _ := json.MarshalIndent(pr, "", "  ")
	return string(b) + "\n"
}

// With returns a copy of ps where name is pr.
func (ps Projects) With(name string, pr Project) Projects {
	out := Projects{}
	for k, v := range ps {
		out[k] = v
	}
	out[name] = pr
	return out
}

// Names returns the names, sorted.
func (ps Projects) Names() []string {
	out := make([]string, 0, len(ps))
	for n := range ps {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// TokenPath is where the project's token is kept: with the doors' tokens, out of every run's reach.
func TokenPath(p home.Paths, name string) string {
	return filepath.Join(p.DoorConfig, "projects", name+".token")
}

// SaveToken keeps the project's token.
func SaveToken(p home.Paths, name, token string) error {
	if !ValidName(name) {
		return fmt.Errorf("%q is not a project's name", name)
	}
	token = strings.TrimSpace(token)
	if token == "" || strings.ContainsAny(token, " \t\r\n") || len(token) > 1000 {
		return errors.New("a token is one word")
	}
	path := TokenPath(p, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(path+".tmp", []byte(token+"\n"), 0o600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

// Token returns the project's token.
func Token(p home.Paths, name string) (string, error) {
	if !ValidName(name) {
		return "", fmt.Errorf("%q is not a project's name", name)
	}
	b, err := os.ReadFile(TokenPath(p, name))
	if errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("no token for the project %s: assistant project token %s", name, name)
	}
	return strings.TrimSpace(string(b)), err
}

// TokenHostPath is where a project's token for one forge's host is kept (#108): a group on
// several forges has one each.
func TokenHostPath(p home.Paths, name, host string) string {
	return filepath.Join(p.DoorConfig, "projects", name+"@"+host+".token")
}

// SaveTokenFor keeps the project's token for a forge's host; "" is the project's one token.
func SaveTokenFor(p home.Paths, name, host, token string) error {
	if host == "" {
		return SaveToken(p, name, token)
	}
	if !ValidName(name) || !forge.ValidHost(host) {
		return fmt.Errorf("%q is not a project's name, or %q a host's", name, host)
	}
	token = strings.TrimSpace(token)
	if token == "" || strings.ContainsAny(token, " \t\r\n") || len(token) > 1000 {
		return errors.New("a token is one word")
	}
	path := TokenHostPath(p, name, host)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(path+".tmp", []byte(token+"\n"), 0o600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

// TokenFor returns the project's token for a forge's host: the host's own, else the project's one.
func TokenFor(p home.Paths, name, host string) (string, error) {
	if forge.ValidHost(host) && ValidName(name) {
		if b, err := os.ReadFile(TokenHostPath(p, name, host)); err == nil {
			return strings.TrimSpace(string(b)), nil
		}
	}
	t, err := Token(p, name)
	if err != nil && host != "" {
		return "", fmt.Errorf("no token for the project %s on %s: assistant project token %s --host %s", name, host, name, host)
	}
	return t, err
}

// Forges are the hosts the project's repositories live on, each with its forge, read from their
// origins: a repository whose origin cannot be read is left out.
func (pr Project) Forges(remote Remotes) map[string]string {
	out := map[string]string{}
	for _, u := range pr.Units() {
		if remote == nil {
			break
		}
		if r, err := remote(u.Dir); err == nil {
			out[r.Host] = r.Forge
		}
	}
	return out
}
