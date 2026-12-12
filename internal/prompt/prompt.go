// Package prompt holds her prompts, embedded in the binary: neither she nor the person changes
// them; they change with a new version (docs/architecture.md § 4.1).
package prompt

import (
	"embed"
	"strings"
)

//go:embed *.md tasks/*.md
var files embed.FS

// parts are the prompts a role adds to the core, in order: a web reader is a reader first; the
// operator and the dream share the format of her memory.
var parts = map[string][]string{
	"web-reader": {"reader", "web-reader"},
	"operator":   {"operator", "notes"},
	"dream":      {"dream", "notes"},
}

// Task returns a task the engine gives a run on its standard input, with its values filled in:
// each {KEY} replaced, an empty value written "(nothing)".
func Task(name string, values map[string]string) string {
	b, err := files.ReadFile("tasks/" + name + ".md")
	if err != nil {
		panic("prompt: tasks/" + name + ".md is not embedded")
	}
	text := string(b)
	for k, v := range values {
		if strings.TrimSpace(v) == "" {
			v = "(nothing)"
		}
		text = strings.ReplaceAll(text, "{"+k+"}", v)
	}
	return text
}

// For returns the system prompt of a role: the core, then the role's own parts when it has some.
func For(role string) string {
	core, err := files.ReadFile("core.md")
	if err != nil {
		panic("prompt: core.md is not embedded")
	}
	text := string(core)
	names, ok := parts[role]
	if !ok {
		names = []string{role}
	}
	for _, name := range names {
		if own, err := files.ReadFile(name + ".md"); err == nil {
			text = strings.TrimRight(text, "\n") + "\n\n" + string(own)
		}
	}
	return text
}

// All returns her prompts as the engine embeds them, by file name: the core, each role's part and
// the tasks the engine gives its runs. They are public, like the engine.
func All() map[string]string {
	out := map[string]string{}
	for _, dir := range []string{".", "tasks"} {
		entries, err := files.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			name := e.Name()
			if dir != "." {
				name = dir + "/" + name
			}
			if e.IsDir() || !strings.HasSuffix(name, ".md") {
				continue
			}
			if b, err := files.ReadFile(name); err == nil {
				out[name] = string(b)
			}
		}
	}
	return out
}
