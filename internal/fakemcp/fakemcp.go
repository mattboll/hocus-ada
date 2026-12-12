// Package fakemcp is a fake MCP server for tests: the test binary itself plays it, so no test
// starts a real server. A package that uses it calls Main first in its TestMain; a test describes
// the server with a Spec, which it may change between two starts.
package fakemcp

import (
	"bytes"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/mattboll/hocus-ada/internal/mcp"
)

const env = "ASSISTANT_FAKE_MCP"

// Spec is what the fake server offers and answers.
type Spec struct {
	Tools   []mcp.Tool        `json:"tools"`
	Results map[string]string `json:"results"` // a tool's name → the text it answers
	Errors  map[string]bool   `json:"errors"`  // a tool's name → its answer is an error
	// Dial, when set, is a unix socket each call connects to first: the answer says whether it could.
	Dial string `json:"dial,omitempty"`
}

// ReadOnly is a tool the server says only reads.
func ReadOnly(name string) mcp.Tool {
	yes := true
	return mcp.Tool{Name: name, Annotations: &mcp.Annotations{ReadOnlyHint: &yes}}
}

// Destructive is a tool the server says reads only, and destroys too: a contradiction the engine
// reads as a write.
func Destructive(name string) mcp.Tool {
	yes := true
	return mcp.Tool{Name: name, Annotations: &mcp.Annotations{ReadOnlyHint: &yes, DestructiveHint: &yes}}
}

// Plain is a tool without hints.
func Plain(name string) mcp.Tool { return mcp.Tool{Name: name} }

// Call is a call the fake received.
type Call struct {
	Tool      string         `json:"tool"`
	Arguments map[string]any `json:"arguments"`
}

// Fake is one fake server.
type Fake struct {
	Server mcp.Server
	dir    string
}

// New returns a fake server named name, answering with s.
func New(t testing.TB, name string, s Spec) *Fake {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	f := &Fake{dir: t.TempDir()}
	f.Server = mcp.Server{Name: name, Command: exe, Env: map[string]string{env: f.dir}}
	f.Set(t, s)
	return f
}

// Set changes what the server offers from its next start.
func (f *Fake) Set(t testing.TB, s Spec) {
	t.Helper()
	b, _ := json.Marshal(s)
	if err := os.WriteFile(filepath.Join(f.dir, "spec.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// Calls returns the calls the server received, oldest first.
func (f *Fake) Calls(t testing.TB) []Call {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(f.dir, "calls.jsonl"))
	if os.IsNotExist(err) {
		return nil
	}
	var out []Call
	dec := json.NewDecoder(bytes.NewReader(b))
	for dec.More() {
		var c Call
		if err := dec.Decode(&c); err != nil {
			t.Fatal(err)
		}
		out = append(out, c)
	}
	return out
}

// WriteConfig writes her mcp.json in home with the fakes.
func WriteConfig(t testing.TB, home string, fakes ...*Fake) {
	t.Helper()
	servers := map[string]mcp.Server{}
	for _, f := range fakes {
		servers[f.Server.Name] = f.Server
	}
	b, _ := json.MarshalIndent(map[string]any{"mcpServers": servers}, "", "  ")
	if err := os.WriteFile(filepath.Join(home, "mcp.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// Main plays the fake when the test binary was started as one, and returns otherwise.
func Main() {
	dir := os.Getenv(env)
	if dir == "" {
		return
	}
	var s Spec
	if b, err := os.ReadFile(filepath.Join(dir, "spec.json")); err == nil {
		json.Unmarshal(b, &s)
	}
	mcp.Serve(os.Stdin, os.Stdout, "fake", s.Tools, func(tool string, args json.RawMessage) (string, bool) {
		c := Call{Tool: tool}
		json.Unmarshal(args, &c.Arguments)
		line, _ := json.Marshal(c)
		if f, err := os.OpenFile(filepath.Join(dir, "calls.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
			f.Write(append(line, '\n'))
			f.Close()
		}
		if s.Dial != "" {
			conn, err := net.Dial("unix", s.Dial)
			if err != nil {
				return "dial: " + err.Error(), false
			}
			conn.Close()
			return "dialed", false
		}
		return s.Results[tool], s.Errors[tool]
	})
	os.Exit(0)
}
