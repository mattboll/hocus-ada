package routine

import (
	"bufio"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/schedule"
)

// MissionsDir is where an older engine kept her missions: skills with a schedule, in her memory.
// They still run, as routines (docs/architecture.md § 8).
const MissionsDir = "memory/skills"

// Missions are the skills of an older engine that have a schedule, read as routines: the brief, or
// the description, is the text. A skill without a schedule, or that cannot be read, is left out.
func Missions(home string) Routines {
	out := Routines{}
	names, _ := filepath.Glob(filepath.Join(home, MissionsDir, "*.md"))
	sort.Strings(names)
	for _, f := range names {
		name := strings.TrimSuffix(filepath.Base(f), ".md")
		if !nameRE.MatchString(name) {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		if r, ok := parseMission(string(b)); ok {
			out[name] = r
		}
	}
	return out
}

// parseMission reads the keys a mission needs from a skill: description, schedule, thread, brief
// (its text inline, or on the indented lines below it).
func parseMission(text string) (Routine, bool) {
	var r Routine
	var description string
	var brief []string
	key := ""
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		raw := sc.Text()
		if raw == "" || raw[0] == ' ' || raw[0] == '\t' {
			if key == "brief" {
				brief = append(brief, strings.TrimSpace(raw))
			}
			continue
		}
		k, v, ok := strings.Cut(raw, ":")
		if !ok {
			key = ""
			continue
		}
		key, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch key {
		case "description":
			description = v
		case "schedule":
			r.Schedule = v
		case "thread":
			r.Thread = v
		case "brief":
			if v != "" {
				brief = append(brief, v)
			}
		}
	}
	r.Text = strings.TrimSpace(strings.Join(brief, "\n"))
	if r.Text == "" {
		r.Text = description
	}
	if _, err := schedule.Parse(r.Schedule); err != nil || r.Text == "" || (r.Thread != "" && !door.ValidThread(r.Thread)) {
		return Routine{}, false
	}
	return r, true
}
