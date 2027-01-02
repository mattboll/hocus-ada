package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/mattboll/hocus-ada/internal/destination"
	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/exit"
	"github.com/mattboll/hocus-ada/internal/mark"
	"github.com/mattboll/hocus-ada/internal/thread"
)

// cmdHookExit is the hook Claude Code runs before each call of the run that makes an exit the
// person approved: only that tool, with exactly those arguments, once (docs/architecture.md
// § 3.5). Exit 2 refuses.
func cmdHookExit(args []string, _, errOut io.Writer) int {
	if len(args) != 2 || !thread.ValidPostID(args[1]) {
		fmt.Fprintln(errOut, "usage: assistant hook-exit <folder> <exit>, the call on standard input")
		return 2
	}
	p, c, err := open(args[0])
	if err != nil {
		fmt.Fprintln(errOut, "the engine could not open her folder")
		return 2
	}
	input, err := io.ReadAll(io.LimitReader(stdin, 4<<20))
	if err != nil {
		fmt.Fprintln(errOut, "the engine could not read the call")
		return 2
	}
	call, err := mark.ParseCall(input)
	if err != nil {
		fmt.Fprintln(errOut, err)
		return 2
	}
	if why := exit.New(p, c, func(door.Command) {}).Allow(args[1], call.Tool, call.Input); why != "" {
		fmt.Fprintln(errOut, why)
		return 2
	}
	return 0
}

// cmdExits lists the calls waiting for the person, or makes or drops one, or shows one exactly:
// assistant exits [folder]; assistant exits do|always|drop|show <id> [folder]. always also
// approves the call's new destinations (§ 3.5); show prints the exact call, as the server gets it.
func cmdExits(args []string, out, errOut io.Writer) int {
	usage := "usage: assistant exits [folder] | assistant exits do|always|drop|show <id> [folder]"
	if len(args) > 0 && args[0] == "show" {
		if len(args) < 2 || len(args) > 3 || !thread.ValidPostID(args[1]) {
			fmt.Fprintln(errOut, usage)
			return 2
		}
		p, c, err := open(argOr(args, 2))
		if err != nil {
			fmt.Fprintln(errOut, "assistant exits:", err)
			return 1
		}
		rec, ok := answerTurns(p, c).Exits.Get(args[1])
		if !ok {
			fmt.Fprintln(errOut, "assistant exits: no call with this id")
			return 1
		}
		var raw bytes.Buffer
		if err := json.Indent(&raw, rec.Args, "", "  "); err != nil {
			raw.Reset()
			raw.Write(rec.Args)
		}
		fmt.Fprintf(out, "%s  %s\nserver: %s\ntool:   mcp__%s__%s (%s)\nthread: %s\narguments, as the server gets them:\n%s\n",
			rec.ID, rec.State, rec.Server, rec.Server, rec.Tool, rec.Class, rec.Thread, raw.String())
		if len(rec.New) > 0 {
			fmt.Fprintf(out, "not approved yet: %s\n", destination.Names(rec.New))
		}
		if rec.Always != nil {
			fmt.Fprintf(out, "always: keeps the tool, from now on without asking (%s)\n", rec.Always)
		}
		return 0
	}
	if len(args) > 0 && (args[0] == exit.ChoiceDo || args[0] == exit.ChoiceAlways || args[0] == exit.ChoiceDrop) {
		if len(args) < 2 || len(args) > 3 || !thread.ValidPostID(args[1]) {
			fmt.Fprintln(errOut, usage)
			return 2
		}
		p, c, err := open(argOr(args, 2))
		if err != nil {
			fmt.Fprintln(errOut, "assistant exits:", err)
			return 1
		}
		t := answerTurns(p, c)
		x := t.Exits
		if rec, ok := x.Get(args[1]); !ok || rec.State != exit.Waiting {
			fmt.Fprintln(errOut, "assistant exits: nothing waiting with this id")
			return 1
		}
		_, err = x.Decide(context.Background(), args[1], args[0])
		rec, _ := x.Get(args[1])
		fmt.Fprintf(out, "It is now %s.\n", rec.State)
		// She made the call: she learns how it ended at once and goes on in its thread (#76).
		err = errors.Join(err, t.Clicked(context.Background(), args[1]))
		if err != nil {
			fmt.Fprintln(errOut, "assistant exits:", err)
			return 1
		}
		return 0
	}
	if len(args) > 1 {
		fmt.Fprintln(errOut, usage)
		return 2
	}
	p, c, err := open(argOr(args, 0))
	var rs []exit.Record
	if err == nil {
		rs, err = answerTurns(p, c).Exits.Waiting()
	}
	if err != nil {
		fmt.Fprintln(errOut, "assistant exits:", err)
		return 1
	}
	if len(rs) == 0 {
		fmt.Fprintln(out, "Nothing waiting.")
		return 0
	}
	fmt.Fprintln(out, "What she asks to do, waiting for your answer:")
	for _, r := range rs {
		shown, _ := exit.Arguments(r.Args)
		fmt.Fprintf(out, "\n%s  %s · %s (%s) · %s\n%s\n", r.ID, r.Server, r.Tool, r.Class, r.Thread, shown)
		if len(r.New) > 0 {
			fmt.Fprintf(out, "  not approved yet: %s\n  assistant exits do %s   or   assistant exits always %s   or   assistant exits drop %s\n",
				destination.Names(r.New), r.ID, r.ID, r.ID)
		} else if r.Always != nil {
			fmt.Fprintf(out, "  always: from now on without asking (%s)\n  assistant exits do %s   or   assistant exits always %s   or   assistant exits drop %s\n",
				r.Always, r.ID, r.ID, r.ID)
		} else {
			fmt.Fprintf(out, "  assistant exits do %s   or   assistant exits drop %s\n", r.ID, r.ID)
		}
	}
	return 0
}
