package improve

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/mattboll/hocus-ada/internal/home"
)

// IssueBlock opens a draft issue in improving's text.
const IssueBlock = "```issue"

// Limits of draft issues.
const (
	MaxIssues     = 5
	MaxIssueTitle = 120
	MaxIssueBody  = 8000
	MaxSources    = 10
)

// IssuesDir is where the draft issues are kept, in the outside journal's folder: out of every
// run's reach.
const IssuesDir = "issues"

// Issue is a draft issue for the engine's repository, as improving wrote it.
type Issue struct {
	Title   string   `json:"title"`
	Body    string   `json:"body"`
	Sources []string `json:"sources"`
}

// Draft is a draft issue the engine kept.
type Draft struct {
	ID    string
	Issue Issue
	Body  string // the path of its body, for gh's --body-file
}

var issueIDRE = regexp.MustCompile(`^\d{8}-\d{6}-\d$`)

// ValidIssueID says whether id can name a draft issue.
func ValidIssueID(id string) bool { return issueIDRE.MatchString(id) }

// SplitIssues takes the draft issue blocks out of a text: what remains, each block's JSON, and
// how many blocks were not one JSON object.
func SplitIssues(text string) (string, []string, int) {
	var raws []string
	bad := 0
	for {
		i := strings.Index(text, IssueBlock)
		if i < 0 {
			break
		}
		after := text[i+len(IssueBlock):]
		end := -1
		dec := json.NewDecoder(strings.NewReader(after))
		var v json.RawMessage
		if dec.Decode(&v) == nil {
			t := strings.TrimLeft(after[dec.InputOffset():], " \t\r\n")
			if strings.HasPrefix(t, "```") {
				end = len(after) - len(t) + 3
				raws = append(raws, string(v))
			}
		}
		if end < 0 {
			bad++
			if j := strings.Index(after, "```"); j >= 0 {
				end = j + 3
			} else {
				end = len(after)
			}
		}
		text = strings.TrimRight(text[:i], " \t\r\n") + "\n\n" + strings.TrimLeft(after[end:], " \t\r\n")
	}
	return strings.TrimSpace(text), raws, bad
}

// ParseIssue reads and checks a draft issue.
func ParseIssue(raw string) (Issue, error) {
	var is Issue
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&is); err != nil {
		return is, fmt.Errorf(`an issue is {"title", "body", "sources"}: %w`, err)
	}
	is.Title, is.Body = strings.TrimSpace(is.Title), strings.TrimSpace(is.Body)
	switch n := utf8.RuneCountInString(is.Title); {
	case n == 0 || n > MaxIssueTitle:
		return is, fmt.Errorf("a title is 1 to %d characters", MaxIssueTitle)
	case strings.IndexFunc(is.Title, hidden) >= 0:
		return is, errors.New("a title is one line of printable characters")
	case is.Body == "" || utf8.RuneCountInString(is.Body) > MaxIssueBody:
		return is, fmt.Errorf("a body is 1 to %d characters", MaxIssueBody)
	case strings.IndexFunc(is.Body, func(r rune) bool { return r != '\n' && r != '\t' && hidden(r) }) >= 0:
		return is, errors.New("a body holds a hidden character")
	case len(is.Sources) > MaxSources:
		return is, fmt.Errorf("at most %d sources", MaxSources)
	}
	for _, s := range is.Sources {
		u, err := url.Parse(s)
		if err != nil || u.Scheme != "https" || u.Host == "" || len(s) > 500 || strings.IndexFunc(s, func(r rune) bool { return unicode.IsSpace(r) || hidden(r) }) >= 0 {
			return is, fmt.Errorf("%q is not an https address", s)
		}
	}
	return is, nil
}

// hidden says whether r is a control or formatting character: invisible, or moving the text.
func hidden(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }

func issuesDir(p home.Paths) string { return filepath.Join(p.Outside, IssuesDir) }

// SaveIssues keeps the checked draft issues, at most MaxIssues; it returns how many it kept and
// how many it refused.
func SaveIssues(p home.Paths, now time.Time, raws []string) (int, int, error) {
	kept, refused := 0, 0
	dir := issuesDir(p)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return 0, len(raws), err
	}
	for _, raw := range raws {
		is, err := ParseIssue(raw)
		if err != nil || kept >= MaxIssues {
			refused++
			continue
		}
		id := fmt.Sprintf("%s-%d", now.Format("20060102-150405"), kept)
		b, _ := json.MarshalIndent(is, "", "  ")
		body := is.Body
		if len(is.Sources) > 0 {
			body += "\n\nSources:\n- " + strings.Join(is.Sources, "\n- ")
		}
		if err := os.WriteFile(filepath.Join(dir, id+".json"), b, 0o600); err != nil {
			return kept, refused, err
		}
		if err := os.WriteFile(filepath.Join(dir, id+".md"), []byte(body+"\n"), 0o600); err != nil {
			return kept, refused, err
		}
		kept++
	}
	return kept, refused, nil
}

// Drafts lists the draft issues kept, oldest first.
func Drafts(p home.Paths) ([]Draft, error) {
	names, err := filepath.Glob(filepath.Join(issuesDir(p), "*.json"))
	if err != nil {
		return nil, err
	}
	sort.Strings(names)
	var out []Draft
	for _, n := range names {
		id := strings.TrimSuffix(filepath.Base(n), ".json")
		if !ValidIssueID(id) {
			continue
		}
		b, err := os.ReadFile(n)
		if err != nil {
			return nil, err
		}
		var is Issue
		if err := json.Unmarshal(b, &is); err != nil {
			return nil, fmt.Errorf("%s: %w", n, err)
		}
		out = append(out, Draft{ID: id, Issue: is, Body: filepath.Join(issuesDir(p), id+".md")})
	}
	return out, nil
}

// DropIssue deletes the draft issue id, by its explicit paths.
func DropIssue(p home.Paths, id string) error {
	if !ValidIssueID(id) {
		return fmt.Errorf("%q is not a draft issue's id", id)
	}
	base := filepath.Join(issuesDir(p), id)
	if _, err := os.Stat(base + ".json"); err != nil {
		return fmt.Errorf("no draft issue %s", id)
	}
	return errors.Join(os.Remove(base+".json"), os.Remove(base+".md"))
}

// Command is the gh command that creates a draft issue, safe to paste in a shell: its title in
// single quotes, its body in its file.
func Command(d Draft) string {
	repo := strings.TrimPrefix(Repository, "https://github.com/")
	return "gh issue create --repo " + repo + " --title " + shellQuote(d.Issue.Title) + " --body-file " + shellQuote(d.Body)
}

// shellQuote quotes s for a POSIX shell: nothing in it is read by the shell.
func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
