package schedule

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Step is one step of a schedule that slows down: a frequency until a number of days after the
// start; the last step has no end.
type Step struct {
	Every string // daily, weekly, monthly
	Until int    // days after the start; 0 for the last step
}

// Steps is a schedule that slows down, as config.json writes it: [["daily", "14d"],
// ["weekly", "60d"], ["monthly"]].
type Steps []Step

// Slack is how early a run of a slowing schedule may come: one started after the dream, every
// night at about the same time, is due the next night even a little before the full day.
const Slack = 6 * time.Hour

// ParseSteps reads a schedule that slows down. Each step but the last has an end, in days,
// increasing.
func ParseSteps(raw [][]string) (Steps, error) {
	if len(raw) == 0 {
		return nil, errors.New("a schedule needs at least one step")
	}
	var out Steps
	prev := 0
	for i, r := range raw {
		last := i == len(raw)-1
		if len(r) == 0 || len(r) > 2 || (last && len(r) != 1) || (!last && len(r) != 2) {
			return nil, fmt.Errorf("step %d: [frequency, until] for each step, [frequency] for the last", i+1)
		}
		switch r[0] {
		case "daily", "weekly", "monthly":
		default:
			return nil, fmt.Errorf("step %d: %q is not daily, weekly or monthly", i+1, r[0])
		}
		st := Step{Every: r[0]}
		if !last {
			d, err := strconv.Atoi(strings.TrimSuffix(r[1], "d"))
			if err != nil || !strings.HasSuffix(r[1], "d") || d <= prev {
				return nil, fmt.Errorf("step %d: until is a number of days, as 14d, more than the step before", i+1)
			}
			st.Until, prev = d, d
		}
		out = append(out, st)
	}
	return out, nil
}

// Due says whether a run is due at now, for a schedule started at first whose last run was at
// last: the step is the one now falls in, counted from first. No last run is due.
func (s Steps) Due(first, last, now time.Time) bool {
	if last.IsZero() || first.IsZero() || len(s) == 0 {
		return true
	}
	st := s[len(s)-1]
	for _, x := range s {
		if x.Until > 0 && now.Before(first.AddDate(0, 0, x.Until)) {
			st = x
			break
		}
	}
	var next time.Time
	switch st.Every {
	case "daily":
		next = last.AddDate(0, 0, 1)
	case "weekly":
		next = last.AddDate(0, 0, 7)
	default:
		next = last.AddDate(0, 1, 0)
	}
	return !now.Before(next.Add(-Slack))
}
