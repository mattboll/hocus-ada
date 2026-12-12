package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Server is a server of her mcp.json.
type Server struct {
	Name    string            `json:"-"`
	Type    string            `json:"type,omitempty"` // stdio when empty
	Command string            `json:"command,omitempty"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	URL     string            `json:"url,omitempty"`
}

// Stdio says whether the engine can start the server itself.
func (s Server) Stdio() bool { return (s.Type == "" || s.Type == "stdio") && s.Command != "" }

// Servers reads the servers of mcp.json in her folder, by name; a missing file has none.
func Servers(home string) (map[string]Server, error) {
	b, err := os.ReadFile(filepath.Join(home, "mcp.json"))
	if errors.Is(err, os.ErrNotExist) {
		return map[string]Server{}, nil
	}
	if err != nil {
		return nil, err
	}
	var f struct {
		MCPServers map[string]Server `json:"mcpServers"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("mcp.json: %w", err)
	}
	out := map[string]Server{}
	for name, s := range f.MCPServers {
		s.Name = name
		out[name] = s
	}
	return out, nil
}

// Names returns the names of servers, sorted.
func Names(servers map[string]Server) []string {
	out := make([]string, 0, len(servers))
	for n := range servers {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// ErrNotReachable means the engine cannot talk to a server itself: it is not a stdio server.
var ErrNotReachable = errors.New("not reachable by the engine yet (only stdio servers are)")

// ErrRefused means the server answered a request with an error: it did not do it.
var ErrRefused = errors.New("the server refused the request")

// Timeout bounds each request to a server.
const Timeout = 30 * time.Second

// Client talks to one server, which it started.
type Client struct {
	Server  Server
	Timeout time.Duration
	cmd     *exec.Cmd
	in      io.WriteCloser
	mu      sync.Mutex
	next    int
	lines   chan []byte
	done    chan struct{}
}

// Start starts the server in dir and initializes it.
func Start(ctx context.Context, s Server, dir string) (*Client, error) {
	if !s.Stdio() {
		return nil, fmt.Errorf("%s: %w", s.Name, ErrNotReachable)
	}
	cmd := exec.Command(s.Command, s.Args...)
	cmd.Dir = dir
	cmd.Env = os.Environ()
	for k, v := range s.Env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Stderr = io.Discard
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("%s: %w", s.Name, err)
	}
	c := &Client{Server: s, Timeout: Timeout, cmd: cmd, in: in, lines: make(chan []byte, 16), done: make(chan struct{})}
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 64*1024), 64*1024*1024)
	go func() {
		defer close(c.done)
		for sc.Scan() {
			c.lines <- append([]byte(nil), sc.Bytes()...)
		}
	}()
	var init struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if err := c.request(ctx, "initialize", map[string]any{
		"protocolVersion": "2025-06-18", "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "assistant", "version": "1"},
	}, &init); err != nil {
		c.Close()
		return nil, fmt.Errorf("%s: initialize: %w", s.Name, err)
	}
	c.notify("notifications/initialized")
	return c, nil
}

// Close stops the server and everything it started.
func (c *Client) Close() error {
	c.in.Close()
	if c.cmd.Process != nil {
		syscall.Kill(-c.cmd.Process.Pid, syscall.SIGKILL)
	}
	c.cmd.Wait()
	return nil
}

func (c *Client) notify(method string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": method})
	c.in.Write(append(b, '\n'))
}

// request sends a request and waits for its answer, skipping what is not it (notifications,
// requests of the server, which the engine does not serve).
func (c *Client) request(ctx context.Context, method string, params any, result any) error {
	c.mu.Lock()
	c.next++
	id := c.next
	b, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	if err == nil {
		_, err = c.in.Write(append(b, '\n'))
	}
	c.mu.Unlock()
	if err != nil {
		return err
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = Timeout
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return fmt.Errorf("%s: no answer to %s in %s", c.Server.Name, method, timeout)
		case <-c.done:
			return fmt.Errorf("%s: the server stopped", c.Server.Name)
		case line := <-c.lines:
			var resp struct {
				ID     *json.RawMessage `json:"id"`
				Method string           `json:"method"`
				Result json.RawMessage  `json:"result"`
				Error  *struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			if json.Unmarshal(line, &resp) != nil || resp.ID == nil || resp.Method != "" {
				continue
			}
			var got int
			if json.Unmarshal(*resp.ID, &got) != nil || got != id {
				continue
			}
			if resp.Error != nil {
				return fmt.Errorf("%w: %s: %s", ErrRefused, method, resp.Error.Message)
			}
			if result == nil {
				return nil
			}
			return json.Unmarshal(resp.Result, result)
		}
	}
}

// ListTools returns every tool of the server, all pages.
func (c *Client) ListTools(ctx context.Context) ([]Tool, error) {
	var all []Tool
	cursor := ""
	for page := 0; page < 100; page++ {
		params := map[string]any{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		var r struct {
			Tools      []Tool `json:"tools"`
			NextCursor string `json:"nextCursor"`
		}
		if err := c.request(ctx, "tools/list", params, &r); err != nil {
			return nil, err
		}
		all = append(all, r.Tools...)
		if r.NextCursor == "" {
			return all, nil
		}
		cursor = r.NextCursor
	}
	return nil, fmt.Errorf("%s: too many pages of tools", c.Server.Name)
}

// CallTool calls a tool and returns the text of its result, and whether the server says it failed.
func (c *Client) CallTool(ctx context.Context, name string, args map[string]any) (string, bool, error) {
	if args == nil {
		args = map[string]any{}
	}
	var r struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := c.request(ctx, "tools/call", map[string]any{"name": name, "arguments": args}, &r); err != nil {
		return "", false, err
	}
	var parts []string
	for _, b := range r.Content {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n"), r.IsError, nil
}
