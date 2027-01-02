package main

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/mattboll/hocus-ada/internal/desk"
	"github.com/mattboll/hocus-ada/internal/mcp"
)

// cmdDesktop shows the desktop server she drives, or checks it: assistant desktop [folder];
// assistant desktop check [folder].
func cmdDesktop(args []string, out, errOut io.Writer) int {
	usage := "usage: assistant desktop [folder] | assistant desktop check [folder]"
	check := len(args) > 0 && args[0] == "check"
	if check {
		args = args[1:]
	}
	if len(args) > 1 {
		fmt.Fprintln(errOut, usage)
		return 2
	}
	p, c, err := open(argOr(args, 0))
	if err != nil {
		fmt.Fprintln(errOut, "assistant desktop:", err)
		return 1
	}
	dt := c.Desktop
	s, err := desk.Server(p, c)
	if err != nil {
		fmt.Fprintln(errOut, "assistant desktop:", err)
		return 1
	}
	if !check {
		fmt.Fprintf(out, "The desktop server: %s (mcp.json)\n", dt.Server)
		fmt.Fprintf(out, "The tools she calls herself: %s\n", strings.Join(dt.Tools, ", "))
		if len(dt.Deny) > 0 {
			fmt.Fprintf(out, "Refused by name: %s\n", strings.Join(dt.Deny, ", "))
		}
		fmt.Fprintln(out, "She calls them herself, on any of your messages; what she sees on the screen is outside content, and an application you marked on the desktop waits for your answer before each action.")
		return 0
	}
	// The server, started as a run would, without a run: what each of its tools is to her.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cl, err := mcp.Start(ctx, s, p.State)
	if err != nil {
		fmt.Fprintln(errOut, "assistant desktop check: the server did not start:", err)
		return 1
	}
	defer cl.Close()
	tools, err := cl.ListTools(ctx)
	if err != nil {
		fmt.Fprintln(errOut, "assistant desktop check:", err)
		return 1
	}
	var names []string
	for _, t := range tools {
		names = append(names, t.Name)
	}
	slices.Sort(names)
	neither := 0
	for _, n := range names {
		switch {
		case dt.Allows(n):
			fmt.Fprintf(out, "  allowed   %s\n", n)
		case slices.Contains(dt.Deny, n):
			fmt.Fprintf(out, "  refused   %s\n", n)
		default:
			neither++
			fmt.Fprintf(out, "  neither   %s\n", n)
		}
	}
	for _, t := range dt.Tools {
		if !slices.Contains(names, t) {
			fmt.Fprintf(out, "  missing   %s (listed in tools, the server has none)\n", t)
		}
	}
	if neither > 0 {
		fmt.Fprintf(out, "%d tool(s) neither allowed nor refused by name: not allowed, so refused; add them to deny to refuse them by name too.\n", neither)
	}
	return 0
}
