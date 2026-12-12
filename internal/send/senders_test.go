package send

import (
	"slices"
	"testing"

	"github.com/mattboll/hocus-ada/internal/tools"
)

func TestSendersFile(t *testing.T) {
	ss, err := Parse([]byte(`{"mail": {"server": "mail", "tool": "send", "fields": {"to": "to", "body": "body"}}}`))
	if err != nil || !ss["mail"].Maps(To) || ss["mail"].Maps(Cc) {
		t.Fatalf("%+v %v", ss, err)
	}
	again, err := Parse([]byte(ss.With("other", ss["mail"]).Text()))
	if err != nil || !slices.Equal(again.Names(), []string{"mail", "other"}) {
		t.Errorf("%v %v", again.Names(), err)
	}
	for _, bad := range []string{
		`{"Mail": {"server": "mail", "tool": "send", "fields": {"to": "to", "body": "body"}}}`,
		`{"mail": {"server": "mail", "tool": "send", "fields": {"to": "to", "body": "body"}, "more": 1}}`,
		`{"mail": {"server": "mail", "tool": "send", "fields": {"body": "body"}}}`,
	} {
		if _, err := Parse([]byte(bad)); err == nil {
			t.Errorf("accepted: %s", bad)
		}
	}
	if ss, err := Parse(nil); err != nil || len(ss) != 0 {
		t.Errorf("an empty file: %v %v", ss, err)
	}
}

// A tool that sends carries something out: it is an exit, nothing else (docs/architecture.md
// § 8).
func TestASenderIsAnExit(t *testing.T) {
	s := Sender{Server: "mail", Tool: "send"}
	for _, cl := range tools.Classes {
		err := s.CheckTools(tools.Classification{"mail": {Family: tools.Data, Tools: map[string]tools.Class{"send": cl}}})
		if (err == nil) != (cl == tools.Exit) {
			t.Errorf("%s: %v", cl, err)
		}
	}
	if err := s.CheckTools(tools.Classification{"mail": {Family: tools.Data, Tools: map[string]tools.Class{"other": tools.Exit}}}); err == nil {
		t.Error("a tool not classified sends")
	}
}
