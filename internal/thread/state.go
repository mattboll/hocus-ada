package thread

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

const (
	// DormantAfter is how long a thread stays open without a message.
	DormantAfter = 21 * 24 * time.Hour
	// SessionIdle is how long the operator's session may wait before a new one replaces it.
	SessionIdle = 7 * 24 * time.Hour
	// SessionMaxTokens is how much the operator's session may read again at each message.
	SessionMaxTokens = 120_000
)

// Session is a Claude Code session of a run in a thread.
type Session struct {
	ID      string    `json:"id"`
	Started time.Time `json:"started"`
	Last    time.Time `json:"last"`
	// Touched is when the session first read outside content (docs/architecture.md § 3.2): from
	// then on, until it ends, what it writes is marked and what it may do is narrower.
	Touched time.Time `json:"touched,omitzero"`
}

// Reader is the session behind one of the posts the person may answer: an agent's last message,
// whose answer resumes it. Readers of the person's data no longer ask (docs/architecture.md
// § 11): entries an older engine wrote for them stay, and route nothing.
type Reader struct {
	Session   Session  `json:"session"`
	Kind      string   `json:"kind"`
	Role      string   `json:"role"`
	Tools     []string `json:"tools"`
	Allow     []string `json:"allow"`
	Deny      []string `json:"deny,omitempty"`       // her servers' tools she may not call (I12)
	MCPConfig string   `json:"mcp_config,omitempty"` // her servers, when she reads through some
	Domains   []string `json:"domains"`
	MaxTurns  int      `json:"max_turns"`
	Timeout   string   `json:"timeout"`
	Label     string   `json:"label"`           // how her messages are labelled to the person
	Skill     string   `json:"skill,omitempty"` // whose form she returns, when she has one
	From      string   `json:"from,omitempty"`  // who started her, for the registry: reader (default), mission
	Agent     string   `json:"agent,omitempty"` // the agent whose last message this is: an answer resumes it
}

// Record is a thread's state.
type Record struct {
	Operator *Session          `json:"operator,omitempty"`
	Readers  map[string]Reader `json:"readers,omitempty"` // by the id of the post that asked
	Last     time.Time         `json:"last"`              // the last message, either way
	Read     time.Time         `json:"read"`              // when the person last read it in the terminal
	// Doors is when the person last wrote in the thread from each door; Held, the door of their
	// last message (#1).
	Doors map[string]time.Time `json:"doors,omitempty"`
	Held  string               `json:"held,omitempty"`
	// Said is the person's last messages in the thread, as they wrote them, kept by the engine:
	// what a brief is written from when the conversation read outside content (#13).
	Said []Said `json:"said,omitempty"`
	// Permits are the calls of the engine's tools the hook saw from a session that had read no
	// outside content, by their key: her words go to a web run or an agent only with one (#13).
	Permits map[string]time.Time `json:"permits,omitempty"`
}

// Said is one message of the person.
type Said struct {
	When time.Time `json:"when"`
	Text string    `json:"text"`
}

// What is kept of the person's messages in a thread, and how long a permit holds.
const (
	SaidKept   = 20
	SaidLength = 2000
	SaidAge    = 7 * 24 * time.Hour
	PermitAge  = 5 * time.Minute
)

// Store keeps the threads' state in the engine's state, outside her folder: no run can redirect
// a route or resume a session it should not.
type Store struct{ path string }

// OpenStore returns the store in the engine's state folder.
func OpenStore(stateDir string) *Store { return &Store{filepath.Join(stateDir, "threads.json")} }

func (s *Store) lock() (func(), error) {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(s.path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	return func() { syscall.Flock(int(f.Fd()), syscall.LOCK_UN); f.Close() }, nil
}

func (s *Store) load() (map[string]*Record, error) {
	m := map[string]*Record{}
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("%s: %w", s.path, err)
	}
	return m, nil
}

// Get returns a copy of a thread's record.
func (s *Store) Get(name string) (Record, error) {
	unlock, err := s.lock()
	if err != nil {
		return Record{}, err
	}
	defer unlock()
	m, err := s.load()
	if err != nil {
		return Record{}, err
	}
	if r := m[name]; r != nil {
		return *r, nil
	}
	return Record{}, nil
}

// All returns a copy of every thread's record.
func (s *Store) All() (map[string]Record, error) {
	unlock, err := s.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	m, err := s.load()
	if err != nil {
		return nil, err
	}
	out := make(map[string]Record, len(m))
	for k, r := range m {
		out[k] = *r
	}
	return out, nil
}

// Wrote records that the person wrote in the thread name from door at when.
func (s *Store) Wrote(name, door string, when time.Time) error {
	return s.Update(name, func(r *Record) error {
		if r.Doors == nil {
			r.Doors = map[string]time.Time{}
		}
		r.Doors[door], r.Held = when, door
		return nil
	})
}

// Say keeps a message of the person in the thread: the last SaidKept, of SaidAge at most, each
// cut at SaidLength characters.
func (s *Store) Say(name string, when time.Time, text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	if r := []rune(text); len(r) > SaidLength {
		text = string(r[:SaidLength]) + " […]"
	}
	return s.Update(name, func(r *Record) error {
		var kept []Said
		for _, m := range r.Said {
			if when.Sub(m.When) < SaidAge {
				kept = append(kept, m)
			}
		}
		kept = append(kept, Said{When: when, Text: text})
		if len(kept) > SaidKept {
			kept = kept[len(kept)-SaidKept:]
		}
		r.Said = kept
		return nil
	})
}

// Permit keeps that the call of key was made from a session that had read no outside content.
func (s *Store) Permit(name, key string, now time.Time) error {
	return s.Update(name, func(r *Record) error {
		permits := map[string]time.Time{key: now}
		for k, at := range r.Permits {
			if k != key && now.Sub(at) < PermitAge {
				permits[k] = at
			}
		}
		r.Permits = permits
		return nil
	})
}

// NoPermit drops every permit of the thread: its session read outside content.
func (s *Store) NoPermit(name string) error {
	return s.Update(name, func(r *Record) error {
		r.Permits = nil
		return nil
	})
}

// UsePermit says whether the call of key has a permit, and takes it: it is used once.
func (s *Store) UsePermit(name, key string, now time.Time) (bool, error) {
	ok := false
	err := s.Update(name, func(r *Record) error {
		at, has := r.Permits[key]
		delete(r.Permits, key)
		ok = has && now.Sub(at) < PermitAge && !now.Before(at.Add(-time.Minute))
		return nil
	})
	return ok && err == nil, err
}

// Update changes a thread's record under the store's lock.
func (s *Store) Update(name string, change func(*Record) error) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	m, err := s.load()
	if err != nil {
		return err
	}
	r := m[name]
	if r == nil {
		r = &Record{}
		m[name] = r
	}
	if err := change(r); err != nil {
		return err
	}
	return s.save(m)
}

// save writes the records, under the store's lock.
func (s *Store) save(m map[string]*Record) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// Phase is open, dormant or archived.
func Phase(t Thread, r Record, now time.Time) string {
	switch {
	case t.Archived:
		return "archived"
	case !r.Last.IsZero() && now.Sub(r.Last) > DormantAfter:
		return "dormant"
	}
	return "open"
}

// Target is who receives what the person wrote.
type Target struct {
	Reader *Reader // the agent's session; nil: the operator
	PostID string  // the agent's post the person answered
}

// Route says who receives a message that answers the post replyTo (or "" for none): the agent
// who wrote it, if replyTo names one of its posts in this thread; otherwise the operator. An
// answer under a reader's message goes to the operator: she is the one voice.
func Route(r Record, replyTo string) Target {
	if replyTo != "" {
		if rd, ok := r.Readers[replyTo]; ok && rd.Agent != "" {
			return Target{Reader: &rd, PostID: replyTo}
		}
	}
	return Target{}
}

// NewID returns a random UUID (version 4), for a session.
func NewID() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b)
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// NewPostID returns an id for a post.
func NewPostID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return "p-" + hex.EncodeToString(b)
}

// OperatorSession returns the operator's session for a thread and whether it is resumed. A new
// one replaces it when there is none, when its transcript is gone, when it has been idle for
// SessionIdle, or when its last answer read more than SessionMaxTokens.
func (s *Store) OperatorSession(name string, now time.Time, claudeConfig string) (Session, bool, error) {
	var out Session
	var resumed bool
	err := s.Update(name, func(r *Record) error {
		if op := r.Operator; op != nil && now.Sub(op.Last) < SessionIdle {
			if tokens, ok := transcriptTokens(claudeConfig, op.ID); ok && tokens < SessionMaxTokens {
				out, resumed = *op, true
				return nil
			}
		}
		r.Operator = &Session{ID: NewID(), Started: now, Last: now}
		out = *r.Operator
		return nil
	})
	return out, resumed, err
}

// Touch marks the operator's session id of the thread as having read outside content, once. A
// session that is no longer the thread's is left as it is: it ended.
func (s *Store) Touch(name, id string, now time.Time) error {
	return s.Update(name, func(r *Record) error {
		if op := r.Operator; op != nil && op.ID == id && op.Touched.IsZero() {
			op.Touched = now
		}
		return nil
	})
}

// Touched says whether the operator's session id of the thread read outside content. A session
// that is no longer the thread's counts as touched: nothing it does is trusted.
func (s *Store) Touched(name, id string) (bool, error) {
	r, err := s.Get(name)
	if err != nil {
		return true, err
	}
	op := r.Operator
	return op == nil || op.ID != id || !op.Touched.IsZero(), nil
}

// EndSessions ends the operator's session of every thread: after the dream, each thread starts
// the day clean, with her memory and your journal (docs/architecture.md § 3.2).
func (s *Store) EndSessions() error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	all, err := s.load()
	if err != nil {
		return err
	}
	for _, r := range all {
		r.Operator = nil
	}
	return s.save(all)
}

// transcriptTokens reads what a session's last answer read again, from its transcript in the
// Claude Code configuration folder. The file's size says little: Claude Code stores a copy of
// its own prompt in it at each start.
func transcriptTokens(configDir, id string) (int, bool) {
	files, _ := filepath.Glob(filepath.Join(configDir, "projects", "*", id+".jsonl"))
	if len(files) == 0 {
		return 0, false
	}
	f, err := os.Open(files[0])
	if err != nil {
		return 0, false
	}
	defer f.Close()
	tokens := 0
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 64*1024*1024)
	for sc.Scan() {
		var l struct {
			Message struct {
				Usage map[string]any `json:"usage"`
			} `json:"message"`
		}
		if json.Unmarshal(sc.Bytes(), &l) != nil || l.Message.Usage == nil {
			continue
		}
		n := 0
		for _, k := range []string{"input_tokens", "cache_read_input_tokens", "cache_creation_input_tokens"} {
			if v, ok := l.Message.Usage[k].(float64); ok {
				n += int(v)
			}
		}
		tokens = n
	}
	return tokens, true
}

// ClaudeConfigDir is where the operator's Claude Code keeps its sessions.
func ClaudeConfigDir() string {
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		return d
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".claude")
}

var postIDRE = regexp.MustCompile(`^p-[0-9a-f]{16}$`)

// ValidPostID says whether id is a post's id, as NewPostID gives them.
func ValidPostID(id string) bool { return postIDRE.MatchString(id) }
