package improve

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/journal"
	"github.com/mattboll/hocus-ada/internal/say"
	"github.com/mattboll/hocus-ada/internal/thread"
)

// ProposalsBlock opens the list of improving's proposals in its text.
const ProposalsBlock = "```proposals"

// Limits of the proposals and of their history.
const (
	MaxProposals    = 10
	UnansweredDays  = 90 // how long an unanswered proposal is not repeated as is
	MaxHistory      = 60 // the most recent of each state the next runs receive
	proposalsAsk    = "imp-"
	proposalsFolder = "improve"
)

// States of a proposal.
const (
	Unanswered = "unanswered"
	Kept       = "kept"
	Refused    = "refused"
)

// Proposal is one of improving's proposals, as the person marked it.
type Proposal struct {
	ID      string    `json:"id"`
	Axis    string    `json:"axis"`
	Title   string    `json:"title"`
	State   string    `json:"state"`
	At      time.Time `json:"at"`
	Decided time.Time `json:"decided,omitzero"`
}

// SplitProposals takes the list of proposals out of a text: what remains and the list's JSON, or
// "" when there is none or it is not one JSON value.
func SplitProposals(text string) (string, string) {
	i := strings.Index(text, ProposalsBlock)
	if i < 0 {
		return text, ""
	}
	after := text[i+len(ProposalsBlock):]
	dec := json.NewDecoder(strings.NewReader(after))
	var v json.RawMessage
	raw, end := "", -1
	if dec.Decode(&v) == nil {
		if t := strings.TrimLeft(after[dec.InputOffset():], " \t\r\n"); strings.HasPrefix(t, "```") {
			end, raw = len(after)-len(t)+3, string(v)
		}
	}
	if end < 0 {
		if j := strings.Index(after, "```"); j >= 0 {
			end = j + 3
		} else {
			end = len(after)
		}
	}
	return strings.TrimSpace(strings.TrimRight(text[:i], " \t\r\n") + "\n\n" + strings.TrimLeft(after[end:], " \t\r\n")), raw
}

// ParseProposals reads the list: the entries the engine accepts (an axis of the task, a title on
// one printable line), at most MaxProposals, and how many it dropped.
func ParseProposals(raw string) ([]Proposal, int) {
	var list []struct {
		Axis  string `json:"axis"`
		Title string `json:"title"`
	}
	if raw == "" {
		return nil, 0
	}
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return nil, 1
	}
	var out []Proposal
	dropped := 0
	for _, x := range list {
		axis := strings.ToLower(strings.TrimSpace(x.Axis))
		title := strings.TrimSpace(x.Title)
		n := utf8.RuneCountInString(title)
		if !slices.Contains(Axes, axis) || n == 0 || n > MaxIssueTitle || strings.IndexFunc(title, hidden) >= 0 || len(out) >= MaxProposals {
			dropped++
			continue
		}
		out = append(out, Proposal{Axis: axis, Title: title, State: Unanswered})
	}
	return out, dropped
}

func proposalsPath(p home.Paths) string {
	return filepath.Join(p.Outside, proposalsFolder, "proposals.json")
}

// updateProposals changes the kept proposals under a lock.
func updateProposals(p home.Paths, change func([]Proposal) ([]Proposal, error)) error {
	path := proposalsPath(p)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	list, err := loadProposals(p)
	if err != nil {
		return err
	}
	if list, err = change(list); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(list, "", "  ")
	if err := os.WriteFile(path+".tmp", b, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

func loadProposals(p home.Paths) ([]Proposal, error) {
	var list []Proposal
	b, err := os.ReadFile(proposalsPath(p))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return list, json.Unmarshal(b, &list)
}

// Proposals returns the proposals kept, oldest first.
func Proposals(p home.Paths) ([]Proposal, error) { return loadProposals(p) }

// KeepProposals records new proposals, unanswered, and gives them their ids.
func KeepProposals(p home.Paths, now time.Time, list []Proposal) ([]Proposal, error) {
	err := updateProposals(p, func(all []Proposal) ([]Proposal, error) {
		for i := range list {
			list[i].ID = fmt.Sprintf("%s-%d", now.Format("20060102150405"), i)
			list[i].At, list[i].State = now, Unanswered
		}
		return append(all, list...), nil
	})
	return list, err
}

// Post is the post that asks the person to mark a proposal.
func (pr Proposal) Post(lang string) door.Command {
	id := proposalsAsk + pr.ID
	return door.Command{Type: door.Post, ID: id, Ask: id, Thread: door.General,
		Label: say.Say(lang, "improve_proposal_label"), Headline: pr.Title, Text: pr.Axis + ": " + pr.Title,
		Buttons: []door.Button{{Choice: Kept, Label: say.Say(lang, "improve_kept_button"), Style: "primary"},
			{Choice: Refused, Label: say.Say(lang, "improve_refused_button")}}}
}

// ValidProposalID says whether id is a proposal's id, as KeepProposals gives them.
var ValidProposalID = regexp.MustCompile(`^\d{14}-\d{1,2}$`).MatchString

// ProposalAsk gives the proposal a click is on, if it is on one of improving's proposals.
func ProposalAsk(ask string) (string, bool) {
	id, ok := strings.CutPrefix(ask, proposalsAsk)
	return id, ok && ValidProposalID(id)
}

// PendingProposal says whether id is a proposal kept and not yet marked.
func PendingProposal(p home.Paths, id string) bool {
	list, err := loadProposals(p)
	return err == nil && slices.ContainsFunc(list, func(x Proposal) bool { return x.ID == id && x.State == Unanswered })
}

// DecideProposal records the person's answer to a proposal, by a button or by the command line,
// once: its state, a line in the outside journal (the title was written after reading the web:
// never in yours, I2), and, when post is set, a line to them. It says whether it changed anything.
func DecideProposal(p home.Paths, c home.Config, post func(door.Command), now time.Time, id, choice string) (bool, error) {
	if choice != Kept && choice != Refused {
		return false, fmt.Errorf("%q is neither %s nor %s", choice, Kept, Refused)
	}
	var decided Proposal
	err := updateProposals(p, func(all []Proposal) ([]Proposal, error) {
		for i := range all {
			if all[i].ID == id && all[i].State == Unanswered {
				all[i].State, all[i].Decided = choice, now
				decided = all[i]
			}
		}
		return all, nil
	})
	if err != nil || decided.ID == "" {
		return false, err
	}
	if post != nil {
		msg := say.Say(c.Lang(), "improve_"+choice)
		post(door.Command{Type: door.Post, ID: thread.NewPostID(), Thread: door.General, Headline: msg, Text: msg})
	}
	return true, journal.OpenOutside(p).Append(now, "you · improving", decided.State+": "+decided.Axis+": "+decided.Title)
}

// History is what improving proposed before, as the person marked it, for its next task.
func History(p home.Paths, now time.Time) (string, error) {
	list, err := loadProposals(p)
	if err != nil {
		return "", err
	}
	if len(list) == 0 {
		return "Nothing yet.", nil
	}
	groups := map[string][]string{}
	for i := len(list) - 1; i >= 0; i-- {
		x := list[i]
		if x.State == Unanswered && now.Sub(x.At) > UnansweredDays*24*time.Hour {
			continue
		}
		if len(groups[x.State]) < MaxHistory {
			groups[x.State] = append(groups[x.State], "- "+x.At.Format("2006-01-02")+" · "+x.Axis+" · "+x.Title)
		}
	}
	var sb strings.Builder
	for _, g := range []struct{ state, head string }{
		{Kept, "Kept by them: do not propose these again; you may build on them."},
		{Refused, "Refused by them: never propose these again, unless something new changes the case; then say what is new."},
		{Unanswered, "Not answered yet: do not repeat them as they are."},
	} {
		if len(groups[g.state]) > 0 {
			fmt.Fprintf(&sb, "%s\n\n%s\n\n", g.head, strings.Join(groups[g.state], "\n"))
		}
	}
	if sb.Len() == 0 {
		return "Nothing recent.", nil
	}
	return strings.TrimSpace(sb.String()), nil
}
