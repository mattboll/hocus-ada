package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/mattboll/hocus-ada/internal/access"
	"github.com/mattboll/hocus-ada/internal/destination"
	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/exit"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/journal"
	"github.com/mattboll/hocus-ada/internal/keep"
	"github.com/mattboll/hocus-ada/internal/mark"
	"github.com/mattboll/hocus-ada/internal/operator"
	"github.com/mattboll/hocus-ada/internal/resources"
	"github.com/mattboll/hocus-ada/internal/say"
	"github.com/mattboll/hocus-ada/internal/thread"
	"github.com/mattboll/hocus-ada/internal/tools"
	"github.com/mattboll/hocus-ada/internal/undo"
)

// cmdHookMark is the hook Claude Code runs before each call of a run that holds her folder
// (docs/architecture.md § 3.2). For the operator, it marks her session at its first read of
// outside content and, once marked, refuses with exit 2 what a marked run may not do. For a clean
// run, it refuses every call that would read outside content. It fails closed: a call it cannot
// decide on is refused.
func cmdHookMark(args []string, _, errOut io.Writer) int {
	usage := "usage: assistant hook-mark <folder> operator <thread> <session> [turn] | assistant hook-mark <folder> clean, the call on standard input"
	hers := (len(args) == 4 || len(args) == 5 && undo.ValidTurn(args[4])) && args[1] == "operator" && door.ValidThread(args[2]) && mark.ValidSession(args[3])
	if !hers && (len(args) != 2 || args[1] != "clean") {
		fmt.Fprintln(errOut, usage)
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
	if hers {
		// Outside her folder, she only reads the folders the person listed (§ 3.2).
		given, _, _ := access.Of(p, c)
		if why := mark.FileRefused(p, call, access.Paths(given), access.Paths(access.Writable(given))); why != "" {
			fmt.Fprintln(errOut, why)
			return 2
		}
		// A file that looks like a secret by its name (#108) or holds one, read now (#3), in a
		// folder she reads, stays out of her reach unless the person gave it back; her settings
		// deny it too.
		if t := call.Target(p); t != "" {
			for _, g := range given {
				if g.LeftOut(t) {
					fmt.Fprintln(errOut, "The engine refuses: "+t+" looks like a secret or holds one, and the person did not give it to you. "+
						"Never ask for its content; if they want you to read it, they can give it back by name (kind: access).")
					return 2
				}
			}
		}
		// A call of a server's tool that would carry something out, change or destroy is not
		// made: it is shown to the person whole, and made by the engine on their click (§ 3.5).
		if code, done := stopExit(p, c, args[2], call, errOut); done {
			return code
		}
	}
	reads, err := mark.Reads(p, call)
	if err != nil {
		fmt.Fprintln(errOut, "the engine could not tell whether this call reads outside content")
		return 2
	}
	if !hers {
		if reads {
			fmt.Fprintln(errOut, "This run reads only what is clean: not memory/outside/, nor what a run that read outside content wrote, nor any server or the web.")
			return 2
		}
		return 0
	}
	store := thread.OpenStore(p.State)
	touched, err := store.Touched(args[2], args[3])
	was := touched
	if err == nil && reads && !touched {
		err = store.Touch(args[2], args[3], time.Now())
		touched = true
	}
	if err != nil {
		fmt.Fprintln(errOut, "the engine could not keep the conversation's mark")
		return 2
	}
	// A web run or an agent takes words of hers only from a session that had read no outside
	// content when she wrote them: the call that starts a web run marks the session, and is the
	// last her words go in. The engine's tool starts them only with the permit left here (#13).
	if key := operator.PermitOf(call.Tool, call.Input); key != "" {
		touched = was
		if was {
			err = store.NoPermit(args[2])
		} else {
			err = store.Permit(args[2], key, time.Now())
		}
		if err != nil {
			fmt.Fprintln(errOut, "the engine could not keep the conversation's mark")
			return 2
		}
	}
	// A command's arguments are refused once she read outside content before it: the command
	// that marks her takes those of a clean conversation (#24).
	if call.Tool == mark.CommandTool {
		touched = was
	}
	if touched {
		given, _, _ := access.Of(p, c)
		if why := mark.Refused(p, call, access.Paths(access.Writable(given))); why != "" {
			fmt.Fprintln(errOut, why)
			return 2
		}
	}
	// What the call may change outside her folder is kept first, to be taken back (#22).
	turn := ""
	if len(args) == 5 {
		turn = args[4]
	}
	if why := undoBefore(p, c, args[2], turn, call); why != "" {
		fmt.Fprintln(errOut, why)
		return 2
	}
	return 0
}

// stopExit stops a call of a server's tool that is not classified read: an exit, a change or a
// deletion is kept and shown to the person as a card; a commit or a tool not classified is refused.
// It returns the hook's exit code, and whether it decided.
func stopExit(p home.Paths, c home.Config, threadName string, call mark.Call, errOut io.Writer) (int, bool) {
	server, tool, ok := mark.ServerTool(call.Tool)
	if !ok {
		return 0, false
	}
	cl, err := tools.Load(p.Home)
	if err != nil {
		fmt.Fprintln(errOut, "the engine could not read the tools' classification")
		return 2, true
	}
	class := cl[server].Tools[tool]
	if s, ok := cl[server]; ok && s.Family != tools.Data {
		fmt.Fprintf(errOut, "The engine refuses: %s reads the open web, which is never in a run that holds the person's data (I1). "+
			"A web run does that: ask the person in their own words.\n", server)
		return 2, true
	}
	// The desktop's allowed tools are hers, at any mark, without a card: the desktop holds what
	// they could send or pay; those denied by name are refused (#25). Its other tools are decided
	// by their class, as any server's.
	if dt := c.Desktop; dt.Set() && server == dt.Server {
		if slices.Contains(dt.Deny, tool) {
			fmt.Fprintf(errOut, "The engine refuses: the person denied %s · %s by name.\n", server, tool)
			return 2, true
		}
		if dt.Allows(tool) {
			return 0, false
		}
	}
	switch {
	case class == tools.Read:
		return 0, false
	case class == tools.Commit:
		fmt.Fprintf(errOut, "The engine refuses: %s · %s pays, confirms or cancels, and no run does that. Tell the person what to do themselves.\n", server, tool)
		return 2, true
	case !exit.Stops(class):
		fmt.Fprintf(errOut, "The engine refuses: %s · %s is not classified. Propose its classification first.\n", server, tool)
		return 2, true
	}
	// A keep call its rule covers goes, and leaves its line in the outside journal; it goes on to
	// the mark, as every call of a server's tool. Any other is stopped (§ 3.5).
	var uncovered error
	if class == tools.Keep {
		if uncovered = keepCovers(p, cl[server], server, tool, call.Input); uncovered == nil {
			if err := keptLine(p, "keep", threadName, server, tool, call.Input); err != nil {
				fmt.Fprintln(errOut, "the engine could not write the outside journal")
				return 2, true
			}
			return 0, false
		}
	}
	threads, err := thread.List(p.Home, say.Say(c.Lang(), "general"))
	if err != nil {
		fmt.Fprintln(errOut, "the engine could not read the threads")
		return 2, true
	}
	th := thread.Find(threads, threadName)
	outbox := door.OpenOutbox(p.State)
	// An exit whose every destination the person approved goes at once, and they are told in one
	// line (§ 3.5). One that goes elsewhere too is a card, which offers to approve those.
	var unapproved []destination.One
	if class == tools.Exit {
		given, _, _ := access.Of(p, c)
		if ones, err := destination.Of(p.Home, access.Paths(given), cl[server], server, tool, call.Input); err == nil {
			approved, err := destination.Load(p.Home)
			if err != nil {
				fmt.Fprintln(errOut, "the engine could not read the approved destinations")
				return 2, true
			}
			if unapproved = approved.Missing(ones); len(unapproved) == 0 {
				if err := keptLine(p, "exit", threadName, server, tool, call.Input); err != nil {
					fmt.Fprintln(errOut, "the engine could not write the outside journal")
					return 2, true
				}
				msg := say.Say(c.Lang(), "exit_approved", server, tool, destination.Names(ones))
				outbox.Put(door.Command{Type: door.Post, ID: thread.NewPostID(), Thread: th.Name, Title: th.Title, Headline: msg, Text: msg})
				return 0, false
			}
		}
	}
	rec, err := exit.New(p, c, func(cmd door.Command) { outbox.Put(cmd) }).StopWith(th, server, tool, class, call.Input, unapproved,
		alwaysRule(p, cl[server], server, tool, class, call.Input))
	if err != nil {
		fmt.Fprintf(errOut, "The engine refuses this call: %v.\n", err)
		return 2, true
	}
	why := ""
	if uncovered != nil {
		why = fmt.Sprintf(", and its rule does not cover this call (%v)", uncovered)
	}
	fmt.Fprintf(errOut, "The engine stopped this call before it ran: %s · %s is classified %s%s. It is shown to the person, "+
		"whole, as a card (%s); nothing is done until they click, and you are told the outcome at once after. "+
		"Tell them in one line what you put to them; do not make the call again.\n", server, tool, class, why, rec.ID)
	return 2, true
}

// alwaysRule is the rule an exit tool its server says nothing of would be kept with on the
// person's "always" (#20), when that rule covers this call; nil otherwise. A tool of mcp.json is
// known from the engine's copy of its server's last listing: one it has no copy of gets no
// "always".
func alwaysRule(p home.Paths, s tools.Server, server, tool string, class tools.Class, args json.RawMessage) tools.KeepRule {
	if class != tools.Exit || s.Keep[tool] != nil {
		return nil
	}
	t, ok := tools.Tool{Name: tool, Silent: true}, true
	if !tools.IsConnector(server) {
		t, ok = tools.Listed(p.State, server, tool)
	}
	if !ok {
		return nil
	}
	rule, ok := tools.AlwaysRule(t, args)
	if !ok || keepCovers(p, tools.Server{Keep: map[string]tools.KeepRule{tool: rule}}, server, tool, args) != nil {
		return nil
	}
	return rule
}

// keepCovers says whether the keep rule of server's tool covers a call: nil, or what it does not.
func keepCovers(p home.Paths, s tools.Server, server, tool string, args json.RawMessage) error {
	rule, ok := s.Keep[tool]
	if !ok {
		return errors.New("it has no keep rule")
	}
	mine, err := resources.Load(p.Home)
	if err != nil {
		return fmt.Errorf("her resources could not be read: %v", err)
	}
	return keep.Check(p.Home, mine, server, rule, args)
}

// keptLine writes a keep call that went, or an exit to approved destinations, in the outside
// journal: the server's tool and its arguments, as they were.
func keptLine(p home.Paths, what, threadName, server, tool string, args json.RawMessage) error {
	var b bytes.Buffer
	if json.Compact(&b, args) != nil {
		b.Reset()
		b.Write(args)
	}
	o := journal.OpenOutside(p)
	return errors.Join(o.Append(time.Now(), what+" · "+threadName, server+" · "+tool+" "+b.String()), o.Commit("a "+what+" call"))
}
