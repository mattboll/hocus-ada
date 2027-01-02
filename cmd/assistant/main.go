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
		{"mcp-operator", "the operator's tools Claude Code calls (not for people)", cmdMCPOperator},
		{"clock", "her schedule, every minute: assistant clock [folder]; assistant clock install [--replace] [folder]", cmdClock},
		{"run", "one background run, which the clock starts (not for people)", cmdRun},
		{"projects", "the projects her agents work in: assistant projects [folder]", cmdProjects},
		{"project", "a project's token: assistant project token <name> [--host <host>] [folder], the token on standard input; one per forge host for a group on several", cmdProject},
		{"hook-before", "the copy Claude Code makes before each call of her file tools (not for people)", cmdHookBefore},
		{"hook-after", "the record Claude Code runs after each call of her file tools (not for people)", cmdHookAfter},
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
