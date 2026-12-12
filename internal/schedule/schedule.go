// Package schedule reads the schedules of recurring runs, a small part of systemd's calendar
// expressions, without systemd (docs/architecture.md I19):
//
//	[weekdays] [date] HH:MM
//
// weekdays: Mon…Sun, as a list (Mon,Thu) or a range (Mon..Fri), or both (Mon..Wed,Fri);
// date: *-*-*, *-*-DD, *-MM-DD or YYYY-MM-DD; and the words daily, weekly (Monday 00:00) and
// monthly (the 1st, 00:00). Anything else is refused.
package schedule

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Schedule is a parsed expression.
type Schedule struct {
	expr     string
	weekdays map[time.Weekday]bool // empty: every day
	year     int                   // 0: every year
	month    int                   // 0: every month
	day      int                   // 0: every day
	hour     int
	minute   int
	every    time.Duration // Every: an interval, not a time of day
}

// Every is a schedule that comes back every d, from the minute it is asked; Parse never returns
// one, so no expression a person or a run writes repeats more often than once a day.
func Every(d time.Duration) Schedule {
	return Schedule{expr: "every " + d.String(), every: d}
}

var days = map[string]time.Weekday{
	"mon": time.Monday, "tue": time.Tuesday, "wed": time.Wednesday, "thu": time.Thursday,
	"fri": time.Friday, "sat": time.Saturday, "sun": time.Sunday,
}

var (
	timeRE = regexp.MustCompile(`^(\d{1,2}):(\d{2})$`)
	dateRE = regexp.MustCompile(`^(\*|\d{4})-(\*|\d{2})-(\*|\d{2})$`)
)

// Parse reads an expression.
func Parse(expr string) (Schedule, error) {
	s := Schedule{expr: strings.TrimSpace(expr)}
	switch strings.ToLower(s.expr) {
	case "daily":
		return s, nil
	case "weekly":
		s.weekdays = map[time.Weekday]bool{time.Monday: true}
		return s, nil
	case "monthly":
		s.day = 1
		return s, nil
	}
	parts := strings.Fields(s.expr)
	if len(parts) == 0 || len(parts) > 3 {
		return s, fmt.Errorf("schedule %q: [weekdays] [date] HH:MM", expr)
	}
	m := timeRE.FindStringSubmatch(parts[len(parts)-1])
	if m == nil {
		return s, fmt.Errorf("schedule %q: it ends with a time, HH:MM", expr)
	}
	s.hour, _ = strconv.Atoi(m[1])
	s.minute, _ = strconv.Atoi(m[2])
	if s.hour > 23 || s.minute > 59 {
		return s, fmt.Errorf("schedule %q: no such time", expr)
	}
	rest := parts[:len(parts)-1]
	if len(rest) > 0 && !strings.Contains(rest[0], "-") || len(rest) == 2 {
		w, err := weekdays(rest[0])
		if err != nil {
			return s, fmt.Errorf("schedule %q: %w", expr, err)
		}
		s.weekdays, rest = w, rest[1:]
	}
	if len(rest) == 1 {
		d := dateRE.FindStringSubmatch(rest[0])
		if d == nil {
			return s, fmt.Errorf("schedule %q: a date is *-*-*, *-*-DD, *-MM-DD or YYYY-MM-DD", expr)
		}
		if d[1] != "*" && d[2] == "*" || (d[1] != "*" || d[2] != "*") && d[3] == "*" {
			return s, fmt.Errorf("schedule %q: a date is *-*-*, *-*-DD, *-MM-DD or YYYY-MM-DD", expr)
		}
		s.year, _ = strconv.Atoi(strings.Trim(d[1], "*"))
		s.month, _ = strconv.Atoi(strings.Trim(d[2], "*"))
		s.day, _ = strconv.Atoi(strings.Trim(d[3], "*"))
		if s.month > 12 || d[2] != "*" && s.month == 0 || s.day > 31 || d[3] != "*" && s.day == 0 {
			return s, fmt.Errorf("schedule %q: no such date", expr)
		}
		if s.month != 0 && s.day > daysIn(2024, time.Month(s.month)) { // 2024: 29 February exists
			return s, fmt.Errorf("schedule %q: no such date", expr)
		}
	}
	return s, nil
}

func weekdays(s string) (map[time.Weekday]bool, error) {
	out := map[time.Weekday]bool{}
	for _, item := range strings.Split(s, ",") {
		from, to, isRange := strings.Cut(item, "..")
		a, ok := days[strings.ToLower(from)]
		if !ok {
			return nil, fmt.Errorf("unknown weekday %q", from)
		}
		if !isRange {
			out[a] = true
			continue
		}
		b, ok := days[strings.ToLower(to)]
		if !ok {
			return nil, fmt.Errorf("unknown weekday %q", to)
		}
		for d := a; ; d = (d + 1) % 7 {
			out[d] = true
			if d == b {
				break
			}
		}
	}
	return out, nil
}

func daysIn(y int, m time.Month) int { return time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC).Day() }

// String is the expression as written.
func (s Schedule) String() string { return s.expr }

// ErrNever means a schedule has no time left.
var ErrNever = errors.New("the schedule has no time left")

// Next is the first time strictly after after that the schedule names, in after's location.
func (s Schedule) Next(after time.Time) (time.Time, error) {
	if s.every > 0 {
		return after.Truncate(time.Minute).Add(s.every), nil
	}
	loc := after.Location()
	d := time.Date(after.Year(), after.Month(), after.Day(), 0, 0, 0, 0, loc)
	for i := 0; i < 366*8+2; i++ { // 29 February on a Monday comes back within 28 years; 8 is enough for every other case
		day := d.AddDate(0, 0, i)
		if s.matches(day) {
			t := time.Date(day.Year(), day.Month(), day.Day(), s.hour, s.minute, 0, 0, loc)
			if t.After(after) {
				return t, nil
			}
		}
		if s.year != 0 && day.Year() > s.year {
			break
		}
	}
	return time.Time{}, ErrNever
}

func (s Schedule) matches(day time.Time) bool {
	return (len(s.weekdays) == 0 || s.weekdays[day.Weekday()]) &&
		(s.year == 0 || day.Year() == s.year) &&
		(s.month == 0 || int(day.Month()) == s.month) &&
		(s.day == 0 || day.Day() == s.day)
}
