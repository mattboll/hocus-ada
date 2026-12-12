package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"time"

	"github.com/mattboll/hocus-ada/internal/deposit"
	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/thread"
	"github.com/mattboll/hocus-ada/internal/turn"
)

// What waits for the person's answer, answered from the command line where a door has no buttons
// (desktop notifications, the terminal). Only the person types in their terminal: an answer here
// counts as their click, and goes through the same code (docs/security.md).

// answerTurns returns the turns of a folder, posting through the outbox, whose cards take the
// folder's lock as a click does.
func answerTurns(p home.Paths, c home.Config) *turn.Turns {
	out := door.OpenOutbox(p.State)
	t := turn.New(p, c, func(cmd door.Command) { out.Put(cmd) })
	lock := func() (func(), error) { return turn.Lock(p, true) }
	t.Rights.Lock, t.Deposits.Lock, t.Exits.Lock = lock, lock, lock
	return t
}

// cmdDeposits lists the deposits waiting, or deposits or drops one: assistant deposits [folder];
// assistant deposits deposit|drop <id> [folder].
func cmdDeposits(args []string, out, errOut io.Writer) int {
	usage := "usage: assistant deposits [folder] | assistant deposits deposit|drop <id> [folder]"
	if len(args) > 0 && (args[0] == deposit.ChoiceDeposit || args[0] == deposit.ChoiceDrop) {
		if len(args) < 2 || len(args) > 3 || !thread.ValidPostID(args[1]) {
			fmt.Fprintln(errOut, usage)
			return 2
		}
		p, c, err := open(argOr(args, 2))
		if err != nil {
			fmt.Fprintln(errOut, "assistant deposits:", err)
			return 1
		}
		d := answerTurns(p, c).Deposits
		if rec, ok := d.Get(args[1]); !ok || rec.State != deposit.Waiting {
			fmt.Fprintln(errOut, "assistant deposits: no deposit waiting with this id")
			return 1
		}
		_, err = d.Decide(context.Background(), args[1], args[0])
		rec, _ := d.Get(args[1])
		fmt.Fprintf(out, "The deposit is now %s.\n", rec.State)
		if err != nil {
			fmt.Fprintln(errOut, "assistant deposits:", err)
			return 1
		}
		return 0
	}
	if len(args) > 1 {
		fmt.Fprintln(errOut, usage)
		return 2
	}
	p, c, err := open(argOr(args, 0))
	var d *deposit.Deposits
	var ds []deposit.Record
	if err == nil {
		d = answerTurns(p, c).Deposits
		ds, err = d.Waiting()
	}
	if err != nil {
		fmt.Fprintln(errOut, "assistant deposits:", err)
		return 1
	}
	if len(ds) == 0 {
		fmt.Fprintln(out, "No deposit waiting.")
		return 0
	}
	fmt.Fprintln(out, "Files waiting for your answer, to put in a resource:")
	for _, r := range ds {
		fmt.Fprintf(out, "\n%s  %s · %s\n%s\n  assistant deposits deposit %s   or   assistant deposits drop %s\n",
			r.ID, r.Label, r.Thread, d.Text(r), r.ID, r.ID)
	}
	return 0
}

// cmdRights lists the proposals to change her rules waiting, shows one with the exact difference
// to its file, or answers one: assistant rights [--json] [folder]; assistant rights show <id>
// [folder]; assistant rights yes|no <id> [folder].
func cmdRights(args []string, out, errOut io.Writer) int {
	usage := "usage: assistant rights [--json] [folder] | assistant rights show <id> [folder] | assistant rights yes|no <id> [folder]"
	if len(args) > 0 && args[0] == "show" {
		if len(args) < 2 || len(args) > 3 || !thread.ValidPostID(args[1]) {
			fmt.Fprintln(errOut, usage)
			return 2
		}
		p, c, err := open(argOr(args, 2))
		if err != nil {
			fmt.Fprintln(errOut, "assistant rights:", err)
			return 1
		}
		r := answerTurns(p, c).Rights
		pr, ok := r.Show(args[1])
		if !ok {
			fmt.Fprintln(errOut, "assistant rights: no proposal with this id")
			return 1
		}
		file, _ := filepath.Rel(p.Home, r.File(pr.Proposal))
		fmt.Fprintf(out, "%s  %s · %s · %s\n%s\n\nThe exact difference to %s, as it was when shown:\n%s", pr.ID, pr.Label, pr.Thread, pr.State,
			pr.Text, file, pr.Diff)
		return 0
	}
	if len(args) > 0 && (args[0] == "yes" || args[0] == "no") {
		if len(args) < 2 || len(args) > 3 || !thread.ValidPostID(args[1]) {
			fmt.Fprintln(errOut, usage)
			return 2
		}
		p, c, err := open(argOr(args, 2))
		if err != nil {
			fmt.Fprintln(errOut, "assistant rights:", err)
			return 1
		}
		t := answerTurns(p, c)
		r := t.Rights
		ok, err := r.Decide(args[1], args[0])
		if err != nil {
			fmt.Fprintln(errOut, "assistant rights:", err)
			return 1
		}
		if !ok {
			fmt.Fprintln(errOut, "assistant rights: no proposal waiting with this id")
			return 1
		}
		pr, _ := r.Get(args[1])
		fmt.Fprintf(out, "The proposal is now %s.\n", pr.State)
		// Her own proposal: she learns it at once and goes on in its thread (#76).
		if err := t.Clicked(context.Background(), args[1]); err != nil {
			fmt.Fprintln(errOut, "assistant rights:", err)
			return 1
		}
		return 0
	}
	asJSON := len(args) > 0 && args[0] == "--json"
	if asJSON {
		args = args[1:]
	}
	if len(args) > 1 {
		fmt.Fprintln(errOut, usage)
		return 2
	}
	p, c, err := open(argOr(args, 0))
	if err != nil {
		fmt.Fprintln(errOut, "assistant rights:", err)
		return 1
	}
	ps, err := answerTurns(p, c).Rights.Waiting()
	if err != nil {
		fmt.Fprintln(errOut, "assistant rights:", err)
		return 1
	}
	if asJSON {
		type shown struct {
			ID       string `json:"id"`
			Kind     string `json:"kind"`
			Name     string `json:"name,omitempty"`
			Thread   string `json:"thread"`
			From     string `json:"from"`
			Created  string `json:"created"`
			Label    string `json:"label"`
			Headline string `json:"headline"`
			Text     string `json:"text"`
			Diff     string `json:"diff"`
		}
		all := []shown{}
		for _, pr := range ps {
			all = append(all, shown{pr.ID, string(pr.Kind), pr.Name, pr.Thread, pr.From, pr.Created.Format(time.RFC3339),
				pr.Label, pr.Headline, pr.Text, pr.Diff})
		}
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		if err := enc.Encode(all); err != nil {
			fmt.Fprintln(errOut, "assistant rights:", err)
			return 1
		}
		return 0
	}
	if len(ps) == 0 {
		fmt.Fprintln(out, "No proposal waiting.")
		return 0
	}
	fmt.Fprintln(out, "Proposals to change her rules, waiting for your answer:")
	for _, pr := range ps {
		fmt.Fprintf(out, "\n%s  %s · %s\n%s\n  assistant rights yes %s   or   assistant rights no %s\n",
			pr.ID, pr.Label, pr.Thread, pr.Text, pr.ID, pr.ID)
	}
	return 0
}

// cmdApprove lists the approvals waiting, or answers one: assistant approve [folder];
// assistant approve yes|no <id> [folder]. An approval waits in the doors' service, for a while:
// no answer is a no.
func cmdApprove(args []string, out, errOut io.Writer) int {
	usage := "usage: assistant approve [folder] | assistant approve yes|no <id> [folder]"
	if len(args) > 0 && (args[0] == "yes" || args[0] == "no") {
		if len(args) < 2 || len(args) > 3 || !door.ValidAskID(args[1]) {
			fmt.Fprintln(errOut, usage)
			return 2
		}
		p, _, err := open(argOr(args, 2))
		ok := false
		if err == nil {
			ok, err = door.AnswerAsk(door.AskSocket(p), args[1], args[0])
		}
		if err != nil {
			fmt.Fprintln(errOut, "assistant approve:", err)
			return 1
		}
		if !ok {
			fmt.Fprintln(errOut, "assistant approve: no approval waiting with this id: answered, or past its time (no answer is a no)")
			return 1
		}
		fmt.Fprintf(out, "Answered: %s.\n", args[0])
		return 0
	}
	if len(args) > 1 {
		fmt.Fprintln(errOut, usage)
		return 2
	}
	p, _, err := open(argOr(args, 0))
	var asks []door.WaitingAsk
	if err == nil {
		asks, err = door.WaitingAsks(door.AskSocket(p))
	}
	if err != nil {
		fmt.Fprintln(errOut, "assistant approve:", err)
		return 1
	}
	if len(asks) == 0 {
		fmt.Fprintln(out, "No approval waiting.")
		return 0
	}
	fmt.Fprintln(out, "Approvals waiting for your answer; without one by its time, it is a no:")
	for _, a := range asks {
		fmt.Fprintf(out, "\n%s  %s · %s · until %s\n%s\n  assistant approve yes %s   or   assistant approve no %s\n",
			a.ID, a.Headline, a.Thread, a.Until.Format("15:04:05"), a.Text, a.ID, a.ID)
	}
	return 0
}
