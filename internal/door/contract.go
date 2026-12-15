// Package door is the doors' side of the engine: the contract a door speaks, in JSON lines on its
// standard input and output, and the service that starts the doors and carries the threads
// (docs/conversations.md § 4). A door is a separate program, in any language.
package door

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Types of the events a door sends.
const (
	Ready    = "ready"    // connected
	Message  = "message"  // the person wrote
	Answer   = "answer"   // the person clicked a button
	ThreadEv = "thread"   // the person created, renamed or put away a thread on their side
	Stranger = "stranger" // someone else wrote: nothing is passed on
	Log      = "log"      // a line for the engine's log
)

// Types of the commands the engine sends.
const (
	Hello  = "hello"
	Post   = "post"
	Typing = "typing"
	Open   = "open"
	Close  = "close"
	Rename = "rename"
	// Chosen tells a door that keeps the whole conversation that the person clicked Choice on
	// the post Ask in the door From (#1).
	Chosen = "chosen"
)

// Event is what a door tells the engine.
type Event struct {
	Type    string   `json:"type"`
	Thread  string   `json:"thread,omitempty"`
	Place   string   `json:"place,omitempty"` // where, for the typing indicator
	Ref     string   `json:"ref,omitempty"`   // which message, for the typing indicator
	When    string   `json:"when,omitempty"`  // when the person wrote, RFC 3339
	Text    string   `json:"text,omitempty"`
	Files   []string `json:"files,omitempty"`    // attached files, in the inbox
	ReplyTo string   `json:"reply_to,omitempty"` // the id of the post the person answers
	Ask     string   `json:"ask,omitempty"`      // the post whose button was clicked
	Choice  string   `json:"choice,omitempty"`
	Action  string   `json:"action,omitempty"` // created, renamed, archived
	Title   string   `json:"title,omitempty"`
	Who     string   `json:"who,omitempty"` // a stranger's identifier
	// Copies, on ready: the door keeps the whole conversation, and takes a copy of what is said
	// in the other doors (#1).
	Copies bool `json:"copies,omitempty"`
}

// Button is a choice under a post.
type Button struct {
	Choice string `json:"choice"`
	Label  string `json:"label"`
	Style  string `json:"style,omitempty"` // primary, danger
}

// ThreadInfo is a thread as the doors know it.
type ThreadInfo struct {
	Title    string `json:"title"`
	Archived bool   `json:"archived"`
}

// Command is what the engine tells a door.
type Command struct {
	Type     string   `json:"type"`
	ID       string   `json:"id,omitempty"` // a post's id, sent back as reply_to or ask
	Thread   string   `json:"thread,omitempty"`
	Title    string   `json:"title,omitempty"`
	Headline string   `json:"headline,omitempty"` // the first line, enough on its own
	Text     string   `json:"text,omitempty"`
	Label    string   `json:"label,omitempty"` // above the post: who it comes from
	Buttons  []Button `json:"buttons,omitempty"`
	// Answer says how to answer where the buttons are not shown: a command line. A door that
	// shows the buttons leaves it out; one that cannot (a notification, the terminal) shows it.
	Answer  string                `json:"answer,omitempty"`
	Ask     string                `json:"ask,omitempty"`
	Choice  string                `json:"choice,omitempty"` // in chosen
	Place   string                `json:"place,omitempty"`
	Ref     string                `json:"ref,omitempty"`
	On      *bool                 `json:"on,omitempty"`
	Threads map[string]ThreadInfo `json:"threads,omitempty"`
	Inbox   string                `json:"inbox,omitempty"`
	// Copy marks a post said in another door, sent to the doors that keep the whole
	// conversation: shown without ringing, not counted as unread (#1). From names that door.
	Copy bool   `json:"copy,omitempty"`
	From string `json:"from,omitempty"`
	// Yours marks a copy of a message the person wrote in the door From.
	Yours bool `json:"yours,omitempty"`
}

// General is the thread that takes what has no topic yet; it always exists.
const General = "general"

var threadName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// ValidThread says whether name can be a thread's name.
func ValidThread(name string) bool { return threadName.MatchString(name) }

var idRE = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

// ParseWhen reads a door's time: RFC 3339, or a local time without zone.
func ParseWhen(s string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t, nil
	}
	return time.ParseInLocation("2006-01-02T15:04:05.999999999", s, time.Local)
}

// Decode reads one event and checks what the engine relies on. inbox is the folder where
// attached files must be. An event that fails is an error, never half used.
func Decode(line []byte, inbox string) (Event, error) {
	var e Event
	if err := json.Unmarshal(line, &e); err != nil {
		return Event{}, fmt.Errorf("not a JSON object: %w", err)
	}
	switch e.Type {
	case Ready, Log:
	case Message:
		if e.Thread != "" && !ValidThread(e.Thread) {
			return Event{}, fmt.Errorf("message: bad thread %q", e.Thread)
		}
		if e.When != "" {
			if _, err := ParseWhen(e.When); err != nil {
				return Event{}, fmt.Errorf("message: bad time %q", e.When)
			}
		}
		if e.ReplyTo != "" && !idRE.MatchString(e.ReplyTo) {
			return Event{}, fmt.Errorf("message: bad reply_to %q", e.ReplyTo)
		}
		for _, f := range e.Files {
			if !inInbox(f, inbox) {
				return Event{}, fmt.Errorf("message: file %q is not in the inbox", f)
			}
		}
	case Answer:
		if !idRE.MatchString(e.Ask) || e.Choice == "" {
			return Event{}, errors.New("answer: needs ask and choice")
		}
	case ThreadEv:
		if !ValidThread(e.Thread) {
			return Event{}, fmt.Errorf("thread: bad name %q", e.Thread)
		}
		switch e.Action {
		case "created", "renamed", "archived":
		default:
			return Event{}, fmt.Errorf("thread: unknown action %q", e.Action)
		}
	case Stranger:
	default:
		return Event{}, fmt.Errorf("unknown event %q", e.Type)
	}
	return e, nil
}

func inInbox(f, inbox string) bool {
	if inbox == "" || !filepath.IsAbs(f) {
		return false
	}
	rel, err := filepath.Rel(inbox, filepath.Clean(f))
	return err == nil && rel != "." && !strings.HasPrefix(rel, "..")
}

// Encoder writes JSON lines.
type Encoder struct{ w io.Writer }

// NewEncoder writes to w.
func NewEncoder(w io.Writer) *Encoder { return &Encoder{w} }

// Encode writes v as one line.
func (e *Encoder) Encode(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = e.w.Write(append(b, '\n'))
	return err
}

// Read calls fn for each valid event read from r until it ends; invalid lines go to bad.
func Read(r io.Reader, inbox string, fn func(Event), bad func(line string, err error)) error {
	s := bufio.NewScanner(r)
	s.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		if line == "" {
			continue
		}
		e, err := Decode([]byte(line), inbox)
		if err != nil {
			if bad != nil {
				bad(line, err)
			}
			continue
		}
		fn(e)
	}
	return s.Err()
}
