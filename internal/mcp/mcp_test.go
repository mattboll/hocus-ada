package mcp

import "testing"

func TestArgs(t *testing.T) {
	tool := Tool{Name: "t", InputSchema: Object(map[string]any{"b": map[string]any{"type": "string"}, "a": map[string]any{"type": "string"}})}
	if got := tool.Args(); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Errorf("%v", got)
	}
	if got := (Tool{Name: "t"}).Args(); got == nil || len(got) != 0 {
		t.Errorf("%#v", got)
	}
}

// A tool the server says nothing of is silent; one with either hint is not, whatever it says.
func TestSilent(t *testing.T) {
	yes, no := true, false
	for _, c := range []struct {
		a      *Annotations
		silent bool
	}{
		{nil, true},
		{&Annotations{}, true},
		{&Annotations{ReadOnlyHint: &yes}, false},
		{&Annotations{ReadOnlyHint: &no}, false},
		{&Annotations{DestructiveHint: &no}, false},
	} {
		if got := (Tool{Name: "t", Annotations: c.a}).Silent(); got != c.silent {
			t.Errorf("%+v: %v", c.a, got)
		}
	}
}
