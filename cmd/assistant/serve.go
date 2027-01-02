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
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/mattboll/hocus-ada/internal/agent"
	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/improve"
	"github.com/mattboll/hocus-ada/internal/notify"
	"github.com/mattboll/hocus-ada/internal/operator"
	"github.com/mattboll/hocus-ada/internal/replaced"
	engine "github.com/mattboll/hocus-ada/internal/run"
	"github.com/mattboll/hocus-ada/internal/say"
	"github.com/mattboll/hocus-ada/internal/thread"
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

// newTurns returns the turns of a folder, posting through the outbox.
func newTurns(p home.Paths, c home.Config) (*turn.Turns, error) {
	out := door.OpenOutbox(p.State)
	return turn.New(p, c, func(cmd door.Command) { out.Put(cmd) }), nil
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
	svc.Proposal = func(e door.Event) bool {
		if id, ok := improve.ProposalAsk(e.Ask); ok && improve.PendingProposal(p, id) {
			out := door.OpenOutbox(p.State)
			if _, err := improve.DecideProposal(p, c, func(cmd door.Command) { out.Put(cmd) }, time.Now(), id, e.Choice); err != nil {
				logger.Printf("improving's proposal %s: %v", id, err)
			}
			return true
		}
		return false
	}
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
	// For `assistant status`: the doors' service runs while this file names a live process.
	pidFile := filepath.Join(p.State, ServePIDFile)
	if err := os.WriteFile(pidFile, []byte(strconv.Itoa(os.Getpid())+"\n"), 0o600); err != nil {
		logger.Printf("pid: %v", err)
	}
	defer os.Remove(pidFile)
	go stopWhenReplaced(ctx, p, logger, stop)
	go tellLeftOver(p, c, func(cmd door.Command) { door.OpenOutbox(p.State).Put(cmd) }, logger)
	if err := svc.Run(ctx); err != nil {
		fmt.Fprintln(errOut, "assistant serve:", err)
		return 1
	}
	return 0
}

// ServePIDFile is where, in the engine's state, the doors' service writes its process id.
const ServePIDFile = "serve.pid"

// servePID is the process id of the doors' service of p when it runs, 0 otherwise.
func servePID(p home.Paths) int {
	b, err := os.ReadFile(filepath.Join(p.State, ServePIDFile))
	if err != nil {
		return 0
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid <= 0 || syscall.Kill(pid, 0) != nil {
		return 0
	}
	return pid
}

// leftOverTold marks, in the engine's state, that the person was told what an older engine left.
const leftOverTold = "left-over-told"

// LeftOver are the settings files an older engine read and this one no longer does: they stay
// where they are, unread (docs/architecture.md § 8).
var LeftOver = []string{"settings/tools.json", "settings/access.json", "settings/commands.json",
	"settings/destinations.json", "settings/resources.json", "settings/senders.json", "connectors.json"}

// tellLeftOver tells the person once, in the general thread, which settings files an older engine
// left that are no longer read, and how many cards it left waiting that are no longer made.
// Nothing is deleted.
func tellLeftOver(p home.Paths, c home.Config, post func(door.Command), logger *log.Logger) {
	flag := filepath.Join(p.State, leftOverTold)
	if _, err := os.Stat(flag); err == nil {
		return
	}
	var files []string
	for _, f := range LeftOver {
		if _, err := os.Stat(filepath.Join(p.Home, f)); err == nil {
			files = append(files, f)
		}
	}
	cards := 0
	for _, f := range []string{filepath.Join(engine.DraftsDir, "drafts.json"), "uses/uses.json", "exits/exits.json",
		"deposits/deposits.json", "proposals.json"} {
		n, err := waitingIn(filepath.Join(p.State, f))
		if err != nil {
			logger.Printf("left over: %v", err)
		}
		cards += n
	}
	if len(files) > 0 || cards > 0 {
		text := say.Say(c.Lang(), "left_over", strings.Join(files, ", "), cards)
		post(door.Command{Type: door.Post, Thread: door.General, Headline: text, Text: text})
	}
	if err := os.WriteFile(flag, []byte(time.Now().Format(time.RFC3339)+"\n"), 0o600); err != nil {
		logger.Printf("left over: %v", err)
	}
}

// waitingIn counts the records of an older engine's file still waiting for the person; none when
// the file is missing or is not a map of records.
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
	if json.Unmarshal(b, &all) != nil {
		return 0, nil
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
	s := &operator.Server{Thread: th, Agents: agent.New(p, c, post)}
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
