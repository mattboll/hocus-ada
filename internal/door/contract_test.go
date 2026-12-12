package door

import (
	"encoding/json"
	"os/exec"
	"reflect"
	"strings"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	on := true
	for _, c := range []Command{
		{Type: Hello, Inbox: "/x/inbox", Threads: map[string]ThreadInfo{"general": {Title: "General"}}},
		{Type: Post, ID: "p-1", Thread: "bike", Title: "Bike", Headline: "One line.", Text: "The rest.", Label: "From outside",
			Buttons: []Button{{Choice: "yes", Label: "Yes", Style: "primary"}}, Ask: "p-1"},
		{Type: Typing, Place: "C1", Ref: "123.4", On: &on},
		{Type: Open, Thread: "bike", Title: "Bike"}, {Type: Close, Thread: "bike"}, {Type: Rename, Thread: "bike", Title: "Bikes"},
	} {
		var sb strings.Builder
		if err := NewEncoder(&sb).Encode(c); err != nil {
			t.Fatal(err)
		}
		if strings.Count(sb.String(), "\n") != 1 {
			t.Errorf("not one line: %q", sb.String())
		}
		var back Command
		json.Unmarshal([]byte(sb.String()), &back)
		if !reflect.DeepEqual(back, c) {
			t.Errorf("round trip: %+v != %+v", back, c)
		}
	}
	for _, line := range []string{
		`{"type":"ready"}`,
		`{"type":"message","thread":"bike","place":"C1","ref":"1.2","when":"2026-05-04T09:00:00Z","text":"hi","files":["/x/inbox/a.pdf"],"reply_to":"p-1"}`,
		`{"type":"message","when":"2026-05-04T09:00:00.123456","text":"local time, no thread"}`,
		`{"type":"answer","ask":"p-1","choice":"yes"}`,
		`{"type":"thread","action":"created","thread":"bike","title":"Bike"}`,
		`{"type":"stranger","who":"U2","text":"hello"}`,
		`{"type":"log","text":"connected"}`,
	} {
		if _, err := Decode([]byte(line), "/x/inbox"); err != nil {
			t.Errorf("%s: %v", line, err)
		}
	}
}

func TestDecodeDropsWhatTheEngineCannotTrust(t *testing.T) {
	for _, line := range []string{
		`not json`,
		`{"type":"teleport"}`,
		`{"type":"message","thread":"../memory","text":"x"}`,
		`{"type":"message","thread":"Bad Name","text":"x"}`,
		`{"type":"message","when":"yesterday","text":"x"}`,
		`{"type":"message","reply_to":"p 1; rm","text":"x"}`,
		`{"type":"message","files":["/etc/passwd"],"text":"x"}`,
		`{"type":"message","files":["/x/inbox/../config.json"],"text":"x"}`,
		`{"type":"message","files":["inbox/a.pdf"],"text":"x"}`,
		`{"type":"answer","ask":"p-1"}`,
		`{"type":"thread","action":"deleted","thread":"bike"}`,
	} {
		if e, err := Decode([]byte(line), "/x/inbox"); err == nil {
			t.Errorf("%s accepted: %+v", line, e)
		}
	}
}

func TestAShellDoor(t *testing.T) {
	cmd := exec.Command("testdata/door.sh")
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var got []Event
	var bad int
	enc := NewEncoder(in)
	Read(out, "/x/inbox", func(e Event) {
		got = append(got, e)
		if e.Type == Ready {
			enc.Encode(Command{Type: Hello, Inbox: "/x/inbox"})
		}
	}, func(string, error) { bad++ })
	cmd.Wait()
	if len(got) != 2 || got[1].Text != "Hello" || got[1].ReplyTo != "p-1" || bad != 3 {
		t.Fatalf("events %+v, %d dropped", got, bad)
	}
}
