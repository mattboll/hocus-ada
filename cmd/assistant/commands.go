package main

import (
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/install"
	"github.com/mattboll/hocus-ada/internal/journal"
)

func cmdInstall(args []string, out, errOut io.Writer) int {
	fs := flag.NewFlagSet("install", flag.ContinueOnError)
	fs.SetOutput(errOut)
	if fs.Parse(args) != nil || fs.NArg() > 1 {
		fmt.Fprintln(errOut, "usage: assistant install [folder]")
		return 2
	}
	dir, err := home.Dir(fs.Arg(0))
	if err != nil {
		fmt.Fprintln(errOut, "assistant install:", err)
		return 1
	}
	r, err := install.Install(dir)
	if err != nil {
		fmt.Fprintln(errOut, "assistant install:", err)
		return 1
	}
	if !r.Created {
		fmt.Fprintf(out, "%s is already her folder: nothing changed.\n", dir)
		return 0
	}
	fmt.Fprintf(out, "Her folder is ready: %s\n", dir)
	fmt.Fprintf(out, "Her outside journal, which only you read: %s\n", r.Paths.Outside)
	return 0
}

func cmdJournal(args []string, out, errOut io.Writer) int {
	fs := flag.NewFlagSet("journal", flag.ContinueOnError)
	fs.SetOutput(errOut)
	outside := fs.Bool("outside", false, "print the outside journal: what readers read and wrote")
	since := fs.String("since", "", "from this day on, YYYY-MM-DD (default: today)")
	if fs.Parse(args) != nil || fs.NArg() > 1 {
		fmt.Fprintln(errOut, "usage: assistant journal [--outside] [--since YYYY-MM-DD] [folder]")
		return 2
	}
	from := time.Now()
	if *since != "" {
		t, err := time.ParseInLocation("2006-01-02", *since, time.Local)
		if err != nil {
			fmt.Fprintln(errOut, "assistant journal: --since takes a day, YYYY-MM-DD")
			return 2
		}
		from = t
	}
	dir, err := home.Dir(fs.Arg(0))
	if err == nil {
		var p home.Paths
		if p, err = home.Open(dir); err == nil {
			d := journal.OpenYours(p).Dir()
			if *outside {
				d = journal.OpenOutside(p).Dir()
			}
			err = journal.Print(out, d, from)
		}
	}
	if err != nil {
		fmt.Fprintln(errOut, "assistant journal:", err)
		return 1
	}
	return 0
}
