package clock

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/mattboll/hocus-ada/internal/journal"
	"github.com/mattboll/hocus-ada/internal/run"
	"github.com/mattboll/hocus-ada/internal/schedule"
	"github.com/mattboll/hocus-ada/internal/turn"
)

// Report is what a background run says of itself in your journal: a closed state and its cost;
// a line of its own only from a run that read nothing from outside (the dream, the digest).
type Report struct {
	State string // done, failed, waiting for the person, nothing to do
	Line  string
	Cost  float64
	Quiet bool // nothing happened worth a line in your journal: a designation that found nothing new
}

// RunFunc runs one background run of a kind, for the one named name when the kind has names.
type RunFunc func(ctx context.Context, name string) (Report, error)

// Run runs one background run and writes what it did in your journal, then commits her folder.
// Over the daily budget, it starts nothing and says so (I19).
func (k *Clock) Run(ctx context.Context, kind, name string, kinds map[string]RunFunc) error {
	f, ok := kinds[kind]
	if !ok {
		return fmt.Errorf("unknown run %q", kind)
	}
	who := strings.TrimSpace("run " + kind + " " + name)
	var text string
	var runErr error
	// A designation is the person's gesture: like their message, never refused for budget.
	if budget := k.Config.DailyBudgetUSD; budget > 0 && kind != Designate && k.spent() >= budget {
		text = fmt.Sprintf("Not started: the daily budget is reached (%.2f $).", budget)
	} else {
		var rep Report
		rep, runErr = f(ctx, name)
		if rep.Quiet && runErr == nil {
			return nil
		}
		if rep.State == "" {
			rep.State = "done"
		}
		if runErr != nil {
			rep.State = "failed"
		}
		text = rep.State + "."
		if line := strings.TrimSpace(rep.Line); line != "" {
			text += "\n" + line
		}
		text += fmt.Sprintf("\nEstimated cost: %.3f $.", rep.Cost)
	}
	now := k.now()
	err := journal.OpenYours(k.Paths).Append(now, who, text)
	unlock, lerr := turn.Lock(k.Paths, true)
	if lerr != nil {
		return lerr
	}
	defer unlock()
	if cerr := turn.AfterWrite(k.Paths, now, who); err == nil {
		err = cerr
	}
	if runErr != nil {
		return runErr
	}
	if kind == Dream && !strings.HasPrefix(text, "Not started") {
		err = errors.Join(err, k.improveAfterDream(now))
	}
	return err
}

// improveAfterDream starts improving when its schedule says it is due, after a dream that ended.
func (k *Clock) improveAfterDream(now time.Time) error {
	steps, err := schedule.ParseSteps(k.Config.Improve.Schedule)
	if err != nil {
		return err
	}
	due := false
	if err := UpdateState(k.Paths, func(s *State) error {
		if s.ImproveFirst.IsZero() {
			s.ImproveFirst = now
		}
		if due = steps.Due(s.ImproveFirst, s.LastImprove, now); due {
			s.LastImprove = now
		}
		return nil
	}); err != nil || !due {
		return err
	}
	return k.Start(Improve, "")
}

func (k *Clock) spent() float64 {
	background, _, err := run.Spent(k.Paths, k.now())
	if err != nil {
		return 0
	}
	return background
}
