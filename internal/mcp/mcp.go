// Package mcp is the little of the Model Context Protocol the engine needs: tools over JSON-RPC on
// standard input and output, as a server (its own tools) and as a client (her servers).
package mcp

import (
	"bufio"
	"encoding/json"
	"io"
	"slices"
	"sort"
)

// Tool is a tool a server offers.
type Tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	Annotations *Annotations   `json:"annotations,omitempty"`
}

// Annotations are what a server says of a tool: hints, never a guarantee (docs/architecture.md § 8).
type Annotations struct {
	ReadOnlyHint    *bool `json:"readOnlyHint,omitempty"`
	DestructiveHint *bool `json:"destructiveHint,omitempty"`
	IdempotentHint  *bool `json:"idempotentHint,omitempty"`
	OpenWorldHint   *bool `json:"openWorldHint,omitempty"`
}

// ReadOnly says whether the server says the tool only reads, and not that it destroys.
func (t Tool) ReadOnly() bool {
	a := t.Annotations
	return a != nil && a.ReadOnlyHint != nil && *a.ReadOnlyHint && (a.DestructiveHint == nil || !*a.DestructiveHint)
}

// Silent says whether the server says nothing of what the tool does: neither hint.
func (t Tool) Silent() bool {
	a := t.Annotations
	return a == nil || (a.ReadOnlyHint == nil && a.DestructiveHint == nil)
}

// Destructive says whether the server says the tool destroys.
func (t Tool) Destructive() bool {
	a := t.Annotations
	return a != nil && a.DestructiveHint != nil && *a.DestructiveHint
}

// Local says whether the server says the tool reaches nothing beyond what it serves: its
// openWorldHint is false, said, not left out (left out, it is true).
func (t Tool) Local() bool {
	a := t.Annotations
	return a != nil && a.OpenWorldHint != nil && !*a.OpenWorldHint
}

// Keeps says whether the server says the tool changes something without destroying it: its
// readOnlyHint and its destructiveHint are both false, said (a destructiveHint left out is true).
func (t Tool) Keeps() bool {
	a := t.Annotations
	return a != nil && a.ReadOnlyHint != nil && !*a.ReadOnlyHint && a.DestructiveHint != nil && !*a.DestructiveHint
}

// Texts are the names of the tool's arguments whose schema says they hold text: a string, a string
// or null, or a list of strings. The others hold numbers, booleans, objects or nothing said.
func (t Tool) Texts() []string {
	props, _ := t.InputSchema["properties"].(map[string]any)
	var out []string
	for name, p := range props {
		schema, _ := p.(map[string]any)
		if items, ok := schema["items"].(map[string]any); ok && schema["type"] == "array" {
			schema = items
		} else if types, ok := schema["type"].([]any); ok && slices.Contains(types, any("array")) {
			if items, ok := schema["items"].(map[string]any); ok {
				schema = items
			}
		}
		switch ty := schema["type"].(type) {
		case string:
			if ty == "string" {
				out = append(out, name)
			}
		case []any:
			if slices.Contains(ty, any("string")) {
				out = append(out, name)
			}
		}
	}
	sort.Strings(out)
	return out
}

// Args are the names of the tool's arguments, from its schema's properties, sorted; never nil.
func (t Tool) Args() []string {
	props, _ := t.InputSchema["properties"].(map[string]any)
	out := make([]string, 0, len(props))
	for name := range props {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// Call answers a call of a tool with a text, and whether it is an error.
type Call func(tool string, args json.RawMessage) (text string, isError bool)

// Serve answers initialize, tools/list and tools/call on r and w until r ends.
func Serve(r io.Reader, w io.Writer, name string, tools []Tool, call Call) error {
	enc := json.NewEncoder(w)
	reply := func(id any, result any, errMsg string) {
		out := map[string]any{"jsonrpc": "2.0", "id": id}
		if errMsg != "" {
			out["error"] = map[string]any{"code": -32601, "message": errMsg}
		} else {
			out["result"] = result
		}
		enc.Encode(out)
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for sc.Scan() {
		var req struct {
			ID     any             `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(sc.Bytes(), &req) != nil || req.ID == nil {
			continue // a notification, or not JSON
		}
		switch req.Method {
		case "initialize":
			var p struct {
				ProtocolVersion string `json:"protocolVersion"`
			}
			json.Unmarshal(req.Params, &p)
			if p.ProtocolVersion == "" {
				p.ProtocolVersion = "2024-11-05"
			}
			reply(req.ID, map[string]any{"protocolVersion": p.ProtocolVersion,
				"capabilities": map[string]any{"tools": map[string]any{}},
				"serverInfo":   map[string]any{"name": name, "version": "1"}}, "")
		case "tools/list":
			// The protocol requires a schema: Claude Code drops a tool without one.
			list := make([]Tool, len(tools))
			for i, t := range tools {
				if t.InputSchema == nil {
					t.InputSchema = Object(map[string]any{})
				}
				list[i] = t
			}
			reply(req.ID, map[string]any{"tools": list}, "")
		case "tools/call":
			var p struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
			}
			json.Unmarshal(req.Params, &p)
			known := false
			for _, t := range tools {
				known = known || t.Name == p.Name
			}
			text, isErr := "unknown tool "+p.Name, true
			if known {
				text, isErr = call(p.Name, p.Arguments)
			}
			reply(req.ID, map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}, "isError": isErr}, "")
		case "ping":
			reply(req.ID, map[string]any{}, "")
		default:
			reply(req.ID, nil, "unknown method "+req.Method)
		}
	}
	return sc.Err()
}

// Object is the JSON schema of an object with these properties, the required ones named.
func Object(props map[string]any, required ...string) map[string]any {
	if required == nil {
		required = []string{}
	}
	return map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false}
}
