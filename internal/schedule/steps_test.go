package schedule

import (
	"testing"
	"time"
)

func TestSteps(t *testing.T) {
	s, err := ParseSteps([][]string{{"daily", "14d"}, {"weekly", "60d"}, {"monthly"}})
	if err != nil || len(s) != 3 || s[1].Until != 60 {
		t.Fatalf("%+v %v", s, err)
	}
	for _, bad := range [][][]string{nil, {{"daily", "14d"}}, {{"hourly"}}, {{"daily", "14"}, {"monthly"}},
		{{"daily", "14d"}, {"weekly", "10d"}, {"monthly"}}, {{"daily", "14d", "x"}, {"monthly"}}, {{"monthly", "3d"}}} {
		if _, err := ParseSteps(bad); err == nil {
			t.Errorf("%v: accepted", bad)
		}
	}
	first := time.Date(2026, 1, 1, 3, 10, 0, 0, time.UTC)
	day := func(n int, h int) time.Time { return first.AddDate(0, 0, n).Add(time.Duration(h) * time.Hour) }
	for _, c := range []struct {
		last, now time.Time
		due       bool
	}{
		{time.Time{}, first, true},
		{day(3, 0), day(4, -1), true}, // the next night, a little earlier
		{day(3, 0), day(3, 10), false},
		{day(20, 0), day(21, 0), false}, // weekly after day 14
		{day(20, 0), day(27, 0), true},
		{day(70, 0), day(90, 0), false}, // monthly after day 60
		{day(70, 0), day(101, 0), true},
	} {
		if got := s.Due(first, c.last, c.now); got != c.due {
			t.Errorf("last %s, now %s: due %v", c.last.Format("01-02 15h"), c.now.Format("01-02 15h"), got)
		}
	}
}
