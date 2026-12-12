package door

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// Outbox holds the messages waiting for a door: one file per message in the engine's state, so
// that a background run, a terminal or a turn can give one to the doors' service, which posts it
// when a door can take it.
type Outbox struct{ dir string }

// OpenOutbox returns the outbox in the engine's state folder.
func OpenOutbox(stateDir string) Outbox { return Outbox{filepath.Join(stateDir, "outbox")} }

// Put queues a command. A post without a thread goes to the general one.
func (o Outbox) Put(c Command) error {
	if c.Type == Post && !ValidThread(c.Thread) {
		c.Thread = General
	}
	if err := os.MkdirAll(o.dir, 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	name := fmt.Sprintf("%020d-%d", time.Now().UnixNano(), os.Getpid())
	tmp := filepath.Join(o.dir, "."+name+".tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(o.dir, name+".json"))
}

// Flush hands each queued command to send, oldest first, and removes those sent; it stops at the
// first that send refuses.
func (o Outbox) Flush(send func(Command) bool) error {
	names, err := filepath.Glob(filepath.Join(o.dir, "*.json"))
	if err != nil {
		return err
	}
	sort.Strings(names)
	for _, n := range names {
		b, err := os.ReadFile(n)
		if err != nil {
			continue
		}
		var c Command
		if json.Unmarshal(b, &c) != nil {
			os.Remove(n)
			continue
		}
		if !send(c) {
			return nil
		}
		os.Remove(n)
	}
	return nil
}
