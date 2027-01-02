package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mattboll/hocus-ada/internal/access"
	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/journal"
	"github.com/mattboll/hocus-ada/internal/mark"
	"github.com/mattboll/hocus-ada/internal/undo"
)

// writeTools are the file tools that change a file.
var writeTools = map[string]bool{"Edit": true, "MultiEdit": true, "Write": true, "NotebookEdit": true}

// undoStore is the engine's copies of what she changes outside her folder (#22).
func undoStore(p home.Paths) *undo.Store { return undo.Open(p.State) }

// writable are the folders given for writing, as the engine resolves them now.
func writable(p home.Paths, c home.Config) []access.Given {
	given, _, _ := access.Of(p, c)
	return access.Writable(given)
}

// skipSecrets leaves out of the copies the files she can neither read nor change: those that look
// like secrets by their name.
func skipSecrets(gs []access.Given) func(string) bool {
	return func(path string) bool {
		for _, g := range gs {
			if g.SecretName(path) {
				return true
			}
		}
		return false
	}
}

// undoBefore keeps, before a call of hers runs, what it may change outside her folder: the file
// her file tool writes in a folder given for writing, or the folders her shell writes in this
// turn. It returns why the call is refused, or "": a call whose copy could not be kept does not
// run (I25).
func undoBefore(p home.Paths, c home.Config, threadName, turn string, call mark.Call) string {
	switch {
	case call.Tool == "Bash":
		s := undoStore(p)
		folders, err := s.ShellFolders(turn)
		if err != nil {
			return "The engine refuses this command: it could not read which folders your shell writes (" + err.Error() + "). Nothing was run."
		}
		if len(folders) == 0 {
			return ""
		}
		recovered, err := s.BeforeShell(folders, turn, threadName, skipSecrets(writable(p, c)))
		journalChanges(p, recovered)
		if errors.Is(err, undo.ErrTooBig) {
			return "The engine refuses this command: " + err.Error() + ". A folder given for writing grew during this turn, and the engine " +
				"keeps a copy of what your shell may change before it runs. Use your file tools there, which it copies file by file; " +
				"from the next turn your shell does not write that folder."
		}
		if err != nil {
			return "The engine refuses this command: it could not keep a copy of the folders your shell writes (" + err.Error() + "). Nothing was run."
		}
	case writeTools[call.Tool]:
		t := call.Target(p)
		for _, g := range writable(p, c) {
			if t == "" || !within(t, g.Path) {
				continue
			}
			if !undo.ValidTurn(turn) || call.ID == "" {
				return "The engine refuses: it keeps a copy of " + t + " before you change it, and this call has no turn to keep it under."
			}
			if err := undoStore(p).BeforeFile(call.ID, g.Path, t, turn, threadName); err != nil {
				return "The engine refuses: it could not keep a copy of " + t + " before you change it (" + err.Error() + "). Nothing was changed."
			}
			return ""
		}
	}
	return ""
}

// keeps says whether undo keeps a copy of path: outside her folder, which has its own history,
// and outside the engine's state (docs/architecture.md § 5.6).
func keeps(p home.Paths, path string) bool {
	return path != "" && !undo.Within(path, undo.Resolve(p.Home)) && !undo.Within(path, undo.Resolve(p.State))
}

// hookCall reads the hook's arguments and the call on its standard input.
func hookCall(name string, args []string, errOut io.Writer) (home.Paths, undo.Call, bool) {
	if len(args) != 4 || !door.ValidThread(args[1]) || !undo.ValidSession(args[2]) || !undo.ValidTurn(args[3]) {
		fmt.Fprintf(errOut, "usage: assistant %s <folder> <thread> <session> <turn>, the call on standard input\n", name)
		return home.Paths{}, undo.Call{}, false
	}
	p, _, err := open(args[0])
	if err != nil {
		fmt.Fprintln(errOut, "the engine could not open her folder")
		return p, undo.Call{}, false
	}
	input, err := io.ReadAll(io.LimitReader(stdin, 4<<20))
	if err != nil {
		fmt.Fprintln(errOut, "the engine could not read the call")
		return p, undo.Call{}, false
	}
	call, err := undo.ParseCall(input)
	if err != nil {
		fmt.Fprintln(errOut, err)
		return p, undo.Call{}, false
	}
	return p, call, true
}

// cmdHookBefore is the hook Claude Code runs before each call of her file tools: it keeps what the
// file outside her folder holds, under the turn, to be taken back. A call whose copy could not be
// kept does not run (G5).
func cmdHookBefore(args []string, _, errOut io.Writer) int {
	p, call, ok := hookCall("hook-before", args, errOut)
	if !ok {
		return 1
	}
	t := call.Target(p.Home)
	if !keeps(p, t) {
		return 0
	}
	if call.ID == "" {
		fmt.Fprintln(errOut, "The engine refuses: it keeps a copy of "+t+" before you change it, and this call has no id to keep it under.")
		return 2
	}
	if err := undoStore(p).BeforeFile(call.ID, "/", t, args[3], args[1]); err != nil {
		fmt.Fprintln(errOut, "The engine refuses: it could not keep a copy of "+t+" before you change it ("+err.Error()+"). Nothing was changed.")
		return 2
	}
	return 0
}

// cmdHookAfter is the hook Claude Code runs after each call of her file tools: it records what the
// call changed outside her folder, under its turn, and writes each change in your journal. It
// never refuses: the call already ran.
func cmdHookAfter(args []string, _, errOut io.Writer) int {
	p, call, ok := hookCall("hook-after", args, errOut)
	if !ok {
		return 1
	}
	if !undo.FileTools[call.Tool] || call.ID == "" {
		return 0
	}
	changes, err := undoStore(p).AfterFile(call.ID)
	if jerr := journalChanges(p, changes); jerr != nil {
		err = errors.Join(err, jerr)
	}
	if err != nil {
		fmt.Fprintln(errOut, "the engine could not record what this call changed:", err)
		return 1
	}
	return 0
}

// journalChanges writes each change in your journal, with its turn.
func journalChanges(p home.Paths, cs []undo.Change) error {
	y := journal.OpenYours(p)
	var errs []error
	for _, ch := range cs {
		errs = append(errs, y.Append(ch.At, "file · "+ch.Thread, ch.Turn+" "+ch.What()+" "+ch.Path))
	}
	return errors.Join(errs...)
}

// turnLines are a turn's changes, as the person or she reads them.
func turnLines(t undo.Turn) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s · %s · %s\n", t.ID, t.At.Local().Format("2006-01-02 15:04"), t.Thread)
	for _, c := range t.Paths() {
		fmt.Fprintf(&b, "  %s %s\n", c.What(), c.Path)
	}
	return b.String()
}

// undoTurn takes a turn back, writing only outside her folder and the engine's state; what it put
// back is kept under a turn of its own, to be taken back too. It returns what to tell.
func undoTurn(p home.Paths, c home.Config, id, threadName string) (string, error) {
	may := func(path string) bool { return keeps(p, path) }
	back := undo.NewTurn(time.Now())
	o, err := undoStore(p).Undo(id, back, threadName, may)
	if jerr := journalChanges(p, o.Back); jerr != nil {
		err = errors.Join(err, jerr)
	}
	if err != nil {
		return "", err
	}
	var b strings.Builder
	switch len(o.Back) {
	case 0:
		b.WriteString("Nothing to put back.\n")
	default:
		fmt.Fprintf(&b, "Put back as before turn %s (this can be taken back too: turn %s):\n", id, back)
		for _, ch := range o.Back {
			fmt.Fprintf(&b, "  %s\n", ch.Path)
		}
	}
	if len(o.Left) > 0 {
		b.WriteString("Left as they are:\n")
		for _, l := range o.Left {
			fmt.Fprintf(&b, "  %s\n", l)
		}
	}
	return b.String(), nil
}

// undoList is what her turns changed outside her folder, the newest first, the last days.
func undoList(p home.Paths, max int) (string, error) {
	ts, err := undoStore(p).Turns()
	if err != nil {
		return "", err
	}
	if len(ts) == 0 {
		return "Nothing of hers to take back: she changed nothing outside her folder in the last 30 days.\n", nil
	}
	var b strings.Builder
	for i, t := range ts {
		if i == max {
			fmt.Fprintf(&b, "and %d older turns\n", len(ts)-max)
			break
		}
		b.WriteString(turnLines(t))
	}
	return b.String(), nil
}

// cmdUndo lists what her turns changed outside her folder, and takes one back.
func cmdUndo(args []string, out, errOut io.Writer) int {
	usage := "usage: assistant undo [folder]; assistant undo <turn> [folder]"
	var id string
	if len(args) > 0 && undo.ValidTurn(args[0]) {
		id, args = args[0], args[1:]
	}
	if len(args) > 1 {
		fmt.Fprintln(errOut, usage)
		return 2
	}
	folder := ""
	if len(args) == 1 {
		folder = args[0]
	}
	p, c, err := open(folder)
	if err != nil {
		fmt.Fprintln(errOut, "assistant undo:", err)
		return 1
	}
	var text string
	if id == "" {
		text, err = undoList(p, 20)
	} else {
		text, err = undoTurn(p, c, id, "terminal")
	}
	if err != nil {
		fmt.Fprintln(errOut, "assistant undo:", err)
		return 1
	}
	fmt.Fprint(out, text)
	return 0
}

func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}
