package improve

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/fakeclaude"
)

const twoIssues = "Ideas below.\n\n```issue\n{\"title\": \"Ask before guessing a time\", \"body\": \"Because ```code``` matters.\", \"sources\": [\"https://example.org/a\"]}\n```\n\n" +
	"```issue\n{\"title\": \"bad\\nline\", \"body\": \"x\"}\n```\n\n```issue\nnot json\n```\nThe end.\n```form\n{\"proposals\": 3}\n```"

func TestSplitIssues(t *testing.T) {
	rest, raws, bad := SplitIssues(twoIssues)
	if len(raws) != 2 || bad != 1 || strings.Contains(rest, "```issue") || !strings.Contains(rest, "The end.") || !strings.Contains(rest, "```form") {
		t.Errorf("%q %q %d", rest, raws, bad)
	}
	if _, err := ParseIssue(raws[0]); err != nil {
		t.Error(err)
	}
	for _, raw := range []string{
		raws[1], `{"title": "", "body": "x"}`, `{"title": "t", "body": ""}`, `{"title": "t", "body": "x", "extra": 1}`,
		`{"title": "t‮", "body": "x"}`, `{"title": "t", "body": "x", "sources": ["http://e.org"]}`,
		`{"title": "t", "body": "x", "sources": ["https://e.org/a b"]}`, `{"title": "` + strings.Repeat("a", 121) + `", "body": "x"}`,
	} {
		if _, err := ParseIssue(raw); err == nil {
			t.Errorf("%s: accepted", raw)
		}
	}
}

func TestImprovingKeepsDraftIssuesWhenAsked(t *testing.T) {
	for _, mode := range []string{"keep", "issue"} {
		t.Run(mode, func(t *testing.T) {
			im, f, ps := setup(t, fakeclaude.Script{Result: twoIssues})
			im.Config.Improve.EngineProposals = mode
			if _, err := im.Run(context.Background(), ""); err != nil {
				t.Fatal(err)
			}
			ds, _ := Drafts(im.Paths)
			asked := strings.Contains(f.Calls(t)[0].Stdin, "```issue")
			msg := ps.all[len(ps.all)-1].Text
			if mode == "keep" {
				if asked || len(ds) != 0 || !strings.Contains(msg, "```issue") {
					t.Errorf("keep: asked %v, kept %d", asked, len(ds))
				}
				return
			}
			if !asked || len(ds) != 1 || ds[0].Issue.Title != "Ask before guessing a time" {
				t.Fatalf("issue: asked %v, kept %+v", asked, ds)
			}
			if strings.Contains(msg, "```issue") || !strings.Contains(msg, "1 draft issue(s) about the engine kept") || !strings.Contains(msg, "2 draft issue(s) refused") {
				t.Errorf("the message: %s", msg)
			}
			if b, _ := os.ReadFile(ds[0].Body); !strings.Contains(string(b), "Sources:\n- https://example.org/a") {
				t.Errorf("body: %s", b)
			}
			if !strings.HasPrefix(ds[0].Body, im.Paths.Outside) {
				t.Errorf("kept in %s, not the outside journal's folder", ds[0].Body)
			}
		})
	}
}

func TestTheCommandIsSafeToPaste(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "ran")
	title := `it's "$(touch ` + marker + `)" ` + "`touch " + marker + "` $HOME; touch " + marker
	cmd := Command(Draft{ID: "20260101-000000-0", Issue: Issue{Title: title}, Body: filepath.Join(dir, "b o'dy.md")})
	// Run it with echo in place of gh: the shell must hand the title through untouched.
	out, err := exec.Command("sh", "-c", "gh() { printf '%s\\n' \"$@\"; }; "+cmd).Output()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("pasting the command ran something")
	}
	if !strings.Contains(string(out), title+"\n--body-file\n"+filepath.Join(dir, "b o'dy.md")) {
		t.Errorf("the shell read: %q", out)
	}
}

func TestDropIssue(t *testing.T) {
	im, _, _ := setup(t, fakeclaude.Script{Result: "x"})
	SaveIssues(im.Paths, time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), []string{`{"title": "a", "body": "b"}`, `{"title": "c", "body": "d"}`})
	if err := DropIssue(im.Paths, "../x"); err == nil {
		t.Error("an id with a path")
	}
	if err := DropIssue(im.Paths, "20260102-030405-0"); err != nil {
		t.Fatal(err)
	}
	ds, _ := Drafts(im.Paths)
	if len(ds) != 1 || ds[0].ID != "20260102-030405-1" {
		t.Errorf("%+v", ds)
	}
}
