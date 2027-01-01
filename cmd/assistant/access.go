package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mattboll/hocus-ada/internal/access"
	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/project"
	"github.com/mattboll/hocus-ada/internal/rights"
	"github.com/mattboll/hocus-ada/internal/say"
	"github.com/mattboll/hocus-ada/internal/thread"
	"github.com/mattboll/hocus-ada/internal/turn"
)

// cmdAccess says what she may read and where her agents work, and changes it (#108):
// assistant access [folder]; assistant access give <dir> [folder]; assistant access write <dir>
// [folder]; assistant access include <dir> <file> [folder]; assistant access remove <dir> [folder]. give and include are cards, as hers
// are: nothing is given without the person's yes; remove only takes away, at once.
func cmdAccess(args []string, out, errOut io.Writer) int {
	usage := "usage: assistant access [folder] | assistant access give <dir> [folder] | assistant access write <dir> [folder] | " +
		"assistant access include <dir> <file> [folder] | assistant access remove <dir> [folder]"
	need := map[string]int{"give": 2, "write": 2, "include": 3, "remove": 2}
	verb := ""
	if len(args) > 0 {
		if n, ok := need[args[0]]; ok {
			verb = args[0]
			if len(args) < n || len(args) > n+1 {
				fmt.Fprintln(errOut, usage)
				return 2
			}
		}
	}
	if verb == "" {
		if len(args) > 1 {
			fmt.Fprintln(errOut, usage)
			return 2
		}
		p, c, err := open(argOr(args, 0))
		if err != nil {
			fmt.Fprintln(errOut, "assistant access:", err)
			return 1
		}
		return listAccess(p, c, out, errOut)
	}
	p, c, err := open(argOr(args, need[verb]))
	if err != nil {
		fmt.Fprintln(errOut, "assistant access:", err)
		return 1
	}
	dir := written(args[1])
	switch verb {
	case "remove":
		return removeAccess(p, c, dir, out, errOut)
	case "give":
		return proposeAccess(p, c, dir, access.Folder{}, out, errOut)
	}
	a, err := access.Load(p.Home)
	if err != nil {
		fmt.Fprintln(errOut, "assistant access:", err)
		return 1
	}
	f := a.Folders[dir]
	if verb == "write" {
		f.Write = true
		return proposeAccess(p, c, dir, f, out, errOut)
	}
	file := filepath.ToSlash(filepath.Clean(args[2]))
	if !slices.Contains(f.Include, file) {
		f.Include = append(f.Include, file)
	}
	return proposeAccess(p, c, dir, f, out, errOut)
}

// written is a folder as the person gives it: ~/… kept, any other made absolute and clean.
func written(dir string) string {
	if strings.HasPrefix(dir, "~/") {
		return filepath.Clean(dir)
	}
	if abs, err := filepath.Abs(dir); err == nil {
		return abs
	}
	return dir
}

// proposeAccess shows the card a folder's access would be, in General, and says how to answer.
func proposeAccess(p home.Paths, c home.Config, dir string, f access.Folder, out, errOut io.Writer) int {
	t := answerTurns(p, c)
	threads, err := thread.List(p.Home, say.Say(c.Lang(), "general"))
	if err != nil {
		fmt.Fprintln(errOut, "assistant access:", err)
		return 1
	}
	pr, err := t.Rights.Propose(thread.Find(threads, door.General),
		rights.Proposal{Kind: rights.Access, Name: dir, Content: f.Text(), From: rights.FromEngine})
	if err != nil {
		fmt.Fprintln(errOut, "assistant access:", err)
		return 1
	}
	shown, _ := t.Rights.Show(pr.ID)
	fmt.Fprintf(out, "%s\n\nassistant rights yes %s   or   assistant rights no %s\n", shown.Text, pr.ID, pr.ID)
	return 0
}

// removeAccess takes a folder back: at once, since it only takes away.
func removeAccess(p home.Paths, c home.Config, dir string, out, errOut io.Writer) int {
	unlock, err := turn.Lock(p, true)
	if err != nil {
		fmt.Fprintln(errOut, "assistant access:", err)
		return 1
	}
	defer unlock()
	a, err := access.Load(p.Home)
	if err != nil {
		fmt.Fprintln(errOut, "assistant access:", err)
		return 1
	}
	if _, ok := a.Folders[dir]; !ok {
		if slices.Contains(c.Files, dir) {
			fmt.Fprintf(errOut, "assistant access: %s is in config.json's files: remove it there\n", dir)
		} else {
			fmt.Fprintf(errOut, "assistant access: she does not read %s\n", dir)
		}
		return 1
	}
	path := filepath.Join(p.Home, access.File)
	if err := os.WriteFile(path+".tmp", []byte(a.Without(dir).Text()), 0o600); err == nil {
		err = os.Rename(path+".tmp", path)
	}
	if err != nil {
		fmt.Fprintln(errOut, "assistant access:", err)
		return 1
	}
	fmt.Fprintf(out, "She no longer reads %s, from her next message.\n", dir)
	return 0
}

// listAccess is what she reads, where her agents work, what is left out and what was refused.
func listAccess(p home.Paths, c home.Config, out, errOut io.Writer) int {
	given, refused, err := access.Of(p, c)
	if err != nil {
		fmt.Fprintln(errOut, "assistant access:", err)
	}
	fmt.Fprintln(out, "What she reads")
	if len(given) == 0 {
		fmt.Fprintln(out, "  nothing outside her folder")
	}
	type left struct {
		as    string
		files []string
	}
	var lefts []left
	unread := ""
	for _, g := range given {
		s := access.Scan(g.Path)
		byName, byContent := s.Left(g.Include)
		l := slices.Clone(byName)
		for _, f := range byContent {
			l = append(l, f+" (by its content)")
		}
		switch {
		case s.Missing:
			unread = "ripgrep is not installed: the contents were not read, a key pasted in a file is not caught"
		case s.Stopped && unread == "":
			unread = fmt.Sprintf("the reading of the contents stopped after %d seconds: the files listed are those found until then", int(access.ContentDeadline.Seconds()))
		}
		line := fmt.Sprintf("  %-28s %d files", g.As, s.Files)
		if len(l) > 0 {
			line += fmt.Sprintf(" · %d left out", len(l))
			lefts = append(lefts, left{g.As, l})
		}
		if len(g.Include) > 0 {
			line += fmt.Sprintf(" · %d given back", len(g.Include))
		}
		if g.Write {
			line += " · for writing"
		}
		if g.Legacy {
			line += " · from config.json's files"
		}
		if g.Project != "" {
			line += " · the project " + g.Project + "'s folder"
		}
		fmt.Fprintln(out, line)
	}
	ps, perr := project.Load(p.Home)
	fmt.Fprintln(out, "\nWhere her agents work")
	switch {
	case perr != nil:
		fmt.Fprintln(out, "  ", perr)
	case len(ps) == 0:
		fmt.Fprintln(out, "  no project")
	}
	for _, name := range ps.Names() {
		pr := ps[name]
		fmt.Fprintf(out, "  %-10s %s · %s\n", name, pr.Path, tokens(p, name, pr))
		for _, u := range pr.Units() {
			if u.Name != "" {
				fmt.Fprintf(out, "             %-14s %s\n", u.Name, u.Branch)
			}
		}
		fmt.Fprintf(out, "             out without asking you: %s\n", outgoing(pr.Allow))
		for _, u := range pr.Units() {
			if r := pr.Repos[u.Name]; r.Allow != nil {
				fmt.Fprintf(out, "             except %s: %s\n", u.Name, outgoing(u.Allow))
			}
		}
	}
	if len(lefts) > 0 {
		fmt.Fprintln(out, "\nLeft out, look like secrets or hold one")
		for _, l := range lefts {
			fmt.Fprintf(out, "  %-28s %s\n", l.as, strings.Join(l.files, " · "))
		}
	}
	if unread != "" {
		fmt.Fprintln(out, "\n"+unread)
	}
	if len(refused) > 0 {
		fmt.Fprintln(out, "\nRefused")
		for _, r := range refused {
			fmt.Fprintf(out, "  %-28s %s\n", r.As, r.Why)
		}
	}
	fmt.Fprintln(out, "\nassistant access give <dir>             a card: she reads it\n"+
		"assistant access write <dir>            a card: she writes it too, every change kept 30 days (assistant undo)\n"+
		"assistant access include <dir> <file>   a card: one file left out given back\n"+
		"assistant access remove <dir>           taken back, at once")
	return 0
}
