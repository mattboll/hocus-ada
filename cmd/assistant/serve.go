package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/mattboll/hocus-ada/internal/agent"
	"github.com/mattboll/hocus-ada/internal/deposit"
	"github.com/mattboll/hocus-ada/internal/desk"
	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/form"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/improve"
	"github.com/mattboll/hocus-ada/internal/mcp"
	"github.com/mattboll/hocus-ada/internal/mission"
	"github.com/mattboll/hocus-ada/internal/notify"
	"github.com/mattboll/hocus-ada/internal/operator"
	"github.com/mattboll/hocus-ada/internal/reader"
	"github.com/mattboll/hocus-ada/internal/replaced"
	"github.com/mattboll/hocus-ada/internal/rights"
	engine "github.com/mattboll/hocus-ada/internal/run"
	"github.com/mattboll/hocus-ada/internal/say"
	"github.com/mattboll/hocus-ada/internal/thread"
	"github.com/mattboll/hocus-ada/internal/tools"
	"github.com/mattboll/hocus-ada/internal/turn"
)

// open resolves and opens her folder and reads her configuration.
func open(arg string) (home.Paths, home.Config, error) {
	dir, err := home.Dir(arg)
	if err != nil {
		return home.Paths{}, home.Config{}, err
	}
	p, err := home.Open(dir)
	if err != nil {
		return p, home.Config{}, err
	}
	c, err := home.ReadConfig(dir)
	return p, c, err
}

// threadsForDoors lists her threads as the doors know them.
func threadsForDoors(p home.Paths, c home.Config) door.ThreadsFunc {
	return func() (map[string]door.ThreadInfo, error) {
		ts, err := thread.List(p.Home, say.Say(c.Lang(), "general"))
		out := map[string]door.ThreadInfo{}
		for _, t := range ts {
			out[t.Name] = door.ThreadInfo{Title: t.Title, Archived: t.Archived}
		}
		return out, err
	}
}

// newTurns returns the turns of a folder, posting through the outbox, with approvals through
// the doors' service.
func newTurns(p home.Paths, c home.Config) (*turn.Turns, error) {
	out := door.OpenOutbox(p.State)
	t := turn.New(p, c, func(cmd door.Command) { out.Put(cmd) })
	t.Approvals = true
	return t, nil
}

func cmdServe(args []string, out, errOut io.Writer) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(errOut)
	if fs.Parse(args) != nil || fs.NArg() > 1 {
		fmt.Fprintln(errOut, "usage: assistant serve [folder]")
		return 2
	}
	p, c, err := open(fs.Arg(0))
	if err != nil {
		fmt.Fprintln(errOut, "assistant serve:", err)
		return 1
	}
	turns, err := newTurns(p, c)
	if err != nil {
		fmt.Fprintln(errOut, "assistant serve:", err)
		return 1
	}
	logger := log.New(errOut, "", log.LstdFlags)
	svc := &door.Service{
		Paths: p, Config: c, Outbox: door.OpenOutbox(p.State), Log: logger,
		Threads: threadsForDoors(p, c),
		ThreadChanged: func(e door.Event) {
			var err error
			switch e.Action {
			case "created":
				no := false
				err = thread.Set(p.Home, e.Thread, e.Title, &no)
			case "renamed":
				err = thread.Set(p.Home, e.Thread, e.Title, nil)
			case "archived":
				yes := true
				err = thread.Set(p.Home, e.Thread, "", &yes)
			}
			if err != nil {
				logger.Printf("thread %s: %v", e.Thread, err)
			}
		},
		Handle: func(ctx context.Context, batch []door.Incoming) {
			msgs := make([]turn.Msg, 0, len(batch))
			for _, in := range batch {
				when, err := door.ParseWhen(in.Event.When)
				if err != nil {
					when = time.Now()
				}
				msgs = append(msgs, turn.Msg{Thread: in.Event.Thread, Text: in.Event.Text, When: when,
					Files: in.Event.Files, ReplyTo: in.Event.ReplyTo, Door: in.Door})
			}
			if err := turns.Handle(ctx, msgs, true); err != nil {
				logger.Printf("turn: %v", err)
			}
		},
	}
	// A door that keeps the whole conversation needs no catching up (#1).
	turns.Keeps = svc.Keeps
	// A click on a proposal: applied under the folder's lock, which an exchange may hold for a
	// while, so out of the doors' loop.
	rts := turns.Rights
	rts.Lock = func() (func(), error) { return turn.Lock(p, true) }
	// A click on a deposit: done by the engine, under the same lock.
	deposits := turns.Deposits
	deposits.Lock = rts.Lock
	if err := deposits.Recover(); err != nil {
		logger.Printf("deposits: %v", err)
	}
	// A click on one of her calls stopped before it left: made by the engine, under the same lock.
	exits := turns.Exits
	exits.Lock = rts.Lock
	if err := exits.Recover(); err != nil {
		logger.Printf("exits: %v", err)
	}
	svc.Proposal = func(e door.Event) bool {
		if id, ok := improve.ProposalAsk(e.Ask); ok && improve.PendingProposal(p, id) {
			out := door.OpenOutbox(p.State)
			if _, err := improve.DecideProposal(p, c, func(cmd door.Command) { out.Put(cmd) }, time.Now(), id, e.Choice); err != nil {
				logger.Printf("improving's proposal %s: %v", id, err)
			}
			return true
		}
		if deposits.Pending(e.Ask) {
			go func() {
				if _, err := deposits.Decide(context.Background(), e.Ask, e.Choice); err != nil {
					logger.Printf("deposit %s: %v", e.Ask, err)
				}
			}()
			return true
		}
		if exits.Pending(e.Ask) {
			go func() {
				if _, err := exits.Decide(context.Background(), e.Ask, e.Choice); err != nil {
					logger.Printf("exit %s: %v", e.Ask, err)
				}
				if err := turns.Clicked(context.Background(), e.Ask); err != nil {
					logger.Printf("after the click on %s: %v", e.Ask, err)
				}
			}()
			return true
		}
		if !rts.Pending(e.Ask) {
			return false
		}
		go func() {
			if _, err := rts.Decide(e.Ask, e.Choice); err != nil {
				logger.Printf("proposal %s: %v", e.Ask, err)
			}
			// Her own proposal: she learns the outcome at once and goes on (#76).
			if err := turns.Clicked(context.Background(), e.Ask); err != nil {
				logger.Printf("after the click on %s: %v", e.Ask, err)
			}
		}()
		return true
	}
	// An agent's approvals: its project's policy first, then the person, in its thread.
	svc.AgentAsk = turns.Agents.Ask
	svc.AgentAnswered = turns.Agents.Answered
	svc.Notify = func(cmd door.Command) bool {
		text := cmd.Headline
		if text == "" {
			text = turn.Headline(cmd.Text)
		}
		// A notification shows no buttons: how to answer goes with it.
		if cmd.Answer != "" {
			text += "\n" + cmd.Answer
		}
		return notify.Notify(p, c, herName(p, c, cmd.Thread), text, cmd.Thread, errOut) == nil
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go stopWhenReplaced(ctx, p, logger, stop)
	go proposeClassesAgain(p, c, rts, logger)
	go classifyServers(p, c, rts, logger)
	go proposeTopics(p, c, rts, logger)
	go tellCardsDropped(p, c, func(cmd door.Command) { door.OpenOutbox(p.State).Put(cmd) }, logger)
	go func() {
		if err := svc.ServeAsks(ctx, door.AskTimeout); err != nil {
			logger.Printf("approvals: %v", err)
		}
	}()
	if err := svc.Run(ctx); err != nil {
		fmt.Fprintln(errOut, "assistant serve:", err)
		return 1
	}
	return 0
}

// classesAgain marks, in the engine's state, that the servers classified before the five classes
// were proposed again.
const classesAgain = "classes-proposed-again"

// proposeClassesAgain proposes once, in the general thread, each server whose classification still
// says write: as it is read now, write as exit, for the person to correct, keep rules included
// (step 5 of #80). A server it cannot list now is left for `assistant tools propose`.
func proposeClassesAgain(p home.Paths, c home.Config, rts *rights.Rights, logger *log.Logger) {
	flag := filepath.Join(p.State, classesAgain)
	if _, err := os.Stat(flag); err == nil {
		return
	}
	names, err := tools.Legacy(p.Home)
	if err != nil {
		logger.Printf("classes: %v", err)
		return
	}
	cl, err := tools.Load(p.Home)
	if err != nil {
		logger.Printf("classes: %v", err)
		return
	}
	threads, err := thread.List(p.Home, say.Say(c.Lang(), "general"))
	if err != nil {
		logger.Printf("classes: %v", err)
		return
	}
	general := thread.Find(threads, door.General)
	for _, name := range names {
		if _, err := rts.Propose(general, rights.Proposal{Kind: rights.Tools, Name: name, Content: cl[name].Text(), From: rights.FromEngine}); err != nil {
			logger.Printf("classes of %s: %v", name, err)
		}
	}
	if err := os.WriteFile(flag, []byte(time.Now().Format(time.RFC3339)+"\n"), 0o600); err != nil {
		logger.Printf("classes: %v", err)
	}
}

// classifyServers classifies, from what each says of its tools, the servers of mcp.json not
// classified yet, and those classified exactly as the engine proposed them before keep was drawn
// from the hints (#20): each one the engine may classify alone, the person is told in General. A
// server it may not classify alone waits for her proposal; one that does not answer is logged.
func classifyServers(p home.Paths, c home.Config, rts *rights.Rights, logger *log.Logger) {
	servers, err := mcp.Servers(p.Home)
	if err != nil {
		logger.Printf("classify: %v", err)
		return
	}
	threads, err := thread.List(p.Home, say.Say(c.Lang(), "general"))
	if err != nil {
		logger.Printf("classify: %v", err)
		return
	}
	general := thread.Find(threads, door.General)
	for _, name := range mcp.Names(servers) {
		if !servers[name].Stdio() {
			continue
		}
		unlock, err := rts.Lock()
		if err != nil {
			logger.Printf("classify %s: %v", name, err)
			return
		}
		if _, err := rts.Classify(general, name); err != nil {
			logger.Printf("classify %s: %v", name, err)
		}
		unlock()
	}
}

// topicsProposed marks, in the engine's state, that the names of her notes were proposed once
// as the topics imagining searches on.
const topicsProposed = "topics-proposed"

// proposeTopics proposes once, on one card in the general thread, the names of her notes on
// topics and projects as the topics imagining searches the web on: it no longer reads those names
// itself, only the list the person approved (docs/architecture.md § 3.3). No adds nothing.
func proposeTopics(p home.Paths, c home.Config, rts *rights.Rights, logger *log.Logger) {
	flag := filepath.Join(p.State, topicsProposed)
	if _, err := os.Stat(flag); err == nil {
		return
	}
	have, err := form.Lists{Home: p.Home}.Items(mission.TopicsList)
	if err != nil {
		logger.Printf("topics: %v", err)
		return
	}
	var add []string
	for _, name := range mission.Notes(p.Home) {
		if !slices.Contains(have, name) && len(name) <= rights.MaxItem && !strings.HasPrefix(name, "-") {
			add = append(add, name)
		}
	}
	if len(add) > 0 {
		threads, err := thread.List(p.Home, say.Say(c.Lang(), "general"))
		if err != nil {
			logger.Printf("topics: %v", err)
			return
		}
		if _, err := rts.Propose(thread.Find(threads, door.General), rights.Proposal{Kind: rights.List, Name: mission.TopicsList,
			Content: strings.Join(add, "\n"), Why: say.Say(c.Lang(), "topics_why"), From: rights.FromEngine}); err != nil {
			logger.Printf("topics: %v", err)
		}
	}
	if err := os.WriteFile(flag, []byte(time.Now().Format(time.RFC3339)+"\n"), 0o600); err != nil {
		logger.Printf("topics: %v", err)
	}
}

// cardsDropped marks, in the engine's state, that the person was told of the drafts and the uses
// an older engine left waiting.
const cardsDropped = "cards-dropped-told"

// tellCardsDropped tells the person once, in the general thread, how many drafts and changes to a
// resource an older engine left waiting: they are no longer made (docs/architecture.md § 11),
// so they ask her again. A click on one says it is no longer waiting. Nothing is deleted.
func tellCardsDropped(p home.Paths, c home.Config, post func(door.Command), logger *log.Logger) {
	flag := filepath.Join(p.State, cardsDropped)
	if _, err := os.Stat(flag); err == nil {
		return
	}
	drafts, err1 := waitingIn(filepath.Join(p.State, engine.DraftsDir, "drafts.json"))
	uses, err2 := waitingIn(filepath.Join(p.State, "uses", "uses.json"))
	if err := errors.Join(err1, err2); err != nil {
		logger.Printf("old cards: %v", err)
		return
	}
	if drafts+uses > 0 {
		text := say.Say(c.Lang(), "cards_dropped", drafts, uses)
		post(door.Command{Type: door.Post, Thread: door.General, Headline: text, Text: text})
	}
	if err := os.WriteFile(flag, []byte(time.Now().Format(time.RFC3339)+"\n"), 0o600); err != nil {
		logger.Printf("old cards: %v", err)
	}
}

// waitingIn counts the records of an older engine's file still waiting for the person; none when
// the file is missing.
func waitingIn(path string) (int, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	var all map[string]struct {
		State string `json:"state"`
	}
	if err := json.Unmarshal(b, &all); err != nil {
		return 0, fmt.Errorf("%s: %w", path, err)
	}
	n := 0
	for _, r := range all {
		if r.State == "waiting" {
			n++
		}
	}
	return n, nil
}

// stopWhenReplaced stops serve once its engine was replaced, an update installed, and no exchange
// is under way: its service (Restart=always) starts the new engine, and the new doors with it. The
// folder's lock is kept until the process ends, so that no exchange starts in between.
func stopWhenReplaced(ctx context.Context, p home.Paths, logger *log.Logger, stop func()) {
	select {
	case <-ctx.Done():
		return
	case <-replaced.Watch(ctx, p.Engine):
	}
	logger.Printf("the engine was replaced: stopping once no exchange is under way, to start again on the new one")
	if _, err := turn.Lock(p, true); err != nil {
		logger.Printf("the folder's lock: %v", err)
	}
	stop()
}

func cmdMCPAsk(args []string, _, errOut io.Writer) int {
	agent, refuse := "", false
	switch {
	case len(args) == 3 && args[1] == "--agent" && door.ValidAgent(args[2]):
		agent = args[2]
	case len(args) == 2 && args[1] == "--refuse":
		refuse = true
	case len(args) != 1:
		fmt.Fprintln(errOut, "usage: assistant mcp-ask <folder> [--agent <id> | --refuse]")
		return 2
	}
	p, _, err := open(args[0])
	if err != nil {
		fmt.Fprintln(errOut, "assistant mcp-ask:", err)
		return 1
	}
	if refuse {
		// Her own runs ask no one (#110): what reaches this is refused, and logged for the engine.
		log := func(tool string, input map[string]any) {
			b, _ := json.Marshal(map[string]any{"at": time.Now().Format(time.RFC3339), "tool": tool, "input": input})
			f, err := os.OpenFile(filepath.Join(p.State, door.RefusedFile), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
			if err != nil {
				return
			}
			defer f.Close()
			f.Write(append(b, '\n'))
		}
		if err := door.MCPRefuse(os.Stdin, os.Stdout, log); err != nil {
			return 1
		}
		return 0
	}
	if err := door.MCPAsk(os.Stdin, os.Stdout, door.AskSocket(p), agent); err != nil {
		return 1
	}
	return 0
}

func cmdMCPOperator(args []string, _, errOut io.Writer) int {
	if len(args) != 2 || !door.ValidThread(args[1]) {
		fmt.Fprintln(errOut, "usage: assistant mcp-operator <folder> <thread>")
		return 2
	}
	p, c, err := open(args[0])
	if err != nil {
		fmt.Fprintln(errOut, "assistant mcp-operator:", err)
		return 1
	}
	threads, err := thread.List(p.Home, say.Say(c.Lang(), "general"))
	if err != nil {
		fmt.Fprintln(errOut, "assistant mcp-operator:", err)
		return 1
	}
	out := door.OpenOutbox(p.State)
	post := func(cmd door.Command) { out.Put(cmd) }
	th := thread.Find(threads, args[1])
	rts := rights.New(p, c, post)
	rd := reader.New(p, c, post)
	rd.ProposeItem = rts.ProposeItem
	s := &operator.Server{Readers: rd, Thread: th, Agents: agent.New(p, c, post), Desk: desk.New(p, c), Propose: func(raw json.RawMessage) (string, error) {
		var q operator.Proposal
		if err := json.Unmarshal(raw, &q); err != nil {
			return "", err
		}
		_, err := rts.Propose(th, rights.Proposal{Kind: rights.Kind(q.Kind), Name: q.Name, Content: q.Content, Item: q.Item, Why: q.Why})
		if err != nil {
			return "", err
		}
		return "Shown to the person, with the exact change. Nothing is written until they say yes; when they decide, you are told at once, in this thread.", nil
	}}
	s.Deposit = func(ctx context.Context, resource, file string, values map[string]string) error {
		return deposit.New(p, c, post).Hers(ctx, th, resource, file, values)
	}
	s.Command = func(ctx context.Context, name string, args map[string]string) (string, error) {
		return runCommand(ctx, p, c, th, name, args)
	}
	s.Undo = func(turn string) (string, error) {
		if turn == "" {
			return undoList(p, 20)
		}
		return undoTurn(p, c, turn, th.Name)
	}
	if err := s.Serve(context.Background(), os.Stdin, os.Stdout); err != nil {
		return 1
	}
	return 0
}

// systemctl runs systemctl --user; tests replace it.
var systemctl = func(args ...string) error {
	return exec.Command("systemctl", append([]string{"--user"}, args...)...).Run()
}

func cmdDoor(args []string, out, errOut io.Writer) int {
	replace := false
	if i := slices.Index(args, "--replace"); i >= 0 {
		replace, args = true, slices.Delete(slices.Clone(args), i, i+1)
	}
	if len(args) >= 1 && args[0] == "install" && len(args) <= 2 {
		// The doors' service again, for the doors already set up: after the engine moved, or
		// to give it a new PATH.
		p, _, err := open(argOr(args, 1))
		if err == nil {
			err = installUnit(p, replace)
		}
		if err != nil {
			fmt.Fprintln(errOut, "assistant door install:", err)
			return 1
		}
		fmt.Fprintln(out, "The doors' service is installed again: systemctl --user status assistant-doors")
		return 0
	}
	if len(args) < 2 || args[1] != "setup" || len(args) > 3 {
		fmt.Fprintln(errOut, "usage: assistant door <name> setup [--replace] [folder] | assistant door install [--replace] [folder]")
		return 2
	}
	name := args[0]
	folder := ""
	if len(args) == 3 {
		folder = args[2]
	}
	p, c, err := open(folder)
	if err == nil {
		err = setupDoor(p, c, name, replace, out, errOut)
	}
	if err != nil {
		fmt.Fprintln(errOut, "assistant door:", err)
		return 1
	}
	fmt.Fprintf(out, "Connected. She now writes to you through %s. The service: systemctl --user status assistant-doors\n", name)
	return 0
}

func setupDoor(p home.Paths, c home.Config, name string, replace bool, out, errOut io.Writer) error {
	c.Doors = append(c.Doors, name)
	if err := c.Validate(); err != nil {
		return err
	}
	if err := checkUnit("assistant-doors.service", doorsUnit(p), replace); err != nil {
		return err
	}
	prog, err := door.Program(p, name)
	if err != nil {
		return fmt.Errorf("no door %q: %w", name, err)
	}
	if err := os.MkdirAll(p.DoorConfig, 0o700); err != nil {
		return err
	}
	cmd := exec.Command(prog, "setup", p.DoorConfig)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, out, errOut
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("the door's setup: %w", err)
	}
	if err := addDoor(p.Home, name); err != nil {
		return err
	}
	return installUnit(p, replace)
}

// addDoor adds a door to config.json, keeping the rest of the file as the person wrote it.
func addDoor(dir, name string) error {
	path := filepath.Join(dir, "config.json")
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var m map[string]any
	if err := jsonUnmarshal(b, &m); err != nil {
		return err
	}
	doors, _ := m["doors"].([]any)
	for _, d := range doors {
		if d == name {
			return nil
		}
	}
	m["doors"] = append(doors, name)
	return writeJSON(path, m)
}

func doorsUnit(p home.Paths) string {
	return fmt.Sprintf("[Unit]\nDescription=The assistant's doors (messaging apps)\n\n[Service]\nEnvironment=PATH=%s\nExecStart=%s serve %s\nRestart=always\nRestartSec=10\n\n[Install]\nWantedBy=default.target\n",
		unitPath(p), systemdQuote(p.Engine), systemdQuote(p.Home))
}

func installUnit(p home.Paths, replace bool) error {
	if err := writeUnit("assistant-doors.service", doorsUnit(p), replace); err != nil {
		return err
	}
	for _, a := range [][]string{{"daemon-reload"}, {"enable", "assistant-doors.service"}, {"restart", "assistant-doors.service"}} {
		if err := systemctl(a...); err != nil {
			return fmt.Errorf("systemctl --user %s: %w", strings.Join(a, " "), err)
		}
	}
	return nil
}

func systemdQuote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "%", "%%").Replace(s) + `"`
}
