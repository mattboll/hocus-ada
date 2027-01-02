package home

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/mattboll/hocus-ada/internal/schedule"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Config is her configuration, config.json in her folder. The person writes it; no run does
// (I10).
type Config struct {
	Name                 string            `json:"name"`
	Language             string            `json:"language"`
	DailyBudgetUSD       float64           `json:"daily_budget_usd"`       // background runs
	ConversationAlertUSD float64           `json:"conversation_alert_usd"` // a warning, never a cut
	Doors                []string          `json:"doors"`                  // the doors set up; the first running one is the main door
	Terminal             []string          `json:"terminal"`               // how to open a terminal, for a notification's button
	Models               map[string]string `json:"models"`                 // run kind → model; empty: Claude Code's default
	Schedule             map[string]string `json:"schedule"`               // dream, watch, imagine → when (internal/schedule); empty: off
	Improve              Improve           `json:"improve"`
}

// Improve is how she looks for ways to improve (architecture § 3.7).
type Improve struct {
	Minutes         int        `json:"minutes"`
	Schedule        [][]string `json:"schedule"`         // [["daily","14d"],["weekly","60d"],["monthly"]]
	EngineProposals string     `json:"engine_proposals"` // keep | issue
}

// Defaults is the configuration of a new folder, and what a missing key takes.
func Defaults() Config {
	return Config{
		DailyBudgetUSD:       2.0,
		ConversationAlertUSD: 3.0,
		Terminal:             []string{"x-terminal-emulator", "-e"},
		Models:               map[string]string{"dream": "opus", "digest": "sonnet"},
		Schedule:             map[string]string{"watch": "*-*-* 07:30", "dream": "*-*-* 03:00"},
		Improve: Improve{
			Minutes:         30,
			Schedule:        [][]string{{"daily", "14d"}, {"weekly", "60d"}, {"monthly"}},
			EngineProposals: "keep",
		},
	}
}

// ReadConfig reads config.json in dir over the defaults: a missing file gives the defaults, a
// missing key its default, a map key not given its default; a browser whose command is given is
// taken as given. A broken file is an error, not a
// silent fallback.
func ReadConfig(dir string) (Config, error) {
	c := Defaults()
	b, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return Defaults(), fmt.Errorf("config.json: %w", err)
	}
	return c, c.Validate()
}

var (
	serverName  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	doorName    = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,30}$`)
	browserTool = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
)

func uses(args []string, placeholder string) bool {
	return slices.ContainsFunc(args, func(a string) bool { return strings.Contains(a, placeholder) })
}

// Validate checks the values a typo could make dangerous or meaningless.
func (c Config) Validate() error {
	if c.DailyBudgetUSD < 0 || c.ConversationAlertUSD < 0 {
		return errors.New("config.json: budgets cannot be negative")
	}
	for _, d := range c.Doors {
		if !doorName.MatchString(d) {
			return fmt.Errorf("config.json: %q is not a door's name", d)
		}
	}
	if c.Improve.Minutes <= 0 {
		return errors.New("config.json: improve.minutes must be positive")
	}
	if _, err := schedule.ParseSteps(c.Improve.Schedule); err != nil {
		return fmt.Errorf("config.json: improve.schedule: %w", err)
	}
	switch c.Improve.EngineProposals {
	case "keep", "issue":
	default:
		return fmt.Errorf("config.json: improve.engine_proposals is %q, not keep or issue", c.Improve.EngineProposals)
	}
	for kind, expr := range c.Schedule {
		switch kind {
		case "dream", "watch", "imagine":
		default:
			return fmt.Errorf("config.json: schedule: %q is not dream, watch or imagine", kind)
		}
		if expr == "" {
			continue // off
		}
		if _, err := schedule.Parse(expr); err != nil {
			return fmt.Errorf("config.json: schedule.%s: %w", kind, err)
		}
	}
	return nil
}

// Lang is the language she speaks when the person has not written yet: the configuration's,
// or the environment's, or English.
func (c Config) Lang() string {
	if c.Language != "" {
		return strings.ToLower(c.Language)
	}
	if l := os.Getenv("LANG"); len(l) >= 2 && l != "C" && l != "POSIX" {
		return strings.ToLower(l[:2])
	}
	return "en"
}

// Model is the model of a run kind, or "" for Claude Code's default.
func (c Config) Model(kind string) string { return c.Models[kind] }

// NotRead are the keys of config.json an older engine read and this one does not: they are
// ignored, never an error (docs/architecture.md § 8).
var NotRead = []string{"browser", "desktop", "files"}

// Ignored lists the keys of config.json in dir that are no longer read.
func Ignored(dir string) []string {
	b, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		return nil
	}
	var keys map[string]json.RawMessage
	if json.Unmarshal(b, &keys) != nil {
		return nil
	}
	var out []string
	for _, k := range NotRead {
		if _, ok := keys[k]; ok {
			out = append(out, k)
		}
	}
	return out
}
