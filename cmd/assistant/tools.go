package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/rights"
	engine "github.com/mattboll/hocus-ada/internal/run"
	"github.com/mattboll/hocus-ada/internal/say"
	"github.com/mattboll/hocus-ada/internal/thread"
	"github.com/mattboll/hocus-ada/internal/tools"
)

const toolsUsage = "usage: assistant tools [folder] | assistant tools propose [--thread name] <server> [folder] | assistant tools connectors [folder]"

// cmdTools shows what her servers' tools do, as you classified them, and proposes a
// classification through your door (docs/architecture.md § 8).
func cmdTools(args []string, out, errOut io.Writer) int {
	if len(args) > 0 && args[0] == "propose" {
		return cmdToolsPropose(args[1:], out, errOut)
	}
	if len(args) > 0 && args[0] == "connectors" {
		return cmdToolsConnectors(args[1:], out, errOut)
	}
	if len(args) > 1 {
		fmt.Fprintln(errOut, toolsUsage)
		return 2
	}
	p, _, err := open(argOr(args, 0))
	if err != nil {
		fmt.Fprintln(errOut, "assistant tools:", err)
		return 1
	}
	l := tools.Lister{Home: p.Home, State: p.State}
	servers, err := l.Servers()
	if err == nil {
		var c tools.Classification
		if c, err = tools.Load(p.Home); err == nil {
			showTools(out, l, c, servers)
		}
	}
	if err != nil {
		fmt.Fprintln(errOut, "assistant tools:", err)
		return 1
	}
	return 0
}

func showTools(out io.Writer, l tools.Lister, c tools.Classification, servers []string) {
	if len(servers) == 0 {
		fmt.Fprintln(out, "No server: add one to mcp.json, or a connector to connectors.json.")
		return
	}
	for _, name := range servers {
		s, classified := c[name]
		head := name
		if classified {
			head += " (" + string(s.Family) + ")"
		} else {
			head += " (not classified: assistant tools propose " + name + ")"
		}
		fmt.Fprintln(out, head)
		now, err := l.List(context.Background(), name)
		if err != nil {
			fmt.Fprintln(out, "  cannot list its tools:", err)
			continue
		}
		for _, r := range s.Compare(now) {
			if r.State == tools.State(tools.Keep) {
				fmt.Fprintf(out, "  %-32s %s %s\n", r.Tool, r.State, s.KeepShown(r.Tool))
				continue
			}
			fmt.Fprintf(out, "  %-32s %s\n", r.Tool, r.State)
		}
	}
}

func cmdToolsPropose(args []string, out, errOut io.Writer) int {
	fs := flag.NewFlagSet("tools propose", flag.ContinueOnError)
	fs.SetOutput(errOut)
	name := fs.String("thread", door.General, "the thread the proposal is shown in")
	if fs.Parse(args) != nil || fs.NArg() < 1 || fs.NArg() > 2 {
		fmt.Fprintln(errOut, toolsUsage)
		return 2
	}
	p, c, err := open(fs.Arg(1))
	if err != nil {
		fmt.Fprintln(errOut, "assistant tools propose:", err)
		return 1
	}
	threads, err := thread.List(p.Home, say.Say(c.Lang(), "general"))
	if err != nil {
		fmt.Fprintln(errOut, "assistant tools propose:", err)
		return 1
	}
	if !door.ValidThread(*name) || thread.Find(threads, *name).Name != *name {
		fmt.Fprintf(errOut, "assistant tools propose: no thread %q\n", *name)
		return 1
	}
	outbox := door.OpenOutbox(p.State)
	r := rights.New(p, c, func(cmd door.Command) { outbox.Put(cmd) })
	if _, err := r.Propose(thread.Find(threads, *name), rights.Proposal{Kind: rights.Tools, Name: fs.Arg(0), From: rights.FromEngine}); err != nil {
		fmt.Fprintln(errOut, "assistant tools propose:", err)
		return 1
	}
	fmt.Fprintf(out, "Shown in the thread %s: nothing is written until you answer there.\n", *name)
	return 0
}

// announceTries is how many times Claude Code is started while a connector is not announced:
// it announces the connectors it has connected to by the time it is ready.
const announceTries = 3

// cmdToolsConnectors learns the connectors' tools: Claude Code announces them when it starts.
func cmdToolsConnectors(args []string, out, errOut io.Writer) int {
	if len(args) > 1 {
		fmt.Fprintln(errOut, toolsUsage)
		return 2
	}
	p, c, err := open(argOr(args, 0))
	if err != nil {
		fmt.Fprintln(errOut, "assistant tools connectors:", err)
		return 1
	}
	conns, err := tools.Connectors(p.Home)
	if err != nil {
		fmt.Fprintln(errOut, "assistant tools connectors:", err)
		return 1
	}
	if len(conns) == 0 {
		fmt.Fprintln(out, "No connector in connectors.json.")
		return 0
	}
	var names []string
	for try := 0; try < announceTries; try++ {
		got, err := (&engine.Runner{Paths: p, Config: c}).Announced(context.Background())
		if err != nil {
			fmt.Fprintln(errOut, "assistant tools connectors:", err)
			return 1
		}
		names = append(names, got...)
		announced := tools.AnnouncedServers(names)
		if !slices.ContainsFunc(conns, func(s string) bool { _, ok := announced[s]; return !ok }) {
			break
		}
	}
	now := time.Now()
	a, err := tools.SaveAnnounced(p.State, now, names)
	if err != nil {
		fmt.Fprintln(errOut, "assistant tools connectors:", err)
		return 1
	}
	for _, s := range conns {
		seen, ok := a.Seen[s]
		switch {
		case ok && seen.Equal(now):
			fmt.Fprintf(out, "%s: %d tool(s) announced\n", s, len(a.Tools[s]))
		case ok:
			fmt.Fprintf(out, "%s: not announced this time; kept the %d tool(s) announced on %s\n", s, len(a.Tools[s]), seen.Format("2006-01-02 15:04"))
		default:
			fmt.Fprintf(out, "%s: not announced: is it connected to the account?\n", s)
		}
	}
	return 0
}
