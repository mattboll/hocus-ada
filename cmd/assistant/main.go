// Command assistant is the engine of a personal assistant who runs on Claude Code: it starts her
// runs, holds her rules and keeps her journals. See docs/architecture.md.
package main

import (
	"fmt"
	"io"
	"os"
	"runtime/debug"
)

// version is set at build time with -ldflags "-X main.version=…".
var version = "dev"

type command struct {
	name    string
	summary string
	run     func(args []string, out, errOut io.Writer) int
}

func commands() []command {
	return []command{
		{"install", "create her folder: assistant install [folder]", cmdInstall},
		{"chat", "talk to her in the terminal: assistant chat [thread] [folder]", cmdChat},
		{"threads", "list her threads: assistant threads [folder]", cmdThreads},
		{"status", "what she spent today, her doors: assistant status [folder]", cmdStatus},
		{"door", "connect a door: assistant door <name> setup [--replace] [folder]; install its service again: assistant door install [--replace] [folder]", cmdDoor},
		{"serve", "the doors' service: assistant serve [folder]", cmdServe},
		{"mcp-ask", "the approval tool Claude Code calls (not for people)", cmdMCPAsk},
		{"mcp-operator", "the operator's tools Claude Code calls (not for people)", cmdMCPOperator},
		{"clock", "her schedule, every minute: assistant clock [folder]; assistant clock install [--replace] [folder]", cmdClock},
		{"run", "one background run, which the clock starts (not for people)", cmdRun},
		{"tools", "what her servers' tools do: assistant tools [folder]; assistant tools propose <server> [folder]", cmdTools},
		{"projects", "the projects her agents work in: assistant projects [folder]", cmdProjects},
		{"project", "a project's token: assistant project token <name> [--host <host>] [folder], the token on standard input; one per forge host for a group on several", cmdProject},
		{"deposits", "the files waiting to be put in a resource: assistant deposits [folder]; assistant deposits deposit|drop <id> [folder]", cmdDeposits},
		{"exits", "what she asks to send, change or delete, waiting for your answer: assistant exits [folder]; assistant exits do|always|drop <id> [folder]", cmdExits},
		{"hook-mark", "the check Claude Code runs before each call of her conversation, the dream and the digest (not for people)", cmdHookMark},
		{"hook-desk", "the check Claude Code runs before each call of a run that drives your desktop (not for people)", cmdHookDesk},
		{"hook-exit", "the check Claude Code runs before the call you approved on a card (not for people)", cmdHookExit},
		{"hook-after", "the record Claude Code runs after each call of her file tools and her shell (not for people)", cmdHookAfter},
		{"access", "what she reads and where her agents work: assistant access [folder]; assistant access give <dir> [folder]; assistant access write <dir> [folder]; assistant access include <dir> <file> [folder]; assistant access remove <dir> [folder]", cmdAccess},
		{"rights", "the changes to her rules waiting for your answer: assistant rights [--json] [folder]; assistant rights show <id> [folder] (the exact difference); assistant rights yes|no <id> [folder]", cmdRights},
		{"approve", "the approvals waiting for your answer: assistant approve [folder]; assistant approve yes|no <id> [folder]", cmdApprove},
		{"browser", "her browser for missions: assistant browser [folder]; assistant browser login <url> [folder]; assistant browser check [folder]", cmdBrowser},
		{"desktop", "the server that drives your desktop: assistant desktop [folder]; assistant desktop check [folder]", cmdDesktop},
		{"improve", "improving's proposals waiting and its draft issues: assistant improve [folder]; assistant improve keep|refuse <id> [folder]; assistant improve drop <id> [folder]", cmdImprove},
		{"undo", "what she changed in your folders, the last 30 days: assistant undo [folder]; take a turn back: assistant undo <turn> [folder]", cmdUndo},
		{"journal", "print a journal: assistant journal [--outside] [--since YYYY-MM-DD] [folder]", cmdJournal},
		{"version", "print the version", cmdVersion},
		{"help", "list the commands", cmdHelp},
	}
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, out, errOut io.Writer) int {
	if len(args) == 0 {
		return cmdHelp(nil, out, errOut)
	}
	for _, c := range commands() {
		if c.name == args[0] {
			return c.run(args[1:], out, errOut)
		}
	}
	fmt.Fprintf(errOut, "assistant: unknown command %q (assistant help)\n", args[0])
	return 2
}

func cmdHelp(_ []string, out, _ io.Writer) int {
	fmt.Fprintln(out, "usage: assistant <command> [arguments]")
	fmt.Fprintln(out)
	for _, c := range commands() {
		fmt.Fprintf(out, "  %-8s %s\n", c.name, c.summary)
	}
	return 0
}

func cmdVersion(_ []string, out, _ io.Writer) int {
	fmt.Fprintf(out, "assistant %s\n", versionString())
	return 0
}

func versionString() string {
	v := version
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" && len(s.Value) >= 12 {
				v += " (" + s.Value[:12] + ")"
			}
		}
	}
	return v
}
