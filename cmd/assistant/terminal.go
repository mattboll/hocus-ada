package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/journal"
	"github.com/mattboll/hocus-ada/internal/reader"
	engine "github.com/mattboll/hocus-ada/internal/run"
	"github.com/mattboll/hocus-ada/internal/say"
	"github.com/mattboll/hocus-ada/internal/thread"
	"github.com/mattboll/hocus-ada/internal/turn"
)

// stdin is the terminal's input; tests replace it.
var stdin io.Reader = os.Stdin

// herName is how notifications are titled: her name from her style, and the thread.
func herName(p home.Paths, c home.Config, th string) string {
	name := c.Name
	if b, err := os.ReadFile(p.Home + "/memory/style.md"); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			if v, ok := strings.CutPrefix(l, "name:"); ok && strings.TrimSpace(v) != "" {
				name = strings.TrimSpace(v)
			}
		}
	}
	if name == "" {
		name = "Assistant"
	}
	if th != "" && th != door.General {
		name += " · " + th
	}
	return name
}

// threadAndFolder reads [thread] [folder]: one argument is a folder when it looks like a path.
func threadAndFolder(args []string) (string, string, error) {
	switch len(args) {
	case 0:
		return door.General, "", nil
	case 1:
		if strings.ContainsRune(args[0], '/') || args[0] == "." || args[0] == ".." {
			return door.General, args[0], nil
		}
		return args[0], "", nil
	case 2:
		return args[0], args[1], nil
	}
	return "", "", errors.New("too many arguments")
}

// unread returns what she wrote to the person in a thread since since: her answers from your
// journal, readers' messages from the outside journal, for the person's eyes only.
func unread(p home.Paths, th string, since time.Time) ([]journal.Entry, error) {
	var out []journal.Entry
	mine, err := journal.OpenYours(p).Since(since)
	if err != nil {
		return nil, err
	}
	for _, e := range mine {
		if e.Who == thread.Who(thread.Her, th) && e.When.After(since) {
			out = append(out, e)
		}
	}
	outside, err := journal.OpenOutside(p).ForPerson(since)
	if err != nil {
		return nil, err
	}
	for _, e := range outside {
		if strings.HasSuffix(e.Who, " · "+th) && e.When.After(since) {
			out = append(out, e)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].When.Before(out[j].When) })
	return out, nil
}

func cmdChat(args []string, out, errOut io.Writer) int {
	th, folder, err := threadAndFolder(args)
	if err != nil || !door.ValidThread(th) {
		fmt.Fprintln(errOut, "usage: assistant chat [thread] [folder]")
		return 2
	}
	p, c, err := open(folder)
	if err != nil {
		fmt.Fprintln(errOut, "assistant chat:", err)
		return 1
	}
	lang := c.Lang()
	threads, err := thread.List(p.Home, say.Say(lang, "general"))
	if err != nil {
		fmt.Fprintln(errOut, "assistant chat:", err)
		return 1
	}
	t := thread.Find(threads, th)
	if t.Name != th {
		names := []string{}
		for _, x := range threads {
			names = append(names, x.Name)
		}
		fmt.Fprintf(errOut, "assistant chat: no thread %q (%s)\n", th, strings.Join(names, ", "))
		return 1
	}
	store := thread.OpenStore(p.State)
	rec, _ := store.Get(t.Name)
	if since, err := unread(p, t.Name, rec.Read); err == nil && len(since) > 0 {
		fmt.Fprintln(out, say.Say(lang, "since"))
		for _, e := range since {
			fmt.Fprintf(out, "\n%s · %s\n%s\n", e.When.Format("2006-01-02 15:04"), e.Who, e.Text)
		}
		fmt.Fprintln(out)
	}
	markRead := func() { store.Update(t.Name, func(r *thread.Record) error { r.Read = time.Now(); return nil }) }
	markRead()

	outbox := door.OpenOutbox(p.State)
	turns, err := newTurns(p, c)
	if err != nil {
		fmt.Fprintln(errOut, "assistant chat:", err)
		return 1
	}
	// The terminal shows what was said since last time before the session starts: no catching up.
	turns.Keeps = func(d string) bool { return d == "terminal" }
	turns.Post = func(cmd door.Command) {
		// The terminal shows no buttons: how to answer goes with the text.
		shown := cmd.Text
		if cmd.Answer != "" {
			shown += "\n" + cmd.Answer
		}
		fmt.Fprintf(out, "\n%s\n\n", shown)
		if len(c.Doors) > 0 { // the conversation is whole in the doors that keep it (#1)
			cmd.Label = say.Say(lang, "her_terminal")
			cmd.Copy, cmd.From = true, "terminal"
			outbox.Put(cmd)
		}
	}
	fmt.Fprintf(out, "%s · %s\n> ", herName(p, c, ""), t.Title)
	in := bufio.NewScanner(stdin)
	in.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for in.Scan() {
		text := strings.TrimSpace(in.Text())
		if text == "" {
			fmt.Fprint(out, "> ")
			continue
		}
		if len(c.Doors) > 0 {
			outbox.Put(door.Command{Type: door.Post, ID: thread.NewPostID(), Thread: t.Name, Title: t.Title,
				Label: say.Say(lang, "you_terminal"), Text: text, Copy: true, From: "terminal", Yours: true})
		}
		err := turns.Handle(context.Background(), []turn.Msg{{Thread: t.Name, Text: text, When: time.Now(), Door: "terminal"}}, false)
		if errors.Is(err, turn.ErrBusy) {
			fmt.Fprintln(errOut, say.Say(lang, "busy", t.Title))
		} else if err != nil {
			fmt.Fprintln(errOut, "assistant chat:", err)
		}
		markRead()
		fmt.Fprint(out, "> ")
	}
	fmt.Fprintln(out)
	return 0
}

func cmdThreads(args []string, out, errOut io.Writer) int {
	fs := flag.NewFlagSet("threads", flag.ContinueOnError)
	fs.SetOutput(errOut)
	if fs.Parse(args) != nil || fs.NArg() > 1 {
		fmt.Fprintln(errOut, "usage: assistant threads [folder]")
		return 2
	}
	p, c, err := open(fs.Arg(0))
	if err != nil {
		fmt.Fprintln(errOut, "assistant threads:", err)
		return 1
	}
	threads, err := thread.List(p.Home, say.Say(c.Lang(), "general"))
	if err != nil {
		fmt.Fprintln(errOut, "assistant threads:", err)
		return 1
	}
	store := thread.OpenStore(p.State)
	now := time.Now()
	for _, t := range threads {
		rec, _ := store.Get(t.Name)
		last := "no exchange yet"
		if !rec.Last.IsZero() {
			last = "last exchange " + rec.Last.Format("2006-01-02 15:04")
		}
		line := fmt.Sprintf("%-16s %-24s %-9s %s", t.Name, t.Title, thread.Phase(t, rec, now), last)
		if u, err := unread(p, t.Name, rec.Read); err == nil && len(u) > 0 {
			line += fmt.Sprintf(" · %d unread", len(u))
		}
		fmt.Fprintln(out, line)
	}
	fmt.Fprintln(out, "\nTo talk there: assistant chat <thread>")
	return 0
}

func cmdStatus(args []string, out, errOut io.Writer) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.SetOutput(errOut)
	if fs.Parse(args) != nil || fs.NArg() > 1 {
		fmt.Fprintln(errOut, "usage: assistant status [folder]")
		return 2
	}
	p, c, err := open(fs.Arg(0))
	if err != nil {
		fmt.Fprintln(errOut, "assistant status:", err)
		return 1
	}
	now := time.Now()
	bg, person, err := engine.Spent(p, now)
	if err != nil {
		fmt.Fprintln(errOut, "assistant status:", err)
		return 1
	}
	fmt.Fprintf(out, "Her folder: %s\n", p.Home)
	// 0 is no limit, as the clock and the runs read it, and no alert.
	budget, alert := "no limit", "no alert"
	if c.DailyBudgetUSD > 0 {
		budget = fmt.Sprintf("of %.2f $", c.DailyBudgetUSD)
	}
	if c.ConversationAlertUSD > 0 {
		alert = fmt.Sprintf("alert at %.2f $", c.ConversationAlertUSD)
	}
	fmt.Fprintf(out, "Today (estimated): background %.2f $ %s; conversations %.2f $ (%s)\n", bg, budget, person, alert)
	kinds, _ := engine.Costs(p, now)
	names := make([]string, 0, len(kinds))
	for k := range kinds {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		fmt.Fprintf(out, "  %-16s %.2f $\n", k, kinds[k])
	}
	if len(c.Doors) == 0 {
		fmt.Fprintln(out, "Doors: none (desktop notifications and the terminal)")
	} else {
		state := "not running"
		if _, err := os.Stat(door.AskSocket(p)); err == nil {
			state = "running"
		}
		fmt.Fprintf(out, "Doors: %s; the doors' service is %s\n", strings.Join(c.Doors, ", "), state)
	}
	if refused, _ := reader.Refused(p.Home); len(refused) > 0 {
		fmt.Fprintln(out, "Skills refused, to remove: she now reads your data and sends herself")
		for _, n := range refused {
			fmt.Fprintf(out, "  %s\n", reader.SkillPath(p.Home, n))
		}
	}
	return 0
}
