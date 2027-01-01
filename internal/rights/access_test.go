package rights

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mattboll/hocus-ada/internal/access"
	"github.com/mattboll/hocus-ada/internal/project"
)

// A folder to read is a card: where it is, what it holds, what she may do, the files left out
// because they look like secrets; on yes, settings/access.json holds it (#108).
func TestAFolderToRead(t *testing.T) {
	r, posts := setup(t)
	dir := t.TempDir()
	for _, f := range []string{"notes.md", "bids/offer.pdf", ".env", "keys/deploy.pem", ".git/HEAD"} {
		os.MkdirAll(filepath.Join(dir, filepath.Dir(f)), 0o700)
		os.WriteFile(filepath.Join(dir, f), []byte("abc"), 0o600)
	}
	p, err := r.Propose(bike, Proposal{Kind: Access, Name: dir, Why: "You asked me to read the bids."})
	if err != nil {
		t.Fatal(err)
	}
	post := (*posts)[len(*posts)-1]
	contains(t, post.Headline+"\n"+post.Text, []string{"Read the folder " + dir, "Folder: " + dir + "\n",
		"It holds: 4 files, 12 B · one git repository\n", "What she may do: read, search and list; never write",
		"Left out, 2 files that look like secrets: \n.env\nkeys/deploy.pem\n", "From: her next message, nothing to restart\n",
		"To give her one, tell her its name"}, []string{"Given back"})
	if ok, err := r.Decide(p.ID, "yes"); !ok || err != nil {
		t.Fatalf("yes: %v %v", ok, err)
	}
	a, err := access.Load(r.Paths.Home)
	if _, ok := a.Folders[dir]; err != nil || !ok {
		t.Fatalf("access.json: %+v %v", a, err)
	}
	// One file given back, by name.
	p, err = r.Propose(bike, Proposal{Kind: Access, Name: dir, Content: `{"include": ["keys/deploy.pem"]}`})
	if err != nil {
		t.Fatal(err)
	}
	post = (*posts)[len(*posts)-1]
	if !strings.HasPrefix(post.Headline, "Give back files of") || !strings.Contains(post.Text, "Given back: \nkeys/deploy.pem\n") ||
		!strings.Contains(post.Text, "Left out, one file that looks like a secret: \n.env\n") {
		t.Errorf("give back:\n%s\n%s", post.Headline, post.Text)
	}
	// For writing too: said on the card, kept on yes (#23).
	p, err = r.Propose(bike, Proposal{Kind: Access, Name: dir, Content: `{"include": ["keys/deploy.pem"], "write": true}`})
	if err != nil {
		t.Fatal(err)
	}
	post = (*posts)[len(*posts)-1]
	contains(t, post.Headline+"\n"+post.Text, []string{"Write in the folder " + dir, "write, move, rename and delete", "30 days"}, []string{"never write"})
	if ok, err := r.Decide(p.ID, "yes"); !ok || err != nil {
		t.Fatalf("yes: %v %v", ok, err)
	}
	if a, err := access.Load(r.Paths.Home); err != nil || !a.Folders[dir].Write {
		t.Fatalf("access.json: %+v %v", a, err)
	}
	// What is refused, and said why.
	for name, why := range map[string]string{
		r.Paths.Home:                             "does not give",
		filepath.Join(dir, "none"):               "not there",
		"docs":                                   "not a folder written",
		dir + "|" + `{"include": ["notes.md"]}`:  "does not look like a secret",
		dir + "|" + `{"include": ["gone/.env"]}`: "not a file of",
	} {
		name, content, _ := strings.Cut(name, "|")
		if _, err := r.Propose(bike, Proposal{Kind: Access, Name: name, Content: content}); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%s %s: %v, want %q", name, content, err, why)
		}
	}
}

// A folder of repositories is a group: the engine finds them, each with its branch and its forge;
// the card says she reads it too, what is left out, and a token per forge (#108).
func TestAGroupOfRepositories(t *testing.T) {
	r, posts := setup(t)
	dir := t.TempDir()
	for name, origin := range map[string]string{"back": "https://gitlab.example.org/grp/back.git", "web": "git@github.com:owner/web.git"} {
		sub := filepath.Join(dir, name)
		for _, args := range [][]string{{"init", "-q", "-b", "trunk", sub}, {"-C", sub, "remote", "add", "origin", origin}} {
			if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
				t.Fatalf("git %v: %s", args, out)
			}
		}
	}
	os.WriteFile(filepath.Join(dir, "back", ".env"), []byte("TOKEN=x"), 0o600)
	os.MkdirAll(filepath.Join(dir, "notes"), 0o700) // not a repository: not in the group
	entry := `{"path": "` + dir + `", "repos": {"web": {"branch": "", "allow": {"push": false, "pr": false, "comment": false, "merge": false}}},
		"domains": [], "allow": {"push": true, "pr": true, "comment": false, "merge": false}, "max_turns": 50, "minutes": 60, "budget": 2}`
	p, err := r.Propose(bike, Proposal{Kind: Project, Name: "product", Content: entry})
	if err != nil {
		t.Fatal(err)
	}
	text := (*posts)[len(*posts)-1].Text
	contains(t, text, []string{"Repositories: \nback             trunk      gitlab.example.org\nweb              trunk      github.com\n",
		"An agent of the project sees and works in its 2 repositories\n", "Except web: nothing goes out without asking you\n",
		"She reads it too: yes, the whole folder", "Left out, neither read nor changed: \nback/.env\n",
		"assistant project token product --host github.com\nassistant project token product --host gitlab.example.org"},
		[]string{"Default branch", "notes"})
	r.Decide(p.ID, "yes")
	ps, err := project.Load(r.Paths.Home)
	if pr := ps["product"]; err != nil || len(pr.Repos) != 2 || pr.Repos["back"].Branch != "trunk" || pr.Repos["web"].Allow == nil || pr.Branch != "" {
		t.Errorf("%+v %v", ps, err)
	}
	// A repository named that is not there is refused.
	bad := strings.Replace(entry, `"web": {`, `"api": {`, 1)
	if _, err := r.Propose(bike, Proposal{Kind: Project, Name: "other", Content: bad}); err == nil || !strings.Contains(err.Error(), "api is not a repository") {
		t.Errorf("a repository not there: %v", err)
	}
}

// A file that holds a secret is on the card, said so, and can be given back; without ripgrep the
// card says the contents were not read (#3).
func TestAFolderWithASecretInAFile(t *testing.T) {
	r, posts := setup(t)
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "bids"), 0o700)
	os.WriteFile(filepath.Join(dir, "bids", "notes.txt"), []byte("token: gh"+"p_"+strings.Repeat("a1", 18)), 0o600)
	os.WriteFile(filepath.Join(dir, "notes.md"), []byte("nothing"), 0o600)
	if _, err := r.Propose(bike, Proposal{Kind: Access, Name: dir}); err != nil {
		t.Fatal(err)
	}
	post := (*posts)[len(*posts)-1]
	contains(t, post.Text, []string{"Left out, one file that looks like a secret: \nbids/notes.txt (by its content)\n"}, []string{"not read"})
	if _, err := r.Propose(bike, Proposal{Kind: Access, Name: dir, Content: `{"include": ["bids/notes.txt"]}`}); err != nil {
		t.Errorf("give back a file that holds a secret: %v", err)
	}
	if _, err := r.Propose(bike, Proposal{Kind: Access, Name: dir, Content: `{"include": ["notes.md"]}`}); err == nil {
		t.Error("a plain file given back")
	}
	old := access.Ripgrep
	access.Ripgrep = "no-such-ripgrep"
	defer func() { access.Ripgrep = old }()
	if _, err := r.Propose(bike, Proposal{Kind: Access, Name: dir}); err != nil {
		t.Fatal(err)
	}
	post = (*posts)[len(*posts)-1]
	contains(t, post.Text, []string{"Their contents were not read: ripgrep is not installed"}, []string{"by its content"})
}
