// Package slack is the Slack door: it carries her threads to Slack and back, one channel per
// thread, through Socket Mode, so nothing listens on the network (docs/conversations.md § 7).
// Only the person's messages are carried. It speaks the doors' contract on its standard input
// and output.
package slack

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mattboll/hocus-ada/internal/door"
)

// Files of the door, in its configuration folder, outside her folder, mode 0600.
const (
	SecretFile = "slack.json"       // the tokens and who the person is
	StateFile  = "slack-state.json" // the channels of threads, what was carried, the posts' ids
)

// Secret is what setup records.
type Secret struct {
	BotToken       string `json:"bot_token"`
	AppToken       string `json:"app_token"`
	Owner          string `json:"owner"` // the person's Slack id
	Team           string `json:"team"`
	BotUser        string `json:"bot_user"`
	GeneralChannel string `json:"general_channel"`
}

// State is what the door remembers between runs.
type State struct {
	Channels map[string]string `json:"channels"` // thread → channel id
	Read     map[string]string `json:"read"`     // channel id → last message carried (ts)
	Posts    map[string]string `json:"posts"`    // "channel:ts" → the engine's post id
	Order    []string          `json:"order"`    // posts, oldest first, to forget the oldest
}

// MaxPosts is how many posts' ids the door remembers.
const MaxPosts = 5000

// Door is the Slack door.
type Door struct {
	Dir     string
	API     string // Slack's Web API, ending in "/"
	HTTP    *http.Client
	Backoff time.Duration // the first wait before reconnecting
	Idle    time.Duration // how long the connection may stay silent

	secret Secret
	state  State
	inbox  string
	hello  bool // the engine said hello: the inbox is known
	ws     *wsConn
	omu    sync.Mutex
	out    *door.Encoder
}

// New reads the door's configuration folder.
func New(dir string) (*Door, error) {
	d := &Door{Dir: dir, API: API, HTTP: &http.Client{Timeout: 60 * time.Second}, Backoff: time.Second, Idle: 150 * time.Second}
	b, err := os.ReadFile(filepath.Join(dir, SecretFile))
	if err != nil {
		return nil, fmt.Errorf("not set up (assistant door slack setup): %w", err)
	}
	if err := json.Unmarshal(b, &d.secret); err != nil {
		return nil, err
	}
	if b, err := os.ReadFile(filepath.Join(dir, StateFile)); err == nil {
		json.Unmarshal(b, &d.state)
	}
	if d.state.Channels == nil {
		d.state.Channels = map[string]string{}
	}
	if d.state.Read == nil {
		d.state.Read = map[string]string{}
	}
	if d.state.Posts == nil {
		d.state.Posts = map[string]string{}
	}
	if d.secret.GeneralChannel != "" {
		if _, ok := d.state.Channels[door.General]; !ok {
			d.state.Channels[door.General] = d.secret.GeneralChannel
		}
	}
	return d, nil
}

func (d *Door) save() {
	b, _ := json.MarshalIndent(d.state, "", "  ")
	tmp := filepath.Join(d.Dir, StateFile+".tmp")
	if os.WriteFile(tmp, b, 0o600) == nil {
		os.Rename(tmp, filepath.Join(d.Dir, StateFile))
	}
}

func (d *Door) emit(e door.Event) {
	d.omu.Lock()
	defer d.omu.Unlock()
	d.out.Encode(e)
}

func (d *Door) log(format string, args ...any) {
	d.emit(door.Event{Type: door.Log, Text: fmt.Sprintf(format, args...)})
}

func (d *Door) api(method string, params map[string]any) map[string]any {
	out, err := call(d.HTTP, d.API, d.secret.BotToken, method, params)
	if err != nil {
		d.log("%v", err)
		return nil
	}
	return out
}

func (d *Door) threadOf(channel string) string {
	for name, c := range d.state.Channels {
		if c == channel {
			return name
		}
	}
	return ""
}

// ---------------------------------------------------------------- from Slack

func tsAfter(a, b string) bool {
	x, _ := strconv.ParseFloat(a, 64)
	y, _ := strconv.ParseFloat(b, 64)
	return x > y
}

var unsafeName = regexp.MustCompile(`[^\w.-]+`)

// carry passes one message of the person on to the engine; anyone else's becomes a stranger.
func (d *Door) carry(ev map[string]any) {
	if str(ev, "bot_id") != "" {
		return
	}
	switch str(ev, "subtype") {
	case "", "file_share", "thread_broadcast":
	default:
		return
	}
	channel, ts := str(ev, "channel"), str(ev, "ts")
	if ts != "" && !tsAfter(ts, d.state.Read[channel]) {
		return
	}
	if ts != "" {
		d.state.Read[channel] = ts
		defer d.save()
	}
	if str(ev, "user") != d.secret.Owner {
		d.emit(door.Event{Type: door.Stranger, Who: str(ev, "user"), Text: plain(str(ev, "text"))})
		return
	}
	var files []string
	for _, f := range list(ev, "files") {
		u := str(f, "url_private_download")
		if u == "" {
			u = str(f, "url_private")
		}
		if u == "" || d.inbox == "" {
			continue
		}
		name := unsafeName.ReplaceAllString(str(f, "name"), "_")
		if strings.Trim(name, "._") == "" {
			name = "file"
		}
		os.MkdirAll(d.inbox, 0o700)
		dest := filepath.Join(d.inbox, time.Now().Format("2006-01-02-150405")+"-"+name)
		if err := download(d.HTTP, d.secret.BotToken, u, dest); err != nil {
			d.log("file %s: %v", name, err)
			continue
		}
		files = append(files, dest)
	}
	th := d.threadOf(channel)
	if strings.HasPrefix(channel, "D") {
		th = door.General
	}
	sec, _ := strconv.ParseFloat(ts, 64)
	e := door.Event{Type: door.Message, Thread: th, Place: channel, Ref: ts,
		When: time.Unix(int64(sec), 0).Format(time.RFC3339), Text: plain(str(ev, "text")), Files: files}
	if parent := str(ev, "thread_ts"); parent != "" && parent != ts {
		e.ReplyTo = d.state.Posts[channel+":"+parent]
	}
	d.emit(e)
}

// catchUp reads again what the person wrote while the door was away: Socket Mode does not
// replay it.
func (d *Door) catchUp() {
	channels := map[string]bool{}
	for _, c := range d.state.Channels {
		channels[c] = true
	}
	for c := range d.state.Read {
		channels[c] = true
	}
	ids := make([]string, 0, len(channels))
	for c := range channels {
		ids = append(ids, c)
	}
	sort.Strings(ids)
	for _, c := range ids {
		since := d.state.Read[c]
		if since == "" {
			continue
		}
		got := d.api("conversations.history", map[string]any{"channel": c, "oldest": since, "limit": 200})
		msgs := list(got, "messages")
		for i := len(msgs) - 1; i >= 0; i-- {
			msgs[i]["channel"] = c
			d.carry(msgs[i])
		}
	}
}

func (d *Door) onEvent(ev map[string]any) {
	switch str(ev, "type") {
	case "message":
		d.carry(ev)
	case "channel_created":
		c := obj(ev, "channel")
		if str(c, "creator") == d.secret.Owner && d.threadOf(str(c, "id")) == "" {
			name := threadName(str(c, "name"))
			d.api("conversations.join", map[string]any{"channel": str(c, "id")})
			d.state.Channels[name] = str(c, "id")
			d.state.Read[str(c, "id")] = fmt.Sprintf("%.6f", float64(time.Now().UnixMicro())/1e6)
			d.save()
			d.emit(door.Event{Type: door.ThreadEv, Action: "created", Thread: name, Title: str(c, "name")})
		}
	case "channel_rename":
		c := obj(ev, "channel")
		if name := d.threadOf(str(c, "id")); name != "" {
			d.emit(door.Event{Type: door.ThreadEv, Action: "renamed", Thread: name, Title: str(c, "name")})
		}
	case "channel_archive":
		if name := d.threadOf(str(ev, "channel")); name != "" && name != door.General {
			d.emit(door.Event{Type: door.ThreadEv, Action: "archived", Thread: name})
		}
	}
}

type buttonValue struct {
	Ask    string `json:"ask"`
	Choice string `json:"choice"`
	Label  string `json:"label"`
}

func (d *Door) onInteractive(p map[string]any) {
	if str(p, "type") != "block_actions" {
		return
	}
	user := str(obj(p, "user"), "id")
	for _, a := range list(p, "actions") {
		var v buttonValue
		if json.Unmarshal([]byte(str(a, "value")), &v) != nil {
			continue
		}
		if user != d.secret.Owner {
			d.emit(door.Event{Type: door.Stranger, Who: user, Text: "clicked " + v.Label})
			continue
		}
		d.emit(door.Event{Type: door.Answer, Ask: v.Ask, Choice: v.Choice})
		msg := obj(p, "message")
		var blocks []any
		for _, b := range list(msg, "blocks") {
			if str(b, "type") != "actions" {
				blocks = append(blocks, b)
			}
		}
		blocks = append(blocks, map[string]any{"type": "context", "elements": []any{map[string]any{"type": "mrkdwn", "text": "→ " + mrkdwn(v.Label)}}})
		d.api("chat.update", map[string]any{"channel": str(obj(p, "channel"), "id"), "ts": str(msg, "ts"),
			"blocks": blocks, "text": str(msg, "text"), "unfurl_links": false, "unfurl_media": false})
	}
}

// ---------------------------------------------------------------- from the engine

func (d *Door) open(th, title string) string {
	if c := d.state.Channels[th]; c != "" {
		if th != door.General {
			d.api("conversations.unarchive", map[string]any{"channel": c})
		}
		return c
	}
	name := th
	got := d.api("conversations.create", map[string]any{"name": name})
	c := str(obj(got, "channel"), "id")
	if c == "" {
		found := d.api("conversations.list", map[string]any{"types": "public_channel", "limit": 1000, "exclude_archived": false})
		for _, ch := range list(found, "channels") {
			if str(ch, "name") == name {
				c = str(ch, "id")
			}
		}
		if c != "" {
			d.api("conversations.unarchive", map[string]any{"channel": c})
			d.api("conversations.join", map[string]any{"channel": c})
		}
	}
	if c == "" {
		return ""
	}
	d.api("conversations.invite", map[string]any{"channel": c, "users": d.secret.Owner})
	d.state.Channels[th] = c
	if d.state.Read[c] == "" {
		d.state.Read[c] = fmt.Sprintf("%.6f", float64(time.Now().UnixMicro())/1e6)
	}
	d.save()
	return c
}

func (d *Door) remember(channel, ts, id string) {
	if id == "" || ts == "" {
		return
	}
	k := channel + ":" + ts
	d.state.Posts[k] = id
	d.state.Order = append(d.state.Order, k)
	for len(d.state.Order) > MaxPosts {
		delete(d.state.Posts, d.state.Order[0])
		d.state.Order = d.state.Order[1:]
	}
	d.save()
}

func (d *Door) post(c door.Command) {
	th := c.Thread
	if !door.ValidThread(th) {
		th = door.General
	}
	title := c.Title
	if title == "" {
		title = th
	}
	ch := d.open(th, title)
	if ch == "" {
		d.log("no channel for %s", th)
		return
	}
	head, body := c.Headline, c.Text
	if head != "" {
		// The text begins with its headline, bold or not: it is shown once, above it.
		lead := strings.TrimLeft(body, " \n")
		for _, h := range []string{"**" + head + "**", head} {
			if strings.HasPrefix(lead, h) {
				body = strings.TrimLeft(lead[len(h):], " \n")
				break
			}
		}
	}
	var blocks []any
	section := func(t string) any {
		return map[string]any{"type": "section", "text": map[string]any{"type": "mrkdwn", "text": t}}
	}
	if c.Label != "" {
		blocks = append(blocks, map[string]any{"type": "context", "elements": []any{map[string]any{"type": "mrkdwn", "text": mrkdwn(c.Label)}}})
	}
	if head != "" {
		blocks = append(blocks, section("*"+mrkdwn(head)+"*"))
	}
	for _, part := range chunks(mrkdwn(body), 2900) {
		blocks = append(blocks, section(part))
	}
	if len(c.Buttons) > 0 {
		ask := c.Ask
		if ask == "" {
			ask = c.ID
		}
		var els []any
		for _, b := range c.Buttons {
			v, _ := json.Marshal(buttonValue{Ask: ask, Choice: b.Choice, Label: b.Label})
			label := []rune(b.Label)
			if len(label) > 75 {
				label = label[:75]
			}
			el := map[string]any{"type": "button", "text": map[string]any{"type": "plain_text", "text": string(label)}, "value": string(v)}
			if b.Style != "" {
				el["style"] = b.Style
			}
			els = append(els, el)
		}
		blocks = append(blocks, map[string]any{"type": "actions", "elements": els})
	}
	fallback := head
	if fallback == "" {
		fallback = c.Text
	}
	if r := []rune(fallback); len(r) > 3000 {
		fallback = string(r[:3000])
	}
	for i := 0; i < len(blocks); i += 50 {
		got := d.api("chat.postMessage", map[string]any{"channel": ch, "text": fallback, "blocks": blocks[i:min(i+50, len(blocks))],
			"unfurl_links": false, "unfurl_media": false})
		if i == 0 {
			d.remember(ch, str(got, "ts"), c.ID)
		}
	}
}

func (d *Door) command(c door.Command) {
	switch c.Type {
	case door.Hello:
		d.inbox, d.hello = c.Inbox, true
		names := make([]string, 0, len(c.Threads))
		for n := range c.Threads {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			if t := c.Threads[n]; !t.Archived && d.state.Channels[n] == "" && door.ValidThread(n) {
				d.open(n, t.Title)
			}
		}
	case door.Post:
		d.post(c)
	case door.Typing:
		if c.Place != "" && c.Ref != "" {
			method := "reactions.remove"
			if c.On != nil && *c.On {
				method = "reactions.add"
			}
			d.api(method, map[string]any{"channel": c.Place, "timestamp": c.Ref, "name": "eyes"})
		}
	case door.Open:
		if door.ValidThread(c.Thread) {
			d.open(c.Thread, c.Title)
		}
	case door.Close:
		if ch := d.state.Channels[c.Thread]; ch != "" && c.Thread != door.General {
			d.api("conversations.archive", map[string]any{"channel": ch})
		}
	case door.Rename:
		if ch := d.state.Channels[c.Thread]; ch != "" && c.Title != "" {
			d.api("conversations.rename", map[string]any{"channel": ch, "name": threadName(c.Title)})
		}
	}
}

// ---------------------------------------------------------------- the loop

func (d *Door) connect() error {
	got, err := call(d.HTTP, d.API, d.secret.AppToken, "apps.connections.open", nil)
	if err != nil {
		return err
	}
	ws, err := dialWS(str(got, "url"), 30*time.Second)
	if err != nil {
		return err
	}
	d.ws = ws
	return nil
}

var errReconnect = errors.New("Slack asks to reconnect")

func (d *Door) envelope(e map[string]any) error {
	if id := str(e, "envelope_id"); id != "" {
		b, _ := json.Marshal(map[string]string{"envelope_id": id})
		if err := d.ws.send(string(b)); err != nil {
			return err
		}
	}
	switch str(e, "type") {
	case "disconnect":
		return errReconnect
	case "events_api":
		d.onEvent(obj(obj(e, "payload"), "event"))
	case "interactive":
		d.onInteractive(obj(e, "payload"))
	}
	return nil
}

// Run carries messages until the engine closes the door's standard input or ctx ends.
// HelloWait is how long the door waits for the engine's hello after its first ready, before it
// reads Slack anyway.
var HelloWait = 10 * time.Second

// awaitHello handles the engine's commands until its hello, at most HelloWait. It returns false
// when the door is to stop.
func (d *Door) awaitHello(ctx context.Context, commands <-chan door.Command, inputDone <-chan struct{}) bool {
	timeout := time.After(HelloWait)
	for !d.hello {
		select {
		case <-ctx.Done():
			return false
		case <-inputDone:
			return false
		case c := <-commands:
			d.command(c)
		case <-timeout:
			d.log("no hello from the engine after %s: files are not kept until it comes", HelloWait)
			return true
		}
	}
	return true
}

func (d *Door) Run(ctx context.Context, in io.Reader, out io.Writer) error {
	d.out = door.NewEncoder(out)
	commands := make(chan door.Command)
	inputDone := make(chan struct{})
	go func() {
		defer close(inputDone)
		sc := bufio.NewScanner(in)
		sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
		for sc.Scan() {
			var c door.Command
			if err := json.Unmarshal(sc.Bytes(), &c); err != nil {
				d.log("bad command: %v", err)
				continue
			}
			select {
			case commands <- c:
			case <-ctx.Done():
				return
			}
		}
	}()
	delay := d.Backoff
	for {
		if d.ws == nil {
			if err := d.connect(); err != nil {
				d.log("cannot reach Slack (%v); again in %s", err, delay)
				select {
				case <-ctx.Done():
					return nil
				case <-inputDone:
					return nil
				case c := <-commands:
					d.command(c)
				case <-time.After(delay):
				}
				delay = min(delay*2, 300*time.Second)
				continue
			}
			delay = d.Backoff
			d.emit(door.Event{Type: door.Ready})
			// The engine answers ready with hello, which says where files go: nothing is read
			// from Slack before it, or a file sent meanwhile would be dropped (#89).
			if !d.hello && !d.awaitHello(ctx, commands, inputDone) {
				d.ws.close()
				return nil
			}
			d.catchUp()
		}
		ws := d.ws
		frames := make(chan string)
		failed := make(chan error, 1)
		stop := make(chan struct{})
		go func() {
			for {
				m, err := ws.read(d.Idle)
				if err != nil {
					failed <- err
					return
				}
				select {
				case frames <- m:
				case <-stop:
					return
				}
			}
		}()
		var lost error
		for lost == nil {
			select {
			case <-ctx.Done():
				close(stop)
				ws.close()
				return nil
			case <-inputDone:
				close(stop)
				ws.close()
				return nil
			case c := <-commands:
				d.command(c)
			case m := <-frames:
				var e map[string]any
				if err := json.Unmarshal([]byte(m), &e); err != nil {
					d.log("bad envelope: %v", err)
					continue
				}
				lost = d.envelope(e)
			case err := <-failed:
				lost = err
			}
		}
		close(stop)
		ws.close()
		d.ws = nil
		d.log("connection lost (%v)", lost)
		time.Sleep(time.Duration(rand.Int63n(int64(d.Backoff) + 1)))
	}
}
