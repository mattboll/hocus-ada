// Package memory builds what the operator always has in view, from her folder only, and the
// index of what is coming (docs/memory.md § 5, § 6, § 7; docs/architecture.md I2).
package memory

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/mattboll/hocus-ada/internal/destination"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/reader"
	"github.com/mattboll/hocus-ada/internal/registry"
	"github.com/mattboll/hocus-ada/internal/resources"
)

// Her memory's files the engine reads or writes, relative to her folder.
const (
	YouFile       = "memory/notes/you.md"
	MapFile       = "memory/MAP.md"
	UpcomingFile  = "memory/upcoming.md"
	QuestionsFile = "memory/questions.md"
	RemindersFile = "memory/reminders.md"
	ToTellFile    = "memory/to-tell.md"
	DaysDir       = "memory/days"
	NotesDir      = "memory/notes"
)

// Horizon is how far ahead upcoming.md looks, in days.
const Horizon = 400

var sentRE = regexp.MustCompile(` · sent \d{4}-\d\d-\d\d \d\d:\d\d$`)

// Sent says whether a line of reminders.md or to-tell.md was already shown.
func Sent(line string) bool { return sentRE.MatchString(strings.TrimRight(line, " ")) }

// Pending returns the list lines of text not marked sent.
func Pending(text string) []string {
	var out []string
	for _, l := range strings.Split(text, "\n") {
		if strings.HasPrefix(l, "- ") && !Sent(l) {
			out = append(out, l)
		}
	}
	return out
}

// Dated is a line of a note with one of its dates to come.
type Dated struct {
	Day  time.Time
	Line string
}

var (
	isoRE     = regexp.MustCompile(`\b(\d{4})-(\d{2})-(\d{2})\b`)
	yearlyRE  = regexp.MustCompile(`\byearly (\d{2})-(\d{2})\b`)
	monthlyRE = regexp.MustCompile(`\bmonthly (\d{1,2})\b`)
)

// Dates reads the dates to come in her notes, from today to Horizon days ahead: a date
// YYYY-MM-DD, a recurrence "yearly MM-DD" or "monthly DD", on a list line that is not struck
// through (docs/memory.md § 5). Sorted by day, then by note.
func Dates(homeDir string, today time.Time) ([]Dated, error) {
	today = day(today)
	end := today.AddDate(0, 0, Horizon)
	root := filepath.Join(homeDir, NotesDir)
	var out []Dated
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".md") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		name := strings.TrimSuffix(filepath.ToSlash(rel), ".md")
		for _, l := range strings.Split(string(b), "\n") {
			s := strings.TrimSpace(l)
			if !strings.HasPrefix(s, "- ") || strings.Contains(s, "~~") {
				continue
			}
			days := map[time.Time]bool{}
			for _, m := range isoRE.FindAllStringSubmatch(s, -1) {
				y, _ := strconv.Atoi(m[1])
				mo, _ := strconv.Atoi(m[2])
				dd, _ := strconv.Atoi(m[3])
				t := time.Date(y, time.Month(mo), dd, 0, 0, 0, 0, today.Location())
				if t.Month() != time.Month(mo) || t.Day() != dd {
					continue // no such day
				}
				if !t.Before(today) && !t.After(end) {
					days[t] = true
				}
			}
			for _, m := range yearlyRE.FindAllStringSubmatch(s, -1) {
				mo, _ := strconv.Atoi(m[1])
				dd, _ := strconv.Atoi(m[2])
				if t, ok := nextYearly(mo, dd, today); ok {
					days[t] = true
				}
			}
			for _, m := range monthlyRE.FindAllStringSubmatch(s, -1) {
				dd, _ := strconv.Atoi(m[1])
				if t, ok := nextMonthly(dd, today); ok {
					days[t] = true
				}
			}
			text := strings.TrimSpace(strings.TrimPrefix(s, "- "))
			for t := range days {
				out = append(out, Dated{t, fmt.Sprintf("- %s · [[%s]] · %s", t.Format("2006-01-02"), name, text)})
			}
		}
		return nil
	})
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].Day.Equal(out[j].Day) {
			return out[i].Day.Before(out[j].Day)
		}
		return out[i].Line < out[j].Line
	})
	return out, err
}

func day(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

// nextYearly is the next MM-DD from today; 29 February is the 28th in a common year.
func nextYearly(mo, dd int, today time.Time) (time.Time, bool) {
	if mo < 1 || mo > 12 || dd < 1 || dd > 31 {
		return time.Time{}, false
	}
	for _, y := range []int{today.Year(), today.Year() + 1} {
		d := min(dd, daysIn(y, time.Month(mo)))
		if mo == 2 && dd == 29 && d == 28 || d == dd {
			t := time.Date(y, time.Month(mo), d, 0, 0, 0, 0, today.Location())
			if !t.Before(today) {
				return t, true
			}
		}
	}
	return time.Time{}, false
}

// nextMonthly is the next DD from today; a day the month lacks is its last day.
func nextMonthly(dd int, today time.Time) (time.Time, bool) {
	if dd < 1 || dd > 31 {
		return time.Time{}, false
	}
	for k := 0; k < 2; k++ {
		first := time.Date(today.Year(), today.Month()+time.Month(k), 1, 0, 0, 0, 0, today.Location())
		t := first.AddDate(0, 0, min(dd, daysIn(first.Year(), first.Month()))-1)
		if !t.Before(today) {
			return t, true
		}
	}
	return time.Time{}, false
}

func daysIn(y int, m time.Month) int { return time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC).Day() }

// WriteUpcoming regenerates memory/upcoming.md from her notes.
func WriteUpcoming(homeDir string, today time.Time) error {
	dates, err := Dates(homeDir, today)
	if err != nil {
		return err
	}
	var sb strings.Builder
	sb.WriteString("# Upcoming\n\n(Written by the engine from the notes; do not edit by hand.)\n\n")
	for _, d := range dates {
		sb.WriteString(d.Line + "\n")
	}
	path := filepath.Join(homeDir, UpcomingFile)
	if old, err := os.ReadFile(path); err == nil && string(old) == sb.String() {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(sb.String()), 0o600)
}

// View is what the operator has in view at the start of a session: her folder only, each part
// bounded (docs/memory.md § 6). Nothing a reader wrote is in her folder, so nothing of it is here
// (I2, I14); the inbox is not read.
func View(p home.Paths, now time.Time) string {
	var sb strings.Builder
	sb.WriteString("# What you always have in view\n\nFrom your folder, as it is now. For a detail, read the note again rather than rely on this.\n\n")
	section(&sb, "The person (memory/notes/you.md)", file(p.Home, YouFile), 8000)
	section(&sb, "Your map (memory/MAP.md)", file(p.Home, MapFile), 25000)
	var soon []string
	if dates, err := Dates(p.Home, now); err == nil {
		limit := day(now).AddDate(0, 0, 30)
		for _, d := range dates {
			if !d.Day.After(limit) {
				soon = append(soon, d.Line)
			}
		}
	}
	section(&sb, "In the next 30 days (from your notes)", strings.Join(soon, "\n"), 6000)
	section(&sb, "Your missions, and what each returned last (from the registry)", missions(p.Home), 4000)
	section(&sb, "Skills refused: they read the person's data or draft, which you now do yourself (to remove)", refused(p.Home), 2000)
	section(&sb, "The resources the person handed you (settings/resources.json)", resourcesOf(p.Home), 3000)
	section(&sb, "Where you may send without asking (settings/destinations.json): a call classified exit whose every "+
		"destination is here goes at once, and the person is told in one line; any other is a card", destinationsOf(p.Home), 2000)
	section(&sb, "Your questions for them (memory/questions.md)", file(p.Home, QuestionsFile), 4000)
	section(&sb, "Your pending reminders (memory/reminders.md)", strings.Join(Pending(file(p.Home, RemindersFile)), "\n"), 4000)
	section(&sb, "What you plan to tell them (memory/to-tell.md)", strings.Join(Pending(file(p.Home, ToTellFile)), "\n"), 4000)
	section(&sb, "The last few days (memory/days/)", lastDays(p.Home, 3), 9000)
	return sb.String()
}

// About is what the run that writes a brief from the person's own words is given of her clean
// memory: the note about the person and her map, which only clean runs write (#13). Without it,
// "near where I live" names no place.
func About(p home.Paths) string {
	var sb strings.Builder
	section(&sb, "The person (memory/notes/you.md)", file(p.Home, YouFile), 8000)
	section(&sb, "The assistant's map of who and what matters to them (memory/MAP.md)", file(p.Home, MapFile), 12000)
	return sb.String()
}

func section(sb *strings.Builder, title, text string, limit int) {
	text = strings.TrimSpace(text)
	if len(text) > limit {
		text = text[:limit] + "\n[…]"
	}
	if text == "" {
		text = "(empty)"
	}
	fmt.Fprintf(sb, "## %s\n\n%s\n\n", title, text)
}

func file(homeDir, rel string) string {
	b, _ := os.ReadFile(filepath.Join(homeDir, rel))
	return string(b)
}

func lastDays(homeDir string, n int) string {
	names, _ := filepath.Glob(filepath.Join(homeDir, DaysDir, "*.md"))
	sort.Strings(names)
	if len(names) > n {
		names = names[len(names)-n:]
	}
	var parts []string
	for _, f := range names {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		s := strings.TrimSpace(string(b))
		if len(s) > 3000 {
			s = s[:3000] + "\n[…]"
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, "\n\n")
}

// resourcesOf lists her resources and their settings.
func resourcesOf(homeDir string) string {
	rs, err := resources.Load(homeDir)
	if err != nil {
		return "(" + err.Error() + ")"
	}
	var out []string
	for _, name := range rs.Names() {
		r := rs[name]
		if r.Rclone != "" {
			out = append(out, fmt.Sprintf("- %s · a folder of their drive (%s), files deposited in it only: deposit(file, %s)", name, r.Rclone, name))
			continue
		}
		read := "read as outside content"
		if r.Read == resources.ReadYou {
			read = "read as the person's own: a call naming it does not mark you"
		}
		out = append(out, fmt.Sprintf("- %s · on %s · id %s · %s", name, r.Server, r.ID, read))
	}
	return strings.Join(out, "\n")
}

// destinationsOf lists the destinations the person approved.
func destinationsOf(homeDir string) string {
	d, err := destination.Load(homeDir)
	if err != nil {
		return "(" + err.Error() + ")"
	}
	var out []string
	for _, a := range d.Addresses {
		out = append(out, "- "+a)
	}
	for _, x := range d.Domains {
		out = append(out, "- any address at "+x)
	}
	for _, r := range d.Resources {
		out = append(out, "- the resource "+r)
	}
	return strings.Join(out, "\n")
}

// refused lists her skills the engine refuses because they read the person's data.
func refused(homeDir string) string {
	names, err := reader.Refused(homeDir)
	if err != nil {
		return ""
	}
	var out []string
	for _, n := range names {
		out = append(out, "- "+n+" ("+reader.SkillsDir+"/"+n+".md)")
	}
	return strings.Join(out, "\n")
}

// missions lists her skills that have a schedule, with the last values the registry holds.
func missions(homeDir string) string {
	names, _ := filepath.Glob(filepath.Join(homeDir, reader.SkillsDir, "*.md"))
	sort.Strings(names)
	reg := registry.Open(homeDir)
	var out []string
	for _, f := range names {
		name := strings.TrimSuffix(filepath.Base(f), ".md")
		sk, err := reader.LoadSkill(homeDir, name)
		if err != nil {
			continue
		}
		if sk.Schedule == "" {
			continue
		}
		line := fmt.Sprintf("- %s · %s · %s", name, sk.Schedule, sk.Description)
		if e, ok, err := reg.Last(registry.Mission, name); err == nil && ok {
			b, _ := json.Marshal(e.Values)
			line += fmt.Sprintf(" · last: %s %s", e.At.Format("2006-01-02 15:04"), b)
			if len(e.Rejected) > 0 {
				line += " rejected: " + strings.Join(e.Rejected, ", ")
			}
		} else {
			line += " · last: never"
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}
