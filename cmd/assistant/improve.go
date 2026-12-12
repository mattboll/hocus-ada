package main

import (
	"fmt"
	"io"
	"time"

	"github.com/mattboll/hocus-ada/internal/say"

	"github.com/mattboll/hocus-ada/internal/improve"
)

// cmdImprove lists improving's proposals not yet answered and the draft issues it kept, marks a
// proposal, or drops a draft: assistant improve [folder]; assistant improve keep|refuse <id>
// [folder]; assistant improve drop <id> [folder]. Marking works with any door, buttons or not.
func cmdImprove(args []string, out, errOut io.Writer) int {
	usage := "usage: assistant improve [folder] | assistant improve keep|refuse <id> [folder] | assistant improve drop <id> [folder]"
	if len(args) > 0 && (args[0] == "keep" || args[0] == "refuse") {
		if len(args) < 2 || len(args) > 3 || !improve.ValidProposalID(args[1]) {
			fmt.Fprintln(errOut, usage)
			return 2
		}
		choice := map[string]string{"keep": improve.Kept, "refuse": improve.Refused}[args[0]]
		p, c, err := open(argOr(args, 2))
		changed := false
		if err == nil {
			changed, err = improve.DecideProposal(p, c, nil, time.Now(), args[1], choice)
		}
		if err != nil {
			fmt.Fprintln(errOut, "assistant improve "+args[0]+":", err)
			return 1
		}
		if !changed {
			fmt.Fprintln(errOut, "assistant improve "+args[0]+": no proposal waiting with this id")
			return 1
		}
		fmt.Fprintln(out, say.Say(c.Lang(), "improve_"+choice))
		return 0
	}
	if len(args) > 0 && args[0] == "drop" {
		if len(args) < 2 || len(args) > 3 || !improve.ValidIssueID(args[1]) {
			fmt.Fprintln(errOut, usage)
			return 2
		}
		p, _, err := open(argOr(args, 2))
		if err == nil {
			err = improve.DropIssue(p, args[1])
		}
		if err != nil {
			fmt.Fprintln(errOut, "assistant improve drop:", err)
			return 1
		}
		fmt.Fprintln(out, "Dropped.")
		return 0
	}
	if len(args) > 1 {
		fmt.Fprintln(errOut, usage)
		return 2
	}
	p, _, err := open(argOr(args, 0))
	var ds []improve.Draft
	var prs []improve.Proposal
	if err == nil {
		ds, err = improve.Drafts(p)
	}
	if err == nil {
		prs, err = improve.Proposals(p)
	}
	if err != nil {
		fmt.Fprintln(errOut, "assistant improve:", err)
		return 1
	}
	waiting := 0
	for _, pr := range prs {
		if pr.State != improve.Unanswered {
			continue
		}
		if waiting == 0 {
			fmt.Fprintln(out, "Proposals improving wrote, from outside, waiting for your answer:")
		}
		waiting++
		fmt.Fprintf(out, "\n%s  %s · %s\n  assistant improve keep %s   or   assistant improve refuse %s\n",
			pr.ID, pr.Axis, pr.Title, pr.ID, pr.ID)
	}
	if waiting > 0 {
		fmt.Fprintln(out)
	}
	if len(ds) == 0 {
		fmt.Fprintln(out, "No draft issue. Improving keeps some when config.json says \"improve\": {\"engine_proposals\": \"issue\"}.")
		return 0
	}
	fmt.Fprintln(out, "Draft issues improving wrote, from outside: read each before creating it.")
	for _, d := range ds {
		fmt.Fprintf(out, "\n%s  %s\n  %s\n  to create it: %s\n  to drop it:   assistant improve drop %s\n",
			d.ID, d.Issue.Title, d.Body, improve.Command(d), d.ID)
	}
	return 0
}
