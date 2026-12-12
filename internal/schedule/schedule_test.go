package schedule

import (
	"testing"
	"time"
)

func TestNext(t *testing.T) {
	// Thursday 2026-11-12, 10:00.
	now := time.Date(2026, 11, 12, 10, 0, 0, 0, time.UTC)
	cases := []struct{ expr, want string }{
		{"*-*-* 07:30", "2026-11-13 07:30"}, // already past today
		{"*-*-* 10:00", "2026-11-13 10:00"}, // strictly after
		{"*-*-* 10:01", "2026-11-12 10:01"},
		{"Mon..Fri 08:00", "2026-11-13 08:00"},
		{"Sat..Mon 08:00", "2026-11-14 08:00"},
		{"Mon,Wed 09:15", "2026-11-16 09:15"},
		{"Mon..Tue,Thu 11:00", "2026-11-12 11:00"},
		{"sun 04:00", "2026-11-15 04:00"},
		{"*-*-31 09:00", "2026-12-31 09:00"}, // November has no 31st
		{"*-02-29 09:00", "2028-02-29 09:00"},
		{"*-12-25 09:00", "2026-12-25 09:00"},
		{"2027-01-04 09:00", "2027-01-04 09:00"},
		{"Fri *-*-13 09:00", "2026-11-13 09:00"},
		{"Mon *-*-* 6:05", "2026-11-16 06:05"},
		{"daily", "2026-11-13 00:00"},
		{"weekly", "2026-11-16 00:00"},
		{"monthly", "2026-12-01 00:00"},
	}
	for _, c := range cases {
		s, err := Parse(c.expr)
		if err != nil {
			t.Errorf("%s: %v", c.expr, err)
			continue
		}
		got, err := s.Next(now)
		if err != nil || got.Format("2006-01-02 15:04") != c.want {
			t.Errorf("%s: %s %v, want %s", c.expr, got.Format("2006-01-02 15:04"), err, c.want)
		}
	}
	if got, _ := Every(5 * time.Minute).Next(now.Add(30 * time.Second)); got.Format("15:04:05") != "10:05:00" {
		t.Errorf("every 5 minutes: %s", got)
	}
	past, _ := Parse("2026-01-01 09:00")
	if _, err := past.Next(now); err != ErrNever {
		t.Errorf("a date in the past: %v", err)
	}
}

func TestRefused(t *testing.T) {
	for _, expr := range []string{
		"", "07:30:00", "25:00", "*-*-* 7", "every day", "Mon Tue 08:00", "Funday 08:00",
		"*-*-32 08:00", "*-13-01 08:00", "*-02-30 08:00", "2026-*-01 08:00", "2026-11-* 08:00",
		"*-11-* 08:00", "*-*-* *-*-* 08:00", "Mon *-*-* 08:00 extra", "hourly", "-1-1-1 08:00",
	} {
		if _, err := Parse(expr); err == nil {
			t.Errorf("%q was accepted", expr)
		}
	}
}
