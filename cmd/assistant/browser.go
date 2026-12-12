package main

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/mattboll/hocus-ada/internal/browser"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/mcp"
)

// runBrowser runs a command of the person's browser in the foreground; tests replace it.
var runBrowser = func(args []string, out, errOut io.Writer) error {
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, out, errOut
	return cmd.Run()
}

// cmdBrowser shows her browser, opens it for the person to log in to a site of a mission, or
// checks the tools of its server: assistant browser [folder]; assistant browser login <url>
// [folder]; assistant browser check [folder].
func cmdBrowser(args []string, out, errOut io.Writer) int {
	usage := "usage: assistant browser [folder] | assistant browser login <url> [folder] | assistant browser check [folder]"
	if len(args) > 0 && args[0] == "login" {
		if len(args) < 2 || len(args) > 3 {
			fmt.Fprintln(errOut, usage)
			return 2
		}
		return browserLogin(args[1], argOr(args, 2), out, errOut)
	}
	if len(args) > 0 && args[0] == "check" {
		if len(args) > 2 {
			fmt.Fprintln(errOut, usage)
			return 2
		}
		return browserCheck(argOr(args, 1), out, errOut)
	}
	if len(args) > 1 {
		fmt.Fprintln(errOut, usage)
		return 2
	}
	p, c, err := open(argOr(args, 0))
	if err != nil {
		fmt.Fprintln(errOut, "assistant browser:", err)
		return 1
	}
	b := c.Browser
	state := "free"
	if unlock, err := browser.Lock(p); err != nil {
		state = err.Error()
	} else {
		unlock()
	}
	if b.Gives(home.WithoutProfile) {
		fmt.Fprintf(out, "Her browser: yours, no profile of her own (%s)\n", state)
	} else {
		fmt.Fprintf(out, "Her profile: %s (%s)\n", browser.Profile(p), state)
	}
	fmt.Fprintf(out, "The server: %s\n", strings.Join(b.Command, " "))
	if len(b.Login) > 0 {
		fmt.Fprintf(out, "To log in: %s\n", strings.Join(b.Login, " "))
	}
	fmt.Fprintf(out, "The tools a mission may use: %s\n", strings.Join(b.Tools, ", "))
	if len(b.Deny) > 0 {
		fmt.Fprintf(out, "Refused by name: %s\n", strings.Join(b.Deny, ", "))
	}
	switch {
	case b.DownloadsDir() != "":
		fmt.Fprintf(out, "Downloads: %s (only a file that arrived during her run is taken)\n", b.DownloadsDir())
	case !b.SavesDownloads():
		fmt.Fprintln(out, "Downloads: none the engine can take; a mission with a file in downloads fails")
	}
	if w := browser.GivenUp(c.Lang(), b); w != "" {
		fmt.Fprintln(out, w)
	}
	return 0
}

// browserLogin opens her profile on a site for the person to log in, or, when her browser is
// the person's own, tells them to log in there.
func browserLogin(site, dir string, out, errOut io.Writer) int {
	u, err := url.Parse(site)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		fmt.Fprintln(errOut, "assistant browser login: give the site's address, https://…")
		return 2
	}
	p, c, err := open(dir)
	if err != nil {
		fmt.Fprintln(errOut, "assistant browser login:", err)
		return 1
	}
	b := c.Browser
	if b.Gives(home.WithoutProfile) && len(b.Login) == 0 {
		fmt.Fprintf(out, "Her browser is yours (config.json): log in to %s in your own browser; her missions use your sessions.\n", u)
		return 0
	}
	unlock, err := browser.Lock(p)
	if err != nil {
		fmt.Fprintln(errOut, "assistant browser login:", err)
		return 1
	}
	defer unlock()
	profile := ""
	if !b.Gives(home.WithoutProfile) {
		profile = browser.Profile(p)
		if err := os.MkdirAll(profile, 0o700); err != nil {
			fmt.Fprintln(errOut, "assistant browser login:", err)
			return 1
		}
		os.Chmod(p.Browser, 0o700)
		fmt.Fprintln(out, "Her browser opens on the site: log in, keep the session, then close it. Save no password and no payment method in it.")
	}
	if err := runBrowser(browser.Fill(b.Login, map[string]string{"profile": profile, "url": u.String()}), out, errOut); err != nil {
		fmt.Fprintln(errOut, "assistant browser login:", err)
		return 1
	}
	return 0
}

// browserCheck starts the server of config.json as a run would, without a run, and says of each
// of its tools whether a mission may use it, it is refused by name, or neither.
func browserCheck(dir string, out, errOut io.Writer) int {
	p, c, err := open(dir)
	if err != nil {
		fmt.Fprintln(errOut, "assistant browser check:", err)
		return 1
	}
	b := c.Browser
	unlock, err := browser.Lock(p)
	if err != nil {
		fmt.Fprintln(errOut, "assistant browser check:", err)
		return 1
	}
	defer unlock()
	proxy, profile := "", ""
	if !b.Gives(home.WithoutProxy) {
		px, err := browser.Start(nil) // no host: the check browses nothing
		if err != nil {
			fmt.Fprintln(errOut, "assistant browser check:", err)
			return 1
		}
		defer px.Close()
		proxy = px.URL()
	}
	if !b.Gives(home.WithoutProfile) {
		profile = browser.Profile(p)
		if err := os.MkdirAll(profile, 0o700); err != nil {
			fmt.Fprintln(errOut, "assistant browser check:", err)
			return 1
		}
		os.Chmod(p.Browser, 0o700)
	}
	tmp, err := os.MkdirTemp(p.State, "browser-check-")
	if err != nil {
		fmt.Fprintln(errOut, "assistant browser check:", err)
		return 1
	}
	defer os.RemoveAll(tmp)
	command, cargs, err := browser.Entry(c, profile, tmp, proxy)
	if err != nil {
		fmt.Fprintln(errOut, "assistant browser check:", err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cl, err := mcp.Start(ctx, mcp.Server{Name: browser.Server, Command: command, Args: cargs}, tmp)
	if err != nil {
		fmt.Fprintln(errOut, "assistant browser check: the server did not start:", err)
		return 1
	}
	defer cl.Close()
	tools, err := cl.ListTools(ctx)
	if err != nil {
		fmt.Fprintln(errOut, "assistant browser check:", err)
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
		case slices.Contains(b.Tools, n):
			fmt.Fprintf(out, "  allowed   %s\n", n)
		case slices.Contains(b.Deny, n):
			fmt.Fprintf(out, "  refused   %s\n", n)
		default:
			neither++
			fmt.Fprintf(out, "  neither   %s\n", n)
		}
	}
	for _, t := range b.Tools {
		if !slices.Contains(names, t) {
			fmt.Fprintf(out, "  missing   %s (listed in tools, the server has none)\n", t)
		}
	}
	if neither > 0 {
		fmt.Fprintf(out, "%d tool(s) neither allowed nor refused by name: not allowed, so refused; add them to deny to refuse them by name too.\n", neither)
	}
	if w := browser.GivenUp(c.Lang(), b); w != "" {
		fmt.Fprintln(out, w)
	}
	return 0
}
