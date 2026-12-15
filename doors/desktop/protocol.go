// Package desktop is the desktop app's door (docs/conversations.md § 8): the half the doors'
// service starts, which carries the contract and keeps the conversation, and what the window
// needs to talk to it. The window itself, which needs a graphical toolkit, is a module of its own
// (assistant-door-desktop), so that the engine keeps no dependency.
package desktop

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/mattboll/hocus-ada/internal/door"
)

// Who wrote an item of a thread.
const (
	Her = "her"
	You = "you"
)

// Item is one message of a thread, as the window shows it.
type Item struct {
	ID       string        `json:"id"`
	Thread   string        `json:"thread"`
	From     string        `json:"from"` // her, you
	Label    string        `json:"label,omitempty"`
	Headline string        `json:"headline,omitempty"`
	Text     string        `json:"text,omitempty"`
	Buttons  []door.Button `json:"buttons,omitempty"`
	Ask      string        `json:"ask,omitempty"`
	Chosen   string        `json:"chosen,omitempty"` // the choice clicked, once
	ChosenAt time.Time     `json:"chosen_at,omitzero"`
	ChosenIn string        `json:"chosen_in,omitempty"` // the other door it was clicked in
	// Copy marks what was said in another door, In: shown, without ringing nor counting as
	// unread (#1).
	Copy    bool      `json:"copy,omitempty"`
	In      string    `json:"in,omitempty"`
	Ref     string    `json:"ref,omitempty"`   // the window's own id for a message of yours
	Files   []string  `json:"files,omitempty"` // given with a message of yours, in her inbox
	ReplyTo string    `json:"reply_to,omitempty"`
	When    time.Time `json:"when"`
}

// Thread is one of her threads, as the window lists it.
type Thread struct {
	Name     string `json:"name"`
	Title    string `json:"title"`
	Archived bool   `json:"archived,omitempty"`
}

// What the door tells the window.
const (
	State  = "state"  // everything: Threads and Items
	Added  = "item"   // an item: Item
	Typing = "typing" // she is answering in Thread, or has finished: On
	Change = "thread" // a thread opened, renamed or put away: Threads[0]
	Chosen = "chosen" // a button was clicked: Item, with its choice
	Seen   = "read"   // the person has seen Thread up to the item ID
)

// ToWindow is a line from the door to the window.
type ToWindow struct {
	Type    string   `json:"type"`
	Threads []Thread `json:"threads,omitempty"`
	Items   []Item   `json:"items,omitempty"`
	Item    *Item    `json:"item,omitempty"`
	Thread  string   `json:"thread,omitempty"`
	On      bool     `json:"on,omitempty"`
	ID      string   `json:"id,omitempty"`
	// In a state: how far the person has seen each thread, and where she is answering.
	Read map[string]string `json:"read,omitempty"`
	Busy []string          `json:"busy,omitempty"`
}

// What the window tells the door.
const (
	Write  = "message" // the person wrote: Thread, Text, Files, ReplyTo
	Click  = "answer"  // the person clicked: Ask, Choice
	Rework = "thread"  // the person opened, renamed or put away a thread: Action, Thread, Title
	Look   = "read"    // the person has seen Thread up to the item ID
)

// FromWindow is a line from the window to the door.
type FromWindow struct {
	Type    string   `json:"type"`
	Thread  string   `json:"thread,omitempty"`
	Text    string   `json:"text,omitempty"`
	Files   []string `json:"files,omitempty"`
	ReplyTo string   `json:"reply_to,omitempty"`
	Ask     string   `json:"ask,omitempty"`
	Choice  string   `json:"choice,omitempty"`
	Action  string   `json:"action,omitempty"` // created, renamed, archived
	Title   string   `json:"title,omitempty"`
	Ref     string   `json:"ref,omitempty"` // a message's own id, given back on its item once carried
	ID      string   `json:"id,omitempty"`
}

// Socket is where the door waits for the window: in the person's runtime folder, which only
// they can reach.
func Socket() string {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = filepath.Join(os.TempDir(), fmt.Sprintf("assistant-%d", os.Getuid()))
	}
	return filepath.Join(dir, "assistant", "desktop.sock")
}

// Dial connects a window to the door.
func Dial() (net.Conn, error) { return net.Dial("unix", Socket()) }

// Lines writes values as JSON lines, one writer at a time.
type Lines struct {
	mu sync.Mutex
	w  io.Writer
}

// NewLines writes to w.
func NewLines(w io.Writer) *Lines { return &Lines{w: w} }

// Send writes v as one line.
func (l *Lines) Send(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	_, err = l.w.Write(append(b, '\n'))
	return err
}
