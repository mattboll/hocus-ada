package main

import (
	"bufio"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/mattboll/hocus-ada/internal/agent"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/project"
)

// cmdProjects lists the projects her agents work in, their policy, and whether a token is saved.
func cmdProjects(args []string, out, errOut io.Writer) int {
	if len(args) > 1 {
		fmt.Fprintln(errOut, "usage: assistant projects [folder]")
		return 2
	}
	p, _, err := open(argOr(args, 0))
	var ps project.Projects
	if err == nil {
		ps, err = project.Load(p.Home)
	}
	if err != nil {
		fmt.Fprintln(errOut, "assistant projects:", err)
		return 1
	}
	if len(ps) == 0 {
		fmt.Fprintln(out, "No project yet: ask her to propose one.")
		return 0
	}
	for _, name := range ps.Names() {
		pr := ps[name]
		where := pr.Branch
		if pr.Group() {
			where = fmt.Sprintf("%d repositories", len(pr.Repos))
		}
		fmt.Fprintf(out, "%s  %s (%s)\n  without asking: %s\n", name, pr.Path, where, outgoing(pr.Allow))
		for _, u := range pr.Units() {
			if r := pr.Repos[u.Name]; r.Allow != nil {
				fmt.Fprintf(out, "  except %s: %s\n", u.Name, outgoing(u.Allow))
			}
		}
		fmt.Fprintf(out, "  commands: %s\n  %s\n", strings.Join(pr.Commands, ", "), tokens(p, name, pr))
	}
	return 0
}

// outgoing is what a policy lets go out without asking.
func outgoing(a project.Allow) string {
	if o := a.Outgoing(); len(o) > 0 {
		return strings.Join(o, ", ")
	}
	return "nothing"
}

// tokens says which of the project's tokens are saved: one per forge host its repositories live
// on, or the project's one token (#108).
func tokens(p home.Paths, name string, pr project.Project) string {
	hosts := pr.Forges(agent.Remote)
	if len(hosts) == 0 {
		if _, err := project.Token(p, name); err != nil {
			return "no token: assistant project token " + name
		}
		return "token saved"
	}
	var saved, missing []string
	for _, h := range slices.Sorted(maps.Keys(hosts)) {
		if _, err := project.TokenFor(p, name, h); err != nil {
			missing = append(missing, "assistant project token "+name+" --host "+h)
		} else {
			saved = append(saved, h)
		}
	}
	if len(missing) == 0 {
		return "token saved for " + strings.Join(saved, ", ")
	}
	return "no token: " + strings.Join(missing, "; ")
}

// cmdProject saves a project's token, read on standard input, where only the engine reads it.
func cmdProject(args []string, out, errOut io.Writer) int {
	usage := "usage: assistant project token <name> [--host <host>] [folder]   (the token on standard input)"
	host := ""
	if i := slices.Index(args, "--host"); i >= 0 {
		if i+1 >= len(args) {
			fmt.Fprintln(errOut, usage)
			return 2
		}
		host = args[i+1]
		args = append(slices.Clone(args[:i]), args[i+2:]...)
	}
	if len(args) < 2 || len(args) > 3 || args[0] != "token" {
		fmt.Fprintln(errOut, usage)
		return 2
	}
	name := args[1]
	p, _, err := open(argOr(args, 2))
	if err != nil {
		fmt.Fprintln(errOut, "assistant project token:", err)
		return 1
	}
	ps, err := project.Load(p.Home)
	if err != nil {
		fmt.Fprintln(errOut, "assistant project token:", err)
		return 1
	}
	if _, ok := ps[name]; !ok {
		fmt.Fprintf(errOut, "assistant project token: no project %s: ask her to propose it first\n", name)
		return 1
	}
	terminal := false
	if f, ok := stdin.(*os.File); ok {
		if fi, err := f.Stat(); err == nil && fi.Mode()&os.ModeCharDevice != 0 {
			terminal = true
			what := "its repository"
			if host != "" {
				what = "its repositories on " + host
			}
			fmt.Fprintf(out, "A token for %s only (limited to %s), then Enter: ", name, what)
			echo(f, false)
			defer echo(f, true)
		}
	}
	line, err := bufio.NewReader(stdin).ReadString('\n')
	if terminal {
		fmt.Fprintln(out)
	}
	if err != nil && line == "" {
		fmt.Fprintln(errOut, "assistant project token: no token read")
		return 1
	}
	if err := project.SaveTokenFor(p, name, host, line); err != nil {
		fmt.Fprintln(errOut, "assistant project token:", err)
		return 1
	}
	if host != "" {
		name += " on " + host
	}
	fmt.Fprintf(out, "Saved for %s, where no run reads it.\n", name)
	return 0
}

// echo turns the terminal's echo on or off.
func echo(tty *os.File, on bool) {
	arg := "-echo"
	if on {
		arg = "echo"
	}
	cmd := exec.Command("stty", arg)
	cmd.Stdin = tty
	cmd.Run()
}
