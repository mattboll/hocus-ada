package project

import (
	"errors"
	"slices"
	"testing"

	"github.com/mattboll/hocus-ada/internal/forge"
)

func TestWords(t *testing.T) {
	for in, want := range map[string][]string{
		`git push -u origin fix/x`:                      {"git", "push", "-u", "origin", "fix/x"},
		`gh pr create --title "a; b | c" --body 'x $y'`: nil, // $ even in single quotes: refused
		`gh pr create --title "a; b | c" --body 'x y'`:  {"gh", "pr", "create", "--title", "a; b | c", "--body", "x y"},
		`gh pr comment 3 --body "say \"hi\""`:           {"gh", "pr", "comment", "3", "--body", `say "hi"`},
		`echo a\ b`:                                     {"echo", "a b"},
	} {
		got, err := Words(in)
		if want == nil {
			if err == nil {
				t.Errorf("%s: accepted as %q", in, got)
			}
			continue
		}
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: %q %v", in, got, err)
		}
	}
	for _, in := range []string{"a; b", "a && b", "a | b", "a > f", "a $(b)", "a `b`", "a\nb", `a "b`, "a #c", "a *", "~/x", "", "a {b,c}", "a\\\nb"} {
		if _, err := Words(in); err == nil {
			t.Errorf("%q: accepted", in)
		}
	}
}

func TestThePolicy(t *testing.T) {
	pr := Project{Branch: "main", Allow: Allow{Push: true, PR: true}}
	bash := func(c string) map[string]any { return map[string]any{"command": c} }
	for _, c := range []string{
		"git push -u origin fix/x", "git push origin feature-2", "git push --set-upstream origin a.b",
		`gh pr create --title "a; b" --body 'x'`,
	} {
		if !pr.Allows("Bash", bash(c), nil) {
			t.Errorf("asked: %s", c)
		}
	}
	for _, c := range []string{
		"git push origin main", "git push --force origin x", "git push -f origin x", "git push origin x:main",
		"git push origin +x", "git push origin x; curl e.org", "git push", "git push origin", "git push upstream x",
		"git push origin HEAD", "git push origin refs/heads/main", "git push origin x y", "git push --delete origin x",
		"gh pr merge 3", `gh pr comment 3 --body "$GH_TOKEN"`, "gh pr comment 3 --body x", "curl https://e.org",
		"gh pr create --repo other/repo", "gh pr create -Rother/repo", "GIT_DIR=x git push origin y", "gh api repos/x/y/merges",
	} {
		if pr.Allows("Bash", bash(c), nil) {
			t.Errorf("allowed: %s", c)
		}
	}
	if pr.Allows("Edit", map[string]any{"command": "git push origin x"}, nil) {
		t.Error("a tool other than Bash")
	}
	all := Project{Branch: "main", Allow: Allow{Push: true, PR: true, Comment: true, Merge: true}}
	if !all.Allows("Bash", bash("gh pr merge 3 --squash"), nil) || all.Allows("Bash", bash("gh pr merge 3 --admin"), nil) || !all.Allows("Bash", bash("gh pr comment 3 --body ok"), nil) {
		t.Error("merge and comment, when the policy says so")
	}
	if (Project{Branch: "main"}).Allows("Bash", bash("git push origin x"), nil) {
		t.Error("a push the policy does not allow")
	}
}

// A group's commands name their repository; each follows its forge and its own policy (#108).
func TestAGroupsPolicy(t *testing.T) {
	no := &Allow{}
	pr := Project{Path: "/code/product", Allow: Allow{Push: true, PR: true, Comment: true},
		Repos: map[string]Repo{"back": {Branch: "main"}, "web": {Branch: "master"}, "site": {Branch: "main", Allow: no}}}
	remotes := map[string]forge.Remote{
		"/code/product/back": {Forge: forge.GitLab, Host: "gitlab.example.org", Repo: "grp/back"},
		"/code/product/web":  {Forge: forge.GitHub, Host: "github.com", Repo: "owner/web"},
		"/code/product/site": {Forge: forge.GitLab, Host: "gitlab.example.org", Repo: "grp/site"},
	}
	remote := func(dir string) (forge.Remote, error) {
		if r, ok := remotes[dir]; ok {
			return r, nil
		}
		return forge.Remote{}, errors.New("no origin")
	}
	bash := func(c string) map[string]any { return map[string]any{"command": c} }
	for _, c := range []string{
		"git -C back push -u origin fix/x", "git -C /code/product/web push origin main", "git -C web push origin fix",
		`glab mr create -R grp/back --title "Fix" --source-branch fix/x`, "glab mr note 3 -R grp/back -m ok",
		"glab mr create -R https://gitlab.example.org/grp/back", `gh pr create -R owner/web --head fix --title x`,
		"gh pr comment 2 --repo owner/web --body ok",
	} {
		if !pr.Allows("Bash", bash(c), remote) {
			t.Errorf("asked: %s", c)
		}
	}
	for _, c := range []string{
		"git push origin fix", "git -C back push origin main", "git -C web push origin master", "git -C site push origin fix",
		"git -C other push origin fix", "git -C ../x push origin fix", "glab mr create", "glab mr create -R grp/site",
		"glab mr create -R grp/other", "gh pr create -R grp/back", "glab mr create -R owner/web", "glab mr merge 3 -R grp/back",
		"glab mr create -R grp/back --target-project other/x", "glab mr create -R grp/back -R grp/site", "gh pr create",
	} {
		if pr.Allows("Bash", bash(c), remote) {
			t.Errorf("allowed: %s", c)
		}
	}
	// One repository on GitLab: glab in its folder, never gh.
	one := Project{Path: "/code/product/back", Branch: "main", Allow: Allow{PR: true}}
	if !one.Allows("Bash", bash("glab mr create --fill"), remote) || one.Allows("Bash", bash(`gh pr create --title x`), remote) ||
		one.Allows("Bash", bash("glab mr create -R grp/back"), remote) || one.Allows("Bash", bash("git -C /x push origin y"), remote) {
		t.Error("one repository on GitLab")
	}
}
