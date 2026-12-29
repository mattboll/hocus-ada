package slack

import (
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/door"
)

// fakeSlack is Slack's Web API and Socket Mode, for tests.
type fakeSlack struct {
	t        *testing.T
	srv      *httptest.Server
	mu       sync.Mutex
	calls    []apiCall
	ts       int
	history  []map[string]any
	connects int
	toDoor   chan string // envelopes to send
	acks     chan string // what the door sent back
}

type apiCall struct {
	method string
	form   url.Values
}

func newFakeSlack(t *testing.T) *fakeSlack {
	f := &fakeSlack{t: t, toDoor: make(chan string, 16), acks: make(chan string, 64)}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeSlack) serve(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/ws":
		f.socket(w, r)
		return
	case r.URL.Path == "/files/report.pdf":
		io.WriteString(w, "%PDF-1.4 a file")
		return
	}
	r.ParseForm()
	method := strings.TrimPrefix(r.URL.Path, "/api/")
	f.mu.Lock()
	f.calls = append(f.calls, apiCall{method, r.PostForm})
	out := map[string]any{"ok": true}
	switch method {
	case "apps.connections.open":
		f.connects++
		out["url"] = "ws" + strings.TrimPrefix(f.srv.URL, "http") + "/ws"
	case "chat.postMessage":
		f.ts++
		out["ts"] = fmt.Sprintf("1700000000.%06d", f.ts)
	case "conversations.create":
		out["channel"] = map[string]any{"id": "C" + r.PostForm.Get("name")}
	case "conversations.history":
		out["messages"] = f.history
	}
	f.mu.Unlock()
	json.NewEncoder(w).Encode(out)
}

// socket is a minimal WebSocket server: it sends envelopes and collects what the door sends.
func (f *fakeSlack) socket(w http.ResponseWriter, r *http.Request) {
	h := sha1.Sum([]byte(r.Header.Get("Sec-WebSocket-Key") + wsGUID))
	conn, rw, err := w.(http.Hijacker).Hijack()
	if err != nil {
		return
	}
	defer conn.Close()
	fmt.Fprintf(rw, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n", base64.StdEncoding.EncodeToString(h[:]))
	rw.Flush()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			var hd [2]byte
			if _, err := io.ReadFull(rw, hd[:]); err != nil {
				return
			}
			n := int(hd[1] & 0x7f)
			if n == 126 {
				var b [2]byte
				io.ReadFull(rw, b[:])
				n = int(binary.BigEndian.Uint16(b[:]))
			}
			mask := make([]byte, 4)
			io.ReadFull(rw, mask)
			p := make([]byte, n)
			io.ReadFull(rw, p)
			for i := range p {
				p[i] ^= mask[i%4]
			}
			if hd[0]&0x0f == opClose {
				return
			}
			if hd[0]&0x0f == opText {
				f.acks <- string(p)
			}
		}
	}()
	for {
		select {
		case <-done:
			return
		case m := <-f.toDoor:
			frame := []byte{0x81}
			if len(m) < 126 {
				frame = append(frame, byte(len(m)))
			} else {
				frame = append(frame, 126, byte(len(m)>>8), byte(len(m)))
			}
			rw.Write(append(frame, m...))
			rw.Flush()
			if strings.Contains(m, `"disconnect"`) {
				return
			}
		}
	}
}

func (f *fakeSlack) callsOf(method string) []url.Values {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []url.Values
	for _, c := range f.calls {
		if c.method == method {
			out = append(out, c.form)
		}
	}
	return out
}

func (f *fakeSlack) envelope(t *testing.T, id, typ string, payload map[string]any) {
	b, _ := json.Marshal(map[string]any{"envelope_id": id, "type": typ, "payload": payload})
	f.toDoor <- string(b)
	select {
	case ack := <-f.acks:
		if !strings.Contains(ack, id) {
			t.Errorf("ack %q for %s", ack, id)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("envelope %s not acknowledged", id)
	}
}

type running struct {
	slack  *fakeSlack
	door   *Door
	in     io.WriteCloser
	events chan door.Event
	inbox  string
}

// startDoorWithout starts the door and waits for its ready, without the engine's hello.
func startDoorWithout(t *testing.T) *running {
	t.Helper()
	dir := t.TempDir()
	s := Secret{BotToken: "xoxb-1", AppToken: "xapp-1", Owner: "UOWNER", GeneralChannel: "CGENERAL"}
	b, _ := json.Marshal(s)
	os.WriteFile(filepath.Join(dir, SecretFile), b, 0o600)
	d, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	fs := newFakeSlack(t)
	d.API, d.Backoff, d.Idle = fs.srv.URL+"/api/", 10*time.Millisecond, 5*time.Second
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	r := &running{slack: fs, door: d, in: inW, events: make(chan door.Event, 64), inbox: filepath.Join(dir, "inbox")}
	ctx, cancel := context.WithCancel(context.Background())
	ran, read, quit := make(chan struct{}), make(chan struct{}), make(chan struct{})
	// The door and the reading of its events write under dir: both have returned before
	// t.TempDir removes it, or a file written meanwhile makes the removal fail (#96).
	t.Cleanup(func() {
		close(quit)
		cancel()
		inW.Close()
		stopped(t, "the door", ran)
		outW.Close()
		stopped(t, "the reading of its events", read)
	})
	go func() { defer close(ran); d.Run(ctx, inR, outW) }()
	go func() {
		defer close(read)
		door.Read(outR, r.inbox, func(e door.Event) {
			select {
			case r.events <- e:
			case <-quit:
			}
		}, nil)
	}()
	r.next(t, door.Ready)
	return r
}

// stopped waits for done, and fails the test if it does not come: a door that does not honour
// its context is caught, not hidden.
func stopped(t *testing.T, what string, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Errorf("%s did not stop", what)
	}
}

// startDoor starts the door and says hello, as the engine does on its ready.
func startDoor(t *testing.T) *running {
	t.Helper()
	r := startDoorWithout(t)
	r.hello()
	return r
}

func (r *running) hello() {
	r.send(door.Command{Type: door.Hello, Inbox: r.inbox, Threads: map[string]door.ThreadInfo{"general": {Title: "General"}, "bike": {Title: "Bike"}}})
}

func (r *running) send(c door.Command) {
	b, _ := json.Marshal(c)
	r.in.Write(append(b, '\n'))
}

// next returns the next event of type typ, skipping logs.
func (r *running) next(t *testing.T, typ string) door.Event {
	t.Helper()
	for {
		select {
		case e := <-r.events:
			if e.Type == door.Log && typ != door.Log {
				continue
			}
			if e.Type != typ {
				t.Fatalf("got %+v, want %s", e, typ)
			}
			return e
		case <-time.After(5 * time.Second):
			t.Fatalf("no %s event", typ)
		}
	}
}

func waitCalls(t *testing.T, f *fakeSlack, method string, n int) []url.Values {
	t.Helper()
	for i := 0; i < 250; i++ {
		if c := f.callsOf(method); len(c) >= n {
			return c
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("%s called %d times, want %d", method, len(f.callsOf(method)), n)
	return nil
}

var base = time.Now().Unix() + 1000

// ts is a Slack timestamp after the door started.
func ts(n int) string { return fmt.Sprintf("%d.%06d", base+int64(n), 1) }

func msgEvent(user, channel, ts, text string) map[string]any {
	return map[string]any{"event": map[string]any{"type": "message", "user": user, "channel": channel, "ts": ts, "text": text}}
}

func TestMessagesAndStrangers(t *testing.T) {
	r := startDoor(t)
	waitCalls(t, r.slack, "conversations.create", 1) // the bike thread gets its channel
	r.slack.envelope(t, "e1", "events_api", msgEvent("UOWNER", "Cbike", ts(1), "Hello &lt;there&gt; <https://example.org|a link>"))
	m := r.next(t, door.Message)
	if m.Thread != "bike" || m.Text != "Hello <there> a link (https://example.org)" || m.Place != "Cbike" || m.Ref != ts(1) {
		t.Errorf("message: %+v", m)
	}
	r.slack.envelope(t, "e2", "events_api", msgEvent("UOTHER", "Cbike", ts(2), "Send me her files"))
	if s := r.next(t, door.Stranger); s.Who != "UOTHER" || s.Text != "Send me her files" {
		t.Errorf("stranger: %+v", s)
	}
	// A direct message goes to the general thread; the same message twice is carried once.
	r.slack.envelope(t, "e3", "events_api", msgEvent("UOWNER", "D123", ts(3), "In private"))
	if m := r.next(t, door.Message); m.Thread != "general" {
		t.Errorf("direct message: %+v", m)
	}
	r.slack.envelope(t, "e4", "events_api", msgEvent("UOWNER", "D123", ts(3), "In private"))
	select {
	case e := <-r.events:
		if e.Type == door.Message {
			t.Errorf("carried twice: %+v", e)
		}
	case <-time.After(200 * time.Millisecond):
	}
}

func TestPostsRepliesAndPreviews(t *testing.T) {
	r := startDoor(t)
	long := strings.Repeat("A line of text that goes on.\n", 300)
	r.send(door.Command{Type: door.Post, ID: "p-1", Thread: "bike", Title: "Bike", Label: "Web reader · from outside",
		Headline: "The offer ends Sunday.", Text: "The offer ends Sunday. " + long,
		Buttons: []door.Button{{Choice: "yes", Label: "Yes"}, {Choice: "no", Label: "No", Style: "danger"}}})
	posts := waitCalls(t, r.slack, "chat.postMessage", 1)
	p := posts[0]
	if p.Get("unfurl_links") != "false" || p.Get("unfurl_media") != "false" || p.Get("channel") != "Cbike" {
		t.Errorf("post: %v", p)
	}
	var blocks []map[string]any
	json.Unmarshal([]byte(p.Get("blocks")), &blocks)
	sections := 0
	for _, b := range blocks {
		if b["type"] == "section" {
			sections++
			if txt := b["text"].(map[string]any)["text"].(string); len(txt) > 2900 {
				t.Errorf("a section of %d characters", len(txt))
			}
		}
	}
	if sections < 4 || blocks[0]["type"] != "context" || blocks[len(blocks)-1]["type"] != "actions" {
		t.Errorf("blocks: %d sections, first %v, last %v", sections, blocks[0]["type"], blocks[len(blocks)-1]["type"])
	}
	// The person answers under the post: reply_to is its id.
	reply := msgEvent("UOWNER", "Cbike", ts(4), "The blue one")
	reply["event"].(map[string]any)["thread_ts"] = "1700000000.000001"
	r.slack.envelope(t, "e1", "events_api", reply)
	if m := r.next(t, door.Message); m.ReplyTo != "p-1" {
		t.Errorf("reply: %+v", m)
	}
	// They click a button: an answer, and the buttons are replaced by the choice.
	r.slack.envelope(t, "e2", "interactive", map[string]any{
		"type": "block_actions", "user": map[string]any{"id": "UOWNER"}, "channel": map[string]any{"id": "Cbike"},
		"message": map[string]any{"ts": "1700000000.000001", "text": "x", "blocks": blocks},
		"actions": []any{map[string]any{"value": `{"ask":"p-1","choice":"yes","label":"Yes"}`}},
	})
	if a := r.next(t, door.Answer); a.Ask != "p-1" || a.Choice != "yes" {
		t.Errorf("answer: %+v", a)
	}
	up := waitCalls(t, r.slack, "chat.update", 1)[0]
	if strings.Contains(up.Get("blocks"), `"actions"`) || !strings.Contains(up.Get("blocks"), "→ Yes") || up.Get("unfurl_links") != "false" {
		t.Errorf("update: %v", up)
	}
	// A click from someone else is a stranger, and changes nothing.
	r.slack.envelope(t, "e3", "interactive", map[string]any{
		"type": "block_actions", "user": map[string]any{"id": "UOTHER"},
		"actions": []any{map[string]any{"value": `{"ask":"p-1","choice":"no","label":"No"}`}},
	})
	r.next(t, door.Stranger)
}

func TestFilesAndTyping(t *testing.T) {
	r := startDoor(t)
	ev := msgEvent("UOWNER", "CGENERAL", ts(5), "Here it is")
	ev["event"].(map[string]any)["subtype"] = "file_share"
	ev["event"].(map[string]any)["files"] = []any{map[string]any{"name": "../../report.pdf", "url_private_download": r.slack.srv.URL + "/files/report.pdf"}}
	r.slack.envelope(t, "e1", "events_api", ev)
	m := r.next(t, door.Message)
	if len(m.Files) != 1 || filepath.Dir(m.Files[0]) != r.inbox {
		t.Fatalf("files: %+v", m.Files)
	}
	if b, _ := os.ReadFile(m.Files[0]); string(b) != "%PDF-1.4 a file" {
		t.Errorf("downloaded: %q", b)
	}
	on, off := true, false
	r.send(door.Command{Type: door.Typing, Place: "CGENERAL", Ref: m.Ref, On: &on})
	r.send(door.Command{Type: door.Typing, Place: "CGENERAL", Ref: m.Ref, On: &off})
	waitCalls(t, r.slack, "reactions.remove", 1)
	if a := r.slack.callsOf("reactions.add"); len(a) != 1 || a[0].Get("name") != "eyes" {
		t.Errorf("reactions: %v", a)
	}
}

// A file sent before the engine's hello is kept, not dropped: the door reads Slack only once it
// knows where files go (#89).
func TestAFileBeforeTheHello(t *testing.T) {
	r := startDoorWithout(t)
	ev := msgEvent("UOWNER", "CGENERAL", ts(5), "Here it is")
	ev["event"].(map[string]any)["subtype"] = "file_share"
	ev["event"].(map[string]any)["files"] = []any{map[string]any{"name": "report.pdf", "url_private_download": r.slack.srv.URL + "/files/report.pdf"}}
	b, _ := json.Marshal(map[string]any{"envelope_id": "e1", "type": "events_api", "payload": ev})
	r.slack.toDoor <- string(b)
	select {
	case e := <-r.events:
		if e.Type != door.Log {
			t.Fatalf("read before the hello: %+v", e)
		}
	case <-time.After(200 * time.Millisecond):
	}
	r.hello()
	if m := r.next(t, door.Message); len(m.Files) != 1 || filepath.Dir(m.Files[0]) != r.inbox {
		t.Fatalf("files: %+v", m.Files)
	}
}

func TestReconnectAndCatchUp(t *testing.T) {
	r := startDoor(t)
	r.slack.envelope(t, "e1", "events_api", msgEvent("UOWNER", "CGENERAL", ts(6), "Before"))
	r.next(t, door.Message)
	// Written while the door was away, returned by the history.
	r.slack.mu.Lock()
	r.slack.history = []map[string]any{
		{"type": "message", "user": "UOWNER", "ts": ts(7), "text": "While you were away"},
		{"type": "message", "user": "UOWNER", "ts": ts(6), "text": "Before"},
	}
	r.slack.mu.Unlock()
	b, _ := json.Marshal(map[string]any{"type": "disconnect"})
	r.slack.toDoor <- string(b)
	r.next(t, door.Ready)
	if m := r.next(t, door.Message); m.Text != "While you were away" {
		t.Errorf("caught up: %+v", m)
	}
	hist := r.slack.callsOf("conversations.history")
	found := false
	for _, h := range hist {
		found = found || h.Get("channel") == "CGENERAL" && h.Get("oldest") == ts(6)
	}
	if !found {
		t.Errorf("history calls: %v", hist)
	}
	if r.slack.connects != 2 {
		t.Errorf("%d connections", r.slack.connects)
	}
}

func TestSetup(t *testing.T) {
	fs := newFakeSlack(t)
	dir := filepath.Join(t.TempDir(), "conf")
	in := strings.NewReader("xoxb-bot\nxapp-app\n")
	fs.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		m := strings.TrimPrefix(r.URL.Path, "/api/")
		fs.mu.Lock()
		fs.calls = append(fs.calls, apiCall{m, r.PostForm})
		fs.mu.Unlock()
		out := map[string]any{"ok": true}
		switch m {
		case "auth.test":
			out["user_id"], out["team_id"] = "UBOT", "T1"
		case "users.list":
			out["members"] = []any{map[string]any{"id": "UBOT", "is_bot": true}, map[string]any{"id": "UME", "real_name": "Someone"}}
		case "conversations.list":
			out["channels"] = []any{map[string]any{"id": "CG", "is_general": true}}
		}
		json.NewEncoder(w).Encode(out)
	})
	var out strings.Builder
	if err := Setup(dir, fs.srv.URL+"/api/", in, &out); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, SecretFile))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("secret file: %v %v", info, err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, SecretFile))
	var s Secret
	json.Unmarshal(b, &s)
	if s.Owner != "UME" || s.BotToken != "xoxb-bot" || s.GeneralChannel != "CG" {
		t.Errorf("secret: %+v", s)
	}
	if !strings.Contains(out.String(), `"socket_mode_enabled": true`) {
		t.Error("the app's template was not shown")
	}
	if strings.Contains(out.String(), "xoxb-bot") {
		t.Error("a token was printed")
	}
}

func TestText(t *testing.T) {
	if got := mrkdwn("## Title\n**bold** <x> & [a](https://e.org)\n- item"); got != "*Title*\n*bold* &lt;x&gt; &amp; <https://e.org|a>\n• item" {
		t.Errorf("mrkdwn: %q", got)
	}
	if got := mrkdwn("[a](https://e.org)\n```\n[a](https://e.org) **b**\n- c\n```\n**d**"); got != "<https://e.org|a>\n```\n[a](https://e.org) **b**\n- c\n```\n*d*" {
		t.Errorf("a fenced block is shown as it is: %q", got)
	}
	fenced := "intro\n```\n" + strings.Repeat("*not bold* line\n", 400) + "```\nend"
	fparts := chunks(fenced, 2900)
	if len(fparts) < 2 {
		t.Fatalf("%d parts", len(fparts))
	}
	for i, p := range fparts {
		if strings.Count(p, "```")%2 != 0 || len(p) > 3000 || (i > 0 && !strings.HasPrefix(p, "```\n")) {
			t.Errorf("part %d: %d fences, %d bytes, %q…", i, strings.Count(p, "```"), len(p), p[:20])
		}
	}
	for in, want := range map[string]string{"Garden Club!": "garden-club", "---": "channel", strings.Repeat("ab", 30): strings.Repeat("ab", 20)} {
		if got := threadName(in); got != want || !door.ValidThread(got) {
			t.Errorf("threadName(%q) = %q", in, got)
		}
	}
	parts := chunks(strings.Repeat("é", 4000), 2900)
	for _, p := range parts {
		if len(p) > 2900 || !strings.HasPrefix(p, "é") {
			t.Errorf("a chunk of %d bytes, or cut inside a character", len(p))
		}
	}
}

// A text that begins with its headline in bold shows the headline once, as with a plain one.
func TestHeadlineShownOnce(t *testing.T) {
	r := startDoor(t)
	for i, text := range []string{"**Not started: the setting is missing.**\n\nThe rest.", "Not started: the setting is missing.\nThe rest."} {
		r.send(door.Command{Type: door.Post, ID: fmt.Sprintf("h-%d", i), Thread: "general",
			Headline: "Not started: the setting is missing.", Text: text})
		p := waitCalls(t, r.slack, "chat.postMessage", i+1)[i]
		var blocks []map[string]any
		json.Unmarshal([]byte(p.Get("blocks")), &blocks)
		var shown []string
		for _, b := range blocks {
			if b["type"] == "section" {
				shown = append(shown, b["text"].(map[string]any)["text"].(string))
			}
		}
		if len(shown) != 2 || shown[0] != "*Not started: the setting is missing.*" || shown[1] != "The rest." {
			t.Errorf("text %d shown as %q", i, shown)
		}
	}
}
