// Command assistant-door-slack is the Slack door (docs/conversations.md § 7):
//
//	assistant-door-slack setup <config folder>   ask for the tokens, check them, find the person
//	assistant-door-slack run <config folder>     the door: JSON lines with the engine
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/mattboll/hocus-ada/doors/slack"
)

func main() {
	if len(os.Args) != 3 || (os.Args[1] != "setup" && os.Args[1] != "run") {
		fmt.Fprintln(os.Stderr, "usage: assistant-door-slack setup|run <config folder>")
		os.Exit(2)
	}
	if os.Args[1] == "setup" {
		if err := slack.Setup(os.Args[2], slack.API, os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "slack:", err)
			os.Exit(1)
		}
		return
	}
	d, err := slack.New(os.Args[2])
	if err != nil {
		fmt.Fprintln(os.Stderr, "slack:", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := d.Run(ctx, os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "slack:", err)
		os.Exit(1)
	}
}
