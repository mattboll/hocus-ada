// Package journal keeps her two journals (docs/architecture.md § 2, I14 and I20):
//
//   - yours, in her folder: the person's messages, the operator's answers, typed values;
//   - the outside journal, outside her folder, in a git repository of its own: what readers read
//     and wrote. No run reads it; a human does, with `assistant journal --outside`.
//
// Both are written by the engine, never by a run, word for word, append-only.
package journal

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/mattboll/hocus-ada/internal/fsutil"
	"github.com/mattboll/hocus-ada/internal/home"
)

// Writer appends to one journal and commits it.
type Writer struct {
	dir  string // the journal's folder
	repo string // the git repository it belongs to
}

// Yours is the person's journal, the only one with a reading API.
type Yours struct{ Writer }

// Outside is the outside journal: no reading API, so that no code hands it to a run.
type Outside struct{ Writer }

// OpenYours returns the journal of the folder p.
func OpenYours(p home.Paths) Yours {
	return Yours{Writer{dir: filepath.Join(p.Home, "journal"), repo: p.Home}}
}

// OpenOutside returns the outside journal of the folder p.
func OpenOutside(p home.Paths) Outside {
	return Outside{Writer{dir: p.Outside, repo: p.Outside}}
}

// Dir is the journal's folder.
func (w Writer) Dir() string { return w.dir }

// DayFile is the file of the journal that holds the day of t.
func (w Writer) DayFile(t time.Time) string { return dayFile(w.dir, t) }

func dayFile(dir string, t time.Time) string {
	return filepath.Join(dir, t.Format("2006"), t.Format("01"), t.Format("2006-01-02")+".md")
}

// A line of the text that looks like an entry's header gets one more backslash, and loses it
// when read, so that no text can forge an entry.
var headerLike = regexp.MustCompile(`(?m)^(\\*)### `)

// Append writes an entry: at the time when, by who, the text word for word. The day is the day
// of when, whatever the time it is written. Entries are never truncated.
func (w Writer) Append(when time.Time, who, text string) error {
	return w.append(when, who, text, false)
}

// MarkedSuffix ends the header of an entry written by a run that read outside content
// (docs/architecture.md § 3.2). No text can forge it: a line of text that looks like a header
// is escaped.
const MarkedSuffix = " · outside"

// AppendMarked writes an entry of a run that read outside content: word for word too, its header
// marked, so that no clean run is given its text.
func (w Writer) AppendMarked(when time.Time, who, text string) error {
	return w.append(when, who, text, true)
}

func (w Writer) append(when time.Time, who, text string, marked bool) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	who = strings.Join(strings.Fields(who), " ")
	if who == "" {
		return errors.New("journal: an entry needs an author")
	}
	text = headerLike.ReplaceAllString(text, `\$1### `)
	if marked {
		who += MarkedSuffix
	}
	entry := fmt.Sprintf("\n### %s · %s\n%s\n", when.Format("15:04"), who, text)
	return fsutil.Append(dayFile(w.dir, when), "# "+when.Format("2006-01-02")+"\n", []byte(entry))
}

// Commit commits what the journal gained since its last commit, if anything.
func (w Writer) Commit(message string) error {
	rel, err := filepath.Rel(w.repo, w.dir)
	if err != nil {
		return err
	}
	return CommitPaths(w.repo, message, rel)
}

// CommitPaths commits what the paths rels of the repository repo gained since the last commit,
// if anything. A path that does not exist is left out; "." is the whole repository.
func CommitPaths(repo, message string, rels ...string) error {
	var keep []string
	for _, rel := range rels {
		if _, err := os.Stat(filepath.Join(repo, rel)); err == nil {
			keep = append(keep, rel)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	if len(keep) == 0 {
		return nil
	}
	if err := git(repo, append([]string{"add", "-A", "--"}, keep...)...); err != nil {
		return err
	}
	// Only what changed is named: a folder git does not know (empty) cannot be.
	out, err := exec.Command("git", append([]string{"-C", repo, "diff", "--cached", "--name-only", "-z", "--"}, keep...)...).Output()
	if err != nil {
		return fmt.Errorf("git diff: %w", err)
	}
	changed := strings.Split(strings.TrimRight(string(out), "\x00"), "\x00")
	if len(out) == 0 {
		return nil
	}
	return git(repo, append([]string{"commit", "-q", "-m", message, "--"}, changed...)...)
}

// Git runs git in repo as her: her own identity, never a signing key of the person's.
func Git(repo string, args ...string) error { return git(repo, args...) }

func git(repo string, args ...string) error {
	base := []string{"-C", repo, "-c", "user.name=assistant", "-c", "user.email=assistant@localhost",
		"-c", "commit.gpgsign=false"}
	out, err := exec.Command("git", append(base, args...)...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Entry is one entry of your journal.
type Entry struct {
	When   time.Time
	Who    string
	Text   string
	Marked bool // written by a run that read outside content: never given to a clean run
}

var header = regexp.MustCompile(`^### (\d\d:\d\d) · (.+)$`)

// Since returns the entries of your journal from the time since on, oldest first.
func (y Yours) Since(since time.Time) ([]Entry, error) {
	files, err := days(y.dir, since)
	if err != nil {
		return nil, err
	}
	var out []Entry
	for _, f := range files {
		day, _ := time.ParseInLocation("2006-01-02", strings.TrimSuffix(filepath.Base(f), ".md"), since.Location())
		entries, err := read(f, day)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if !e.When.Before(since.Truncate(time.Minute)) {
				out = append(out, e)
			}
		}
	}
	return out, nil
}

func read(path string, day time.Time) ([]Entry, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Entry
	var cur *Entry
	var lines []string
	flush := func() {
		if cur != nil {
			cur.Text = strings.TrimSpace(strings.Join(lines, "\n"))
			cur.Text = headerLike.ReplaceAllStringFunc(cur.Text, func(s string) string {
				if s[0] == '\\' {
					return s[1:]
				}
				return s
			})
			out = append(out, *cur)
		}
	}
	s := bufio.NewScanner(f)
	s.Buffer(make([]byte, 64*1024), 64*1024*1024)
	for s.Scan() {
		l := s.Text()
		if m := header.FindStringSubmatch(l); m != nil {
			flush()
			t, _ := time.ParseInLocation("15:04", m[1], day.Location())
			who, marked := strings.CutSuffix(m[2], MarkedSuffix)
			cur = &Entry{When: day.Add(time.Duration(t.Hour())*time.Hour + time.Duration(t.Minute())*time.Minute), Who: who, Marked: marked}
			lines = nil
			continue
		}
		if cur != nil {
			lines = append(lines, l)
		}
	}
	flush()
	return out, s.Err()
}

// days lists the day files of a journal folder from the day of since on, in order.
func days(dir string, since time.Time) ([]string, error) {
	first := since.Format("2006-01-02")
	files, err := filepath.Glob(filepath.Join(dir, "[0-9][0-9][0-9][0-9]", "[0-9][0-9]", "*.md"))
	if err != nil {
		return nil, err
	}
	var out []string
	for _, f := range files {
		if strings.TrimSuffix(filepath.Base(f), ".md") >= first {
			out = append(out, f)
		}
	}
	sort.Strings(out)
	return out, nil
}

// ForPerson returns the outside journal's entries from since on, to show them to the person in
// the terminal. Never give them to a run (I14).
func (o Outside) ForPerson(since time.Time) ([]Entry, error) { return Yours(o).Since(since) }

// Print writes the day files of the journal in dir from the day of since on, as they are, for a
// human at the command line.
func Print(out io.Writer, dir string, since time.Time) error {
	files, err := days(dir, since)
	if err != nil {
		return err
	}
	for i, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		if i > 0 {
			fmt.Fprintln(out)
		}
		if _, err := out.Write(b); err != nil {
			return err
		}
	}
	return nil
}

// MarkedFiles returns the day files of the journal in dir that hold an entry marked as written by a
// run that read outside content: reading one of them is reading outside content.
func MarkedFiles(dir string) ([]string, error) {
	files, err := days(dir, time.Time{})
	if err != nil {
		return nil, err
	}
	var out []string
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		for _, l := range strings.Split(string(b), "\n") {
			if header.MatchString(l) && strings.HasSuffix(l, MarkedSuffix) {
				out = append(out, f)
				break
			}
		}
	}
	return out, nil
}
