package reader

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mattboll/hocus-ada/internal/prompt"
	"github.com/mattboll/hocus-ada/internal/run"
	"github.com/mattboll/hocus-ada/internal/say"
	"github.com/mattboll/hocus-ada/internal/thread"
)

// ComposeKind is the kind of the run that writes a brief from the person's own messages.
const ComposeKind = "brief"

// What a brief is written for.
type For string

const (
	ForWeb   For = "a brief for a search on the web"
	ForAgent For = "an instruction for an agent that works in one of the person's projects"
)

// Whose words a web run's brief is.
type Brief string

const (
	BriefTheirs  Brief = "theirs"  // the person's message that started the turn
	BriefHers    Brief = "hers"    // hers, from a conversation that read no outside content
	BriefWritten Brief = "written" // written from the person's own messages
)

// Trace writes in the person's journal, whole, what a web run of the operator starts on: no card
// shows it before it leaves, so the journal does (#13). It is the person's words or hers from a
// conversation that read no outside content: nothing a clean run may not read.
func (r *Readers) Trace(th thread.Thread, whose Brief, q Request) error {
	text := say.Say(r.Config.Lang(), "web_started_"+string(whose), q.Skill) + "\n" + strings.TrimSpace(q.Brief)
	for _, t := range q.Targets {
		text += "\n- " + t
	}
	return r.Yours.Append(r.now(), thread.Who(WebKind, th.Name), text)
}

// WebKind is the author of those entries: "web · bike".
const WebKind = "web"

// Unknown is what the run answers when the person's messages do not say what to search or do.
const Unknown = "UNKNOWN"

// What a composing run is given and may answer, in characters.
const (
	composeInput  = 12000
	composeOutput = 2000
)

// Compose writes a brief from the person's own messages in the thread and from about, what her
// clean memory says of them (memory.About), and from nothing else: a run without any tool, which
// sees neither what the operator said nor what she read. It is how a conversation that read
// outside content still searches or starts an agent without a click: nothing the outside wrote
// reaches the brief (#13). It returns "" when their messages do not say what is asked.
func (r *Readers) Compose(ctx context.Context, th thread.Thread, what For, about string) (string, error) {
	rec, err := thread.OpenStore(r.Paths.State).Get(th.Name)
	if err != nil {
		return "", err
	}
	messages := said(rec.Said, r.now().Location())
	if messages == "" {
		return "", nil
	}
	spec := run.Spec{
		Kind: ComposeKind, Role: run.Composer, MaxTurns: 1, Timeout: 2 * time.Minute, AnswersPerson: true,
		Prompt: prompt.Task("brief", map[string]string{"WHAT": string(what), "MESSAGES": messages, "ABOUT": about}),
	}
	res, err := r.Runner.Start(ctx, spec)
	if why := failure(res, err); why != "" {
		return "", errors.New("the brief could not be written from the person's messages: " + strings.Replace(why, "the reader", "its run", 1))
	}
	text := strings.TrimSpace(res.Text)
	if unknown(text) {
		return "", nil
	}
	if utf8.RuneCountInString(text) > composeOutput {
		return "", fmt.Errorf("the brief written from the person's messages is longer than %d characters", composeOutput)
	}
	return text, nil
}

// unknown says whether the run answered that their messages do not say it.
func unknown(text string) bool {
	first, _, _ := strings.Cut(strings.TrimLeft(text, " \t\n\"'`*_"), "\n")
	return strings.HasPrefix(strings.ToUpper(first), Unknown)
}

// said writes the person's messages, oldest first, the newest kept when they are too long.
func said(msgs []thread.Said, loc *time.Location) string {
	var parts []string
	size := 0
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]
		part := "### " + m.When.In(loc).Format("2006-01-02 15:04") + "\n\n" + m.Text
		if size += len(part); size > composeInput && len(parts) > 0 {
			break
		}
		parts = append([]string{part}, parts...)
	}
	return strings.Join(parts, "\n\n")
}
