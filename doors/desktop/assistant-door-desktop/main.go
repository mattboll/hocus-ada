// Command assistant-door-desktop is the desktop app's door (docs/conversations.md § 8):
//
//	assistant-door-desktop setup <config folder>   put the window among your applications, at login
//	assistant-door-desktop run <config folder>     the door: JSON lines with the engine
//	assistant-door-desktop version                 print the version
//	assistant-door-desktop                         the window
package main

import (
	"context"
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"syscall"

	desk "github.com/mattboll/hocus-ada/doors/desktop"
)

//go:embed icon.svg
var appIcon []byte

func main() {
	switch {
	case len(os.Args) == 3 && os.Args[1] == "run":
		d, err := desk.New(os.Args[2])
		if err != nil {
			fmt.Fprintln(os.Stderr, "desktop:", err)
			os.Exit(1)
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if err := d.Run(ctx, os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "desktop:", err)
			os.Exit(1)
		}
	case len(os.Args) == 3 && os.Args[1] == "setup":
		exe, err := os.Executable()
		if err == nil {
			err = desk.Setup(exe, appIcon)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "desktop:", err)
			os.Exit(1)
		}
		fmt.Println("The window is among your applications (Assistant) and starts at login.")
		if os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("DISPLAY") != "" {
			cmd := exec.Command(exe)
			cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
			if cmd.Start() == nil {
				cmd.Process.Release()
				fmt.Println("It opens now.")
			}
		}
	case len(os.Args) == 2 && os.Args[1] == "version":
		fmt.Println("assistant-door-desktop", versionString())
	case len(os.Args) == 1:
		window()
	default:
		fmt.Fprintln(os.Stderr, "usage: assistant-door-desktop [setup|run <config folder>|version]")
		os.Exit(2)
	}
}
