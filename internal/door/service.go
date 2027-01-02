package door

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/journal"
	"github.com/mattboll/hocus-ada/internal/say"
)

// Program is the executable of a door: assistant-door-<name>, next to the engine or on PATH.
func Program(p home.Paths, name string) (string, error) {
	exe := "assistant-door-" + name
	if next := filepath.Join(filepath.Dir(p.Engine), exe); isExec(next) {
		return next, nil
	}
	return exec.LookPath(exe)
}

func isExec(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir() && info.Mode()&0o111 != 0
}

// Incoming is a message of the person, as the service hands it to the turns.
type Incoming struct {
	Door  string
	Event Event
}

// Handler answers the person's messages; the service calls it from one worker, with the
// messages of one thread at a time.
type Handler func(ctx context.Context, batch []Incoming)

// ThreadsFunc returns her threads as the doors know them.
type ThreadsFunc func() (map[string]ThreadInfo, error)

// Recent is how long, after the person wrote or clicked in a thread from a door, what is said in
// that thread goes to that door rather than to the main one (#1).
const Recent = 30 * time.Minute

// Service starts the doors, carries what they say to the engine and what the engine says to the
// door the person last used in the thread, or the main door.
type Service struct {
	Paths   home.Paths
	Config  home.Config
	Outbox  Outbox
	Threads ThreadsFunc
	// ThreadChanged is called when the person creates, renames or puts away a thread in a door.
	ThreadChanged func(e Event)
	Handle        Handler
	Log           *log.Logger
	// RestartAfter is how long a door that stopped waits before it is started again.
	RestartAfter time.Duration
	// Tick is how often the service looks at its doors and its outbox.
	Tick time.Duration
	// Proposal takes a click on a proposal's button, before any other route; it returns false
	// when the click is not on a proposal.
	Proposal func(e Event) bool
	// Notify shows a post on the desktop; used when no messaging app is set up.
	Notify func(Command) bool
	// AgentAsk tells, for an agent's approval request, where to ask the person and whether its
	// project's policy allows it by itself. Without it, an agent's request is refused.
	AgentAsk func(agent, tool string, input map[string]any) (AgentAsk, error)
	// AgentAnswered is told the person's answer to an agent's request: "yes", "no", or "" for none.
	AgentAnswered func(agent, choice string)

	once   sync.Once
	mu     sync.Mutex
	doors  map[string]*proc
	asks   map[string]*waitingAsk
	known  map[string]ThreadInfo
	recent map[string]used // thread → the door the person last wrote or clicked in it
	queue  chan Incoming
	events chan Incoming
}

type used struct {
	door string
	at   time.Time
}

type proc struct {
	name    string
	cmd     *exec.Cmd
	enc     *Encoder
	stdin   io.Closer
	ready   bool
	alive   bool
	copies  bool // it keeps the whole conversation (#1)
	started time.Time
	wmu     sync.Mutex
}

func (s *Service) logf(format string, args ...any) {
	if s.Log != nil {
		s.Log.Printf(format, args...)
	}
}

// Inbox is where the doors put the files the person sends.
func (s *Service) Inbox() string { return filepath.Join(s.Paths.Home, "inbox") }

// Run serves until ctx ends.
func (s *Service) Run(ctx context.Context) error {
	if s.RestartAfter == 0 {
		s.RestartAfter = 30 * time.Second
	}
	if s.Tick == 0 {
		s.Tick = 2 * time.Second
	}
	s.init()
	if err := os.MkdirAll(s.Inbox(), 0o700); err != nil {
		return err
	}
	go s.work(ctx)
	tick := time.NewTicker(s.Tick)
	defer tick.Stop()
	defer s.stopAll()
	for {
		s.revive()
		s.flush()
		s.followThreads()
		select {
		case <-ctx.Done():
			return nil
		case in := <-s.events:
			s.handle(ctx, in)
		case <-tick.C:
		}
	}
}

func (s *Service) init() {
	s.once.Do(func() {
		s.doors = map[string]*proc{}
		s.asks = map[string]*waitingAsk{}
		s.queue = make(chan Incoming, 256)
		s.events = make(chan Incoming, 256)
	})
}

func (s *Service) start(name string) {
	prog, err := Program(s.Paths, name)
	p := &proc{name: name, started: time.Now()}
	s.mu.Lock()
	s.doors[name] = p
	s.mu.Unlock()
	if err != nil {
		s.logf("door %s: %v", name, err)
		return
	}
	if err := os.MkdirAll(s.Paths.DoorConfig, 0o700); err != nil {
		s.logf("door %s: %v", name, err)
		return
	}
	cmd := exec.Command(prog, "run", s.Paths.DoorConfig)
	stdin, err1 := cmd.StdinPipe()
	stdout, err2 := cmd.StdoutPipe()
	logf, _ := os.OpenFile(filepath.Join(s.Paths.State, "door-"+name+".log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	cmd.Stderr = logf
	if err := errors.Join(err1, err2, cmd.Start()); err != nil {
		s.logf("door %s: %v", name, err)
		return
	}
	p.cmd, p.enc, p.stdin, p.alive = cmd, NewEncoder(stdin), stdin, true
	go func() {
		Read(stdout, s.Inbox(), func(e Event) { s.events <- Incoming{Door: name, Event: e} },
			func(line string, err error) { s.logf("door %s: dropped %q: %v", name, line, err) })
		cmd.Wait()
		if logf != nil {
			logf.Close()
		}
		s.mu.Lock()
		p.alive, p.ready = false, false
		s.mu.Unlock()
		s.logf("door %s stopped", name)
	}()
}

func (s *Service) stopAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.doors {
		if p.alive && p.cmd != nil && p.cmd.Process != nil {
			p.stdin.Close()
			p.cmd.Process.Kill()
		}
	}
}

// revive starts the doors not running, at most once every RestartAfter each.
func (s *Service) revive() {
	for _, name := range s.Config.Doors {
		s.mu.Lock()
		p := s.doors[name]
		due := p == nil || !p.alive && time.Since(p.started) >= s.RestartAfter
		s.mu.Unlock()
		if due {
			s.start(name)
		}
	}
}

// send gives a command to a door; false when it cannot take it.
func (s *Service) send(name string, c Command) bool {
	s.mu.Lock()
	p := s.doors[name]
	ok := p != nil && p.alive && p.enc != nil
	s.mu.Unlock()
	if !ok {
		return false
	}
	p.wmu.Lock()
	defer p.wmu.Unlock()
	return p.enc.Encode(c) == nil
}

// Main is the main door: the first door of the configuration that is running and ready.
func (s *Service) Main() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, name := range s.Config.Doors {
		if p := s.doors[name]; p != nil && p.alive && p.ready {
			return name
		}
	}
	return ""
}

// remember records that the person wrote or clicked in thread from door now.
func (s *Service) remember(door, thread string) {
	if thread == "" {
		thread = General
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.recent == nil {
		s.recent = map[string]used{}
	}
	s.recent[thread] = used{door: door, at: time.Now()}
}

// DoorFor is the door what is said in thread goes to: the one the person wrote or clicked in it
// from within Recent, while it is ready; the main door otherwise (#1).
func (s *Service) DoorFor(thread string) string {
	if thread == "" {
		thread = General
	}
	s.mu.Lock()
	u, ok := s.recent[thread]
	if ok && time.Since(u.at) < Recent {
		if p := s.doors[u.door]; p != nil && p.alive && p.ready {
			s.mu.Unlock()
			return u.door
		}
	}
	s.mu.Unlock()
	return s.Main()
}

func (s *Service) flush() {
	if s.Main() == "" {
		if len(s.Config.Doors) == 0 && s.Notify != nil {
			s.Outbox.Flush(s.Notify)
		}
		return
	}
	s.Outbox.Flush(func(c Command) bool {
		if c.Copy { // said where no door of the service is, the terminal: a copy only
			s.copy(c, "")
			return true
		}
		to := s.DoorFor(c.Thread)
		if !s.send(to, c) {
			return false
		}
		if c.Type == Post {
			s.copy(c, to)
		}
		return true
	})
}

// Keeps says whether door keeps the whole conversation: it takes copies of the other doors.
func (s *Service) Keeps(door string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.doors[door]
	return p != nil && p.alive && p.ready && p.copies
}

// copy sends c, said in the door from, to the doors that keep the whole conversation, from
// excepted. A door that is not running misses it (#1).
func (s *Service) copy(c Command, from string) {
	c.Copy = true
	if c.From == "" {
		c.From = from
	}
	s.mu.Lock()
	var to []string
	for _, name := range s.Config.Doors {
		if p := s.doors[name]; name != from && p != nil && p.alive && p.ready && p.copies {
			to = append(to, name)
		}
	}
	s.mu.Unlock()
	for _, name := range to {
		s.send(name, c)
	}
}

// copyID is the id of a copy of the person's message: no click or answer comes back to it.
func copyID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return "c-" + hex.EncodeToString(b)
}

// yoursCopy is the copy of a message the person wrote in a door, for the doors that keep the
// whole conversation.
func (s *Service) yoursCopy(door string, e Event) Command {
	th := e.Thread
	if th == "" {
		th = General
	}
	text := e.Text
	for _, f := range e.Files {
		text += "\n(" + filepath.Base(f) + ")"
	}
	return Command{Type: Post, ID: copyID(), Thread: th, Title: s.threads()[th].Title, Yours: true, From: door,
		Label: say.Say(s.Config.Lang(), "you_in_door", Title(door)), Headline: firstLine(text), Text: text}
}

// Title is a door's name as the person reads it: slack, Slack.
func Title(door string) string {
	if door == "" {
		return ""
	}
	return strings.ToUpper(door[:1]) + door[1:]
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return line
}

func (s *Service) threads() map[string]ThreadInfo {
	if s.Threads == nil {
		return map[string]ThreadInfo{}
	}
	t, err := s.Threads()
	if err != nil {
		s.logf("threads: %v", err)
		return map[string]ThreadInfo{}
	}
	return t
}

// followThreads opens or closes in the main door, and in the doors that keep the whole
// conversation, the threads the engine opened or put away.
func (s *Service) followThreads() {
	main := s.Main()
	if main == "" {
		return
	}
	to := []string{main}
	s.mu.Lock()
	for _, name := range s.Config.Doors {
		if p := s.doors[name]; name != main && p != nil && p.alive && p.ready && p.copies {
			to = append(to, name)
		}
	}
	s.mu.Unlock()
	send := func(c Command) {
		for _, name := range to {
			s.send(name, c)
		}
	}
	now := s.threads()
	if s.known == nil {
		s.known = now
		return
	}
	for name, t := range now {
		before, had := s.known[name]
		switch {
		case !t.Archived && (!had || before.Archived):
			send(Command{Type: Open, Thread: name, Title: t.Title})
		case t.Archived && had && !before.Archived:
			send(Command{Type: Close, Thread: name})
		case had && t.Title != before.Title:
			send(Command{Type: Rename, Thread: name, Title: t.Title})
		}
	}
	s.known = now
}

func (s *Service) handle(ctx context.Context, in Incoming) {
	e := in.Event
	switch e.Type {
	case Ready:
		s.mu.Lock()
		if p := s.doors[in.Door]; p != nil {
			p.ready, p.copies = true, e.Copies
		}
		s.mu.Unlock()
		s.send(in.Door, Command{Type: Hello, Threads: s.threads(), Inbox: s.Inbox()})
	case Log:
		s.logf("door %s: %s", in.Door, e.Text)
	case Message:
		s.remember(in.Door, e.Thread)
		if !s.Keeps(in.Door) {
			s.copy(s.yoursCopy(in.Door, e), in.Door)
		}
		s.queue <- in
	case Answer:
		s.remember(in.Door, e.Thread)
		if !s.Keeps(in.Door) {
			s.copy(Command{Type: Chosen, Thread: e.Thread, Ask: e.Ask, Choice: e.Choice}, in.Door)
		}
		if s.Proposal != nil && s.Proposal(e) {
			return
		}
		s.mu.Lock()
		w, ok := s.asks[e.Ask]
		s.mu.Unlock()
		if ok {
			select {
			case w.ch <- e.Choice:
			default:
			}
			return
		}
		// A card the engine no longer waits on (decided, past its time, or from before an update):
		// logged and ignored, the person told on that door; she is not woken.
		s.logf("door %s: a click on %s, which nothing waits on: ignored", in.Door, e.Ask)
		text := say.Say(s.Config.Lang(), "no_longer_waiting")
		s.send(in.Door, Command{Type: Post, Thread: e.Thread, Headline: text, Text: text})
	case ThreadEv:
		if s.ThreadChanged != nil {
			s.ThreadChanged(e)
		}
		s.known = s.threads()
	case Stranger:
		// Nothing is passed on: the text is outside content.
		// Who wrote, never what: a stranger's words reach neither her nor her memory.
		journal.OpenYours(s.Paths).Append(time.Now(), "stranger · "+in.Door, fmt.Sprintf("%s wrote; not passed on.", e.Who))
		text := say.Say(s.Config.Lang(), "stranger", in.Door)
		s.Outbox.Put(Command{Type: Post, Thread: General, Headline: text, Text: text})
	}
}

// work answers the person's messages: those of one thread together, one exchange at a time.
func (s *Service) work(ctx context.Context) {
	for {
		var first Incoming
		select {
		case <-ctx.Done():
			return
		case first = <-s.queue:
		}
		batch, others := []Incoming{first}, []Incoming{}
	more:
		for {
			select {
			case x := <-s.queue:
				if x.Event.Thread == first.Event.Thread {
					batch = append(batch, x)
				} else {
					others = append(others, x)
				}
			default:
				break more
			}
		}
		for _, x := range others {
			s.queue <- x
		}
		on, off := true, false
		for _, m := range batch {
			s.send(m.Door, Command{Type: Typing, Place: m.Event.Place, Ref: m.Event.Ref, On: &on})
		}
		if s.Handle != nil {
			s.Handle(ctx, batch)
		}
		for _, m := range batch {
			s.send(m.Door, Command{Type: Typing, Place: m.Event.Place, Ref: m.Event.Ref, On: &off})
		}
	}
}
