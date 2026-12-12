package project

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mattboll/hocus-ada/internal/forge"
)

// ErrShell means a command does more than run one program with its words: it chains, redirects,
// substitutes or expands. Such a command is never allowed by the policy.
var ErrShell = errors.New("a command that chains, redirects, substitutes or expands")

// Words reads a shell command as the words of one program, quotes removed. It refuses, quoted or
// not, `$` and a backquote, and, unquoted, `;`, `&`, `|`, `<`, `>`, `(`, `)`, `#`, `*`, `?`, `[`,
// `~`, `{` and a new line: anything the shell would read as more than words.
func Words(cmd string) ([]string, error) {
	var words []string
	var cur strings.Builder
	in, quote := false, rune(0)
	runes := []rune(cmd)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == '$' || r == '`' || r == 0 {
			return nil, ErrShell
		}
		switch {
		case quote == '\'':
			if r == '\'' {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case quote == '"':
			switch r {
			case '"':
				quote = 0
			case '\\':
				if i+1 >= len(runes) {
					return nil, ErrShell
				}
				i++
				if runes[i] == '\n' {
					return nil, ErrShell
				}
				if !strings.ContainsRune(`"\`, runes[i]) {
					cur.WriteRune('\\')
				}
				cur.WriteRune(runes[i])
			default:
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote, in = r, true
		case r == '\\':
			if i+1 >= len(runes) || runes[i+1] == '\n' {
				return nil, ErrShell
			}
			i++
			cur.WriteRune(runes[i])
			in = true
		case r == ' ' || r == '\t':
			if in {
				words = append(words, cur.String())
				cur.Reset()
				in = false
			}
		case strings.ContainsRune(";&|<>()#*?[~{}\n\r", r):
			return nil, ErrShell
		default:
			cur.WriteRune(r)
			in = true
		}
	}
	if quote != 0 {
		return nil, ErrShell
	}
	if in {
		words = append(words, cur.String())
	}
	if len(words) == 0 {
		return nil, ErrShell
	}
	return words, nil
}

// Remotes reads a repository's origin; forge.RemoteOf when the engine asks.
type Remotes func(dir string) (forge.Remote, error)

// Allows says whether the project's policy lets its agent use a tool without asking the person:
// only a Bash command that is exactly one of the forms the policy names, for the repository it
// targets (docs/architecture.md § 3.6): `git push` of one branch, a pull request with `gh pr`
// on GitHub, a merge request with `glab mr` on GitLab. In a group, the command names its
// repository: `git -C <folder> push …`, `gh pr … -R <owner/name>`, `glab mr … -R <path>`.
// Anything else is asked.
func (pr Project) Allows(tool string, input map[string]any, remote Remotes) bool {
	if tool != "Bash" {
		return false
	}
	cmd, _ := input["command"].(string)
	w, err := Words(cmd)
	if err != nil || len(w) < 2 {
		return false
	}
	switch w[0] {
	case "git":
		u, rest, ok := pr.gitUnit(w[1:])
		if !ok || len(rest) == 0 || rest[0] != "push" {
			return false
		}
		return u.Allow.Push && push(u.Branch, rest[1:])
	case "gh", "glab":
		want, noun := forge.GitHub, "pr"
		if w[0] == "glab" {
			want, noun = forge.GitLab, "mr"
		}
		if len(w) < 3 || w[1] != noun {
			return false
		}
		verb := w[2]
		repo, rest, ok := repoFlag(w[3:])
		if !ok {
			return false
		}
		u, ok := pr.forgeUnit(want, repo, remote)
		if !ok {
			return false
		}
		web := slices.Contains(rest, "--web") || slices.Contains(rest, "-w") && w[0] == "glab"
		if w[0] == "glab" && slices.ContainsFunc(rest, func(x string) bool {
			return x == "-H" || strings.HasPrefix(x, "--head") || strings.HasPrefix(x, "--target-project")
		}) {
			return false // another project than the one named
		}
		switch {
		case verb == "create":
			return u.Allow.PR && !web
		case verb == "comment" || w[0] == "glab" && verb == "note":
			return u.Allow.Comment && !web
		case verb == "merge":
			return u.Allow.Merge && !slices.Contains(rest, "--admin")
		}
	}
	return false
}

// gitUnit is the repository a git command works in: the project's own, or, in a group, the one
// `-C <folder>` names; ok is false when it names none of them.
func (pr Project) gitUnit(w []string) (Unit, []string, bool) {
	units := pr.Units()
	if !pr.Group() {
		if len(w) > 0 && strings.HasPrefix(w[0], "-") {
			return Unit{}, nil, false // -C, -c, --git-dir…: only plain git in its folder
		}
		return units[0], w, true
	}
	if len(w) < 2 || w[0] != "-C" {
		return Unit{}, nil, false
	}
	for _, u := range units {
		if w[1] == u.Name || filepath.Clean(w[1]) == u.Dir {
			return u, w[2:], true
		}
	}
	return Unit{}, nil, false
}

// forgeUnit is the repository gh or glab works on: the project's own when no -R is given, a
// group's whose origin -R names. Its origin must be on the program's forge.
func (pr Project) forgeUnit(want, repo string, remote Remotes) (Unit, bool) {
	units := pr.Units()
	read := func(u Unit) (forge.Remote, bool) {
		if remote == nil {
			return forge.Remote{}, false
		}
		r, err := remote(u.Dir)
		return r, err == nil
	}
	if !pr.Group() {
		if repo != "" {
			return Unit{}, false
		}
		r, ok := read(units[0])
		// A repository whose origin cannot be read keeps what it had: gh, on GitHub.
		if !ok {
			return units[0], want == forge.GitHub
		}
		return units[0], r.Forge == want
	}
	if repo == "" {
		return Unit{}, false
	}
	named, err := forge.ParseRemote(repo)
	bare := err != nil
	if bare && want == forge.GitHub && strings.Count(repo, "/") == 2 {
		named, err = forge.ParseRemote("https://" + repo)
		bare = err != nil
	}
	hosts := map[string]bool{}
	var found []Unit
	for _, u := range units {
		r, ok := read(u)
		if !ok || r.Forge != want {
			continue
		}
		hosts[r.Host] = true
		if bare && r.Repo == repo || !bare && r.Host == named.Host && r.Repo == named.Repo {
			found = append(found, u)
		}
	}
	// A bare path names a repository on the one host of the program: GitHub, or the group's one
	// GitLab host; with several, the link says which.
	if len(found) != 1 || bare && want == forge.GitLab && len(hosts) != 1 {
		return Unit{}, false
	}
	return found[0], true
}

// repoFlag takes -R/--repo out of a command's words: its value, "" when there is none; ok is
// false when it is given twice or without a value.
func repoFlag(w []string) (string, []string, bool) {
	repo := ""
	var rest []string
	for i := 0; i < len(w); i++ {
		x, v := w[i], ""
		switch {
		case x == "-R" || x == "--repo":
			if i+1 >= len(w) {
				return "", nil, false
			}
			i++
			v = w[i]
		case strings.HasPrefix(x, "--repo="):
			v = strings.TrimPrefix(x, "--repo=")
		case strings.HasPrefix(x, "-R") && len(x) > 2:
			v = x[2:]
		default:
			rest = append(rest, x)
			continue
		}
		if repo != "" || v == "" {
			return "", nil, false
		}
		repo = v
	}
	return repo, rest, true
}

// push says whether `git push` with these words pushes one named branch other than the default to
// origin, without force: [-u|--set-upstream] origin <branch>.
func push(def string, w []string) bool {
	if len(w) > 0 && (w[0] == "-u" || w[0] == "--set-upstream") {
		w = w[1:]
	}
	if len(w) != 2 || w[0] != "origin" {
		return false
	}
	b := w[1]
	return ValidBranch(b) && b != def && b != "HEAD" && !strings.HasPrefix(b, "refs/") &&
		!strings.ContainsAny(b, ":+")
}
