package thread

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mattboll/hocus-ada/internal/journal"
)

// Authors of the entries of your journal in a thread: "you · bike", "her · bike".
const (
	You = "you"
	Her = "her"
)

// Who is the author of an entry of your journal in a thread.
func Who(author, thread string) string { return author + " · " + thread }

// ThreadOf returns the thread of an entry's author, or "" when it has none.
func ThreadOf(who string) string {
	parts := strings.Split(who, " · ")
	if len(parts) == 2 && (parts[0] == You || parts[0] == Her) {
		return parts[1]
	}
	return ""
}

// SummaryFile is a thread's summary, kept by the operator.
func SummaryFile(home, thread string) string {
	return filepath.Join(home, "memory", "threads", thread+".md")
}

// MarkedLeftOut stands in a handover for what a session that read outside content said: its text
// is not given, the day of the journal that holds it is named.
const MarkedLeftOut = "(said in a conversation that read outside content: not given here. It is in %s; " +
	"reading that day marks this conversation too. Read it when the person's message needs it, not otherwise.)"

// Handover is what a new operator session of a thread starts from: the thread's summary and its
// last exchanges from your journal, within limit characters. Never the outside journal, nor the
// text of what a session that read outside content said, only the day of the journal that holds
// it (docs/architecture.md § 3.2).
func Handover(home string, y journal.Yours, thread string, now time.Time, limit int) (string, error) {
	var sb strings.Builder
	summary, err := os.ReadFile(SummaryFile(home, thread))
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	s := strings.TrimSpace(string(summary))
	if len(s) > limit/3 {
		s = s[:limit/3] + "\n[…]"
	}
	if s == "" {
		s = "(none yet)"
	}
	fmt.Fprintf(&sb, "## The thread's summary (memory/threads/%s.md)\n\n%s\n\n", thread, s)
	entries, err := y.Since(now.AddDate(0, 0, -90))
	if err != nil {
		return "", err
	}
	var picked []string
	size := 0
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		if ThreadOf(e.Who) != thread {
			continue
		}
		body := e.Text
		if e.Marked {
			// A clean session is never given what a session that read outside content said: it is
			// told where it is, and reading that day marks it (docs/architecture.md § 3.2, #30).
			day := y.DayFile(e.When)
			if rel, err := filepath.Rel(home, day); err == nil {
				day = rel
			}
			body = fmt.Sprintf(MarkedLeftOut, day)
		}
		text := fmt.Sprintf("%s · %s\n%s", e.When.Format("2006-01-02 15:04"), strings.SplitN(e.Who, " · ", 2)[0], body)
		if size+len(text) > limit-sb.Len() {
			break
		}
		picked = append(picked, text)
		size += len(text)
	}
	sb.WriteString("## The thread's last exchanges, from your journal\n\n")
	if len(picked) == 0 {
		sb.WriteString("(none: the thread starts here)\n")
	}
	for i := len(picked) - 1; i >= 0; i-- {
		sb.WriteString(picked[i] + "\n\n")
	}
	return sb.String(), nil
}
