package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The test binary plays a server when FAKE_MCP names a mode.
func TestMain(m *testing.M) {
	if mode := os.Getenv("FAKE_MCP"); mode != "" {
		fakeServer(mode)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func fakeServer(mode string) {
	yes, no := true, false
	page1 := []Tool{{Name: "search", Annotations: &Annotations{ReadOnlyHint: &yes}}, {Name: "delete", Annotations: &Annotations{ReadOnlyHint: &yes, DestructiveHint: &yes}}}
	page2 := []Tool{{Name: "send", Annotations: &Annotations{ReadOnlyHint: &no}}, {Name: "plain"}}
	if mode == "child" {
		c := exec.Command("sleep", "60")
		c.Start()
		os.WriteFile(os.Getenv("FAKE_MCP_PID"), []byte(strconv.Itoa(c.Process.Pid)), 0o600)
	}
	enc := json.NewEncoder(os.Stdout)
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		var req struct {
			ID     any             `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		json.Unmarshal(sc.Bytes(), &req)
		if req.ID == nil {
			continue
		}
		reply := func(result any) { enc.Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result}) }
		switch req.Method {
		case "initialize":
			// A notification first, which the client skips.
			enc.Encode(map[string]any{"jsonrpc": "2.0", "method": "notifications/message"})
			reply(map[string]any{"protocolVersion": "2025-06-18"})
			if mode == "exit" {
				os.Exit(0)
			}
		case "tools/list":
			if mode == "silent" {
				continue
			}
			var p struct{ Cursor string }
			json.Unmarshal(req.Params, &p)
			if p.Cursor == "" {
				reply(map[string]any{"tools": page1, "nextCursor": "2"})
			} else {
				reply(map[string]any{"tools": page2})
			}
		case "tools/call":
			var p struct {
				Name      string
				Arguments map[string]any
			}
			json.Unmarshal(req.Params, &p)
			if p.Name == "reject" {
				enc.Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": map[string]any{"code": -32602, "message": "invalid params"}})
				continue
			}
			reply(map[string]any{"content": []any{map[string]any{"type": "text", "text": fmt.Sprintf("%s %v", p.Name, p.Arguments["q"])}}, "isError": p.Name == "send"})
		}
	}
}

func server(t *testing.T, mode string) Server {
	exe, _ := os.Executable()
	return Server{Name: "fake", Command: exe, Env: map[string]string{"FAKE_MCP": mode, "FAKE_MCP_PID": filepath.Join(t.TempDir(), "pid")}}
}

func TestClient(t *testing.T) {
	ctx := context.Background()
	c, err := Start(ctx, server(t, "ok"), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	tools, err := c.ListTools(ctx)
	if err != nil || len(tools) != 4 {
		t.Fatalf("%+v %v", tools, err)
	}
	ro := map[string]bool{}
	for _, tl := range tools {
		ro[tl.Name] = tl.ReadOnly()
	}
	if !ro["search"] || ro["delete"] || ro["send"] || ro["plain"] {
		t.Errorf("read only: %v", ro)
	}
	text, isErr, err := c.CallTool(ctx, "search", map[string]any{"q": "label:x"})
	if err != nil || isErr || text != "search label:x" {
		t.Errorf("%q %v %v", text, isErr, err)
	}
	if _, isErr, _ := c.CallTool(ctx, "send", nil); !isErr {
		t.Error("an error result was not said")
	}
	if _, _, err := c.CallTool(ctx, "reject", nil); !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), "invalid params") {
		t.Errorf("an error answer: %v", err)
	}
}

func TestAServerThatFails(t *testing.T) {
	ctx := context.Background()
	c, err := Start(ctx, server(t, "silent"), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c.Timeout = 200 * time.Millisecond
	if _, err := c.ListTools(ctx); err == nil || !strings.Contains(err.Error(), "no answer") {
		t.Errorf("silent: %v", err)
	}
	c.Close()
	c, err = Start(ctx, server(t, "exit"), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.ListTools(ctx); err == nil || !strings.Contains(err.Error(), "stopped") {
		t.Errorf("exited: %v", err)
	}
	c.Close()
	if _, err := Start(ctx, Server{Name: "remote", Type: "http", URL: "https://x.example"}, t.TempDir()); err == nil {
		t.Error("an http server was started")
	}
}

func TestNothingOutlivesClose(t *testing.T) {
	s := server(t, "child")
	c, err := Start(context.Background(), s, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c.ListTools(context.Background())
	b, _ := os.ReadFile(s.Env["FAKE_MCP_PID"])
	pid, _ := strconv.Atoi(string(b))
	if pid == 0 {
		t.Fatal("no child")
	}
	c.Close()
	time.Sleep(100 * time.Millisecond)
	if err := syscall.Kill(pid, 0); err == nil {
		syscall.Kill(pid, syscall.SIGKILL)
		t.Error("the server's child outlived Close")
	}
}

func TestServers(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "mcp.json"), []byte(`{"mcpServers": {"mail": {"command": "mail-mcp", "args": ["--ro"]}, "drive": {"type": "http", "url": "https://x.example"}}}`), 0o600)
	s, err := Servers(dir)
	if err != nil || len(s) != 2 || !s["mail"].Stdio() || s["drive"].Stdio() || s["mail"].Name != "mail" {
		t.Errorf("%+v %v", s, err)
	}
	if strings.Join(Names(s), ",") != "drive,mail" {
		t.Error(Names(s))
	}
}

// A tool served without a schema is listed with an empty object's: Claude Code drops a tool
// without one.
func TestServeGivesASchema(t *testing.T) {
	var out strings.Builder
	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}` + "\n")
	if err := Serve(in, &out, "fake", []Tool{{Name: "plain"}}, nil); err != nil {
		t.Fatal(err)
	}
	var reply struct {
		Result struct{ Tools []Tool }
	}
	if err := json.Unmarshal([]byte(out.String()), &reply); err != nil || len(reply.Result.Tools) != 1 || reply.Result.Tools[0].InputSchema["type"] != "object" {
		t.Errorf("%s %v", out.String(), err)
	}
}
