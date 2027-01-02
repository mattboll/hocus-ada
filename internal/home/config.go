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
	Browser              Browser           `json:"browser"`
	Desktop              Desktop           `json:"desktop"`
	Files                []string          `json:"files"` // folders she may read, never write: absolute or ~/…
}

// Desktop is the MCP server of mcp.json that drives the person's desktop, in her run
// (architecture § 3.10), and the tools she calls herself, without a card (#25): the denied ones
// are refused by name, even listed; another tool of the server is decided by its class. No
// server: no desktop.
type Desktop struct {
	Server string   `json:"server"`
	Tools  []string `json:"tools"`
	Deny   []string `json:"deny"`
}

// Set says whether a desktop server is set.
func (d Desktop) Set() bool { return d.Server != "" }

// Allows says whether she calls the desktop server's tool herself, without a card (#25).
func (d Desktop) Allows(tool string) bool {
	return d.Set() && slices.Contains(d.Tools, tool) && !slices.Contains(d.Deny, tool)
}

// Browser is the MCP server that drives her browser, for a mission (architecture § 3.8). The
// engine fills {profile}, {downloads}, {proxy} and {url}; only the listed tools are allowed, and
// the denied ones are refused by name too. A guarantee is given up only by naming it in Without.
type Browser struct {
	Command   []string `json:"command"`
	Login     []string `json:"login"`
	Tools     []string `json:"tools"`
	Deny      []string `json:"deny"`      // refused by name, unless Tools lists them
	Without   []string `json:"without"`   // the guarantees given up: proxy, profile
	Downloads string   `json:"downloads"` // where a command without {downloads} saves files: absolute or ~/…
}

// The guarantees a browser may give up (architecture § 3.8).
const (
	WithoutProxy   = "proxy"   // the engine's proxy, which holds the mission's hosts
	WithoutProfile = "profile" // her own profile, separate from the person's
)

// Gives tells whether the browser gives up the guarantee g.
func (b Browser) Gives(g string) bool { return slices.Contains(b.Without, g) }

// SavesDownloads tells whether the engine can take what the browser downloads: in the run's
// folder ({downloads}) or in the folder Downloads names.
func (b Browser) SavesDownloads() bool {
	return uses(b.Command, "{downloads}") || b.DownloadsDir() != ""
}

// DownloadsDir is the folder Downloads names, ~ expanded; "" when it names none.
func (b Browser) DownloadsDir() string {
	d := b.Downloads
	if rest, ok := strings.CutPrefix(d, "~/"); ok {
		h, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		d = filepath.Join(h, rest)
	}
	if d == "" || !filepath.IsAbs(d) {
		return ""
	}
	return filepath.Clean(d)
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
		Models:               map[string]string{"dream": "opus", "digest": "sonnet", "brief": "sonnet"},
		Schedule:             map[string]string{"watch": "*-*-* 07:30", "dream": "*-*-* 03:00"},
		Browser: Browser{
			Command: []string{"npx", "@playwright/mcp@latest", "--browser", "chromium", "--user-data-dir", "{profile}",
				"--output-dir", "{downloads}", "--proxy-server", "{proxy}", "--headless"},
			Login: []string{"npx", "playwright", "open", "--browser", "chromium", "--user-data-dir", "{profile}", "{url}"},
			Tools: []string{"browser_navigate", "browser_snapshot", "browser_click", "browser_type", "browser_fill_form",
				"browser_select_option", "browser_press_key", "browser_wait_for", "browser_navigate_back",
				"browser_take_screenshot", "browser_tabs", "browser_handle_dialog", "browser_close"},
			// Script in the page or the server, the console, the network, files and storage.
			Deny: []string{"browser_evaluate", "browser_run_code_unsafe", "browser_console_messages",
				"browser_network_requests", "browser_network_request", "browser_file_upload", "browser_route",
				"browser_storage_state", "browser_set_storage_state"},
		},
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
	// A browser of your own (a command given) is taken whole: the default's other keys (its login,
	// its tools, its denied tools) are for the default's server, not for yours.
	var raw struct {
		Browser json.RawMessage `json:"browser"`
	}
	json.Unmarshal(b, &raw)
	var keys map[string]json.RawMessage
	if json.Unmarshal(raw.Browser, &keys) == nil && keys["command"] != nil {
		c.Browser = Browser{}
		json.Unmarshal(raw.Browser, &c.Browser)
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

// validate checks that the engine can hold the hosts (the command goes through {proxy}) and keep
// her profile apart (command and login use {profile}), unless Without gives that up by name, and
// that the tools are names.
func (b Browser) validate() error {
	for _, w := range b.Without {
		if w != WithoutProxy && w != WithoutProfile {
			return fmt.Errorf("without: %q is not a guarantee to give up (proxy, profile)", w)
		}
	}
	if len(b.Command) == 0 {
		return errors.New("command is needed")
	}
	switch proxy := uses(b.Command, "{proxy}"); {
	case !b.Gives(WithoutProxy) && !proxy:
		return errors.New(`the command must go through {proxy}: the engine holds the mission's hosts there (or say "without": ["proxy"])`)
	case b.Gives(WithoutProxy) && proxy:
		return errors.New(`the command uses {proxy} but "without" gives it up`)
	}
	if b.Gives(WithoutProfile) {
		if uses(b.Command, "{profile}") || uses(b.Login, "{profile}") {
			return errors.New(`command or login uses {profile} but "without" gives it up`)
		}
	} else {
		if len(b.Login) == 0 {
			return errors.New("login is needed, to log in to a site in her profile")
		}
		if !uses(b.Command, "{profile}") || !uses(b.Login, "{profile}") {
			return errors.New(`command and login must use {profile}, her browser's profile (or say "without": ["profile"])`)
		}
	}
	if b.Downloads != "" {
		if uses(b.Command, "{downloads}") {
			return errors.New("downloads names a folder but the command uses {downloads}: one or the other")
		}
		if b.DownloadsDir() == "" {
			return fmt.Errorf("downloads: %q is not an absolute folder or ~/…", b.Downloads)
		}
	}
	if len(b.Tools) == 0 {
		return errors.New("which tools may a reader use?")
	}
	for _, t := range append(slices.Clone(b.Tools), b.Deny...) {
		if !browserTool.MatchString(t) {
			return fmt.Errorf("%q is not a tool's name", t)
		}
	}
	return nil
}

// validate checks that the server and the tools are names, and that a server comes with its tools.
func (d Desktop) validate() error {
	if !d.Set() {
		if len(d.Tools) > 0 || len(d.Deny) > 0 {
			return errors.New("tools without a server: which server of mcp.json drives the desktop?")
		}
		return nil
	}
	if !serverName.MatchString(d.Server) {
		return fmt.Errorf("%q is not a server's name in mcp.json", d.Server)
	}
	if len(d.Tools) == 0 {
		return errors.New("which of the desktop's tools does she call herself?")
	}
	for _, t := range append(slices.Clone(d.Tools), d.Deny...) {
		if !browserTool.MatchString(t) {
			return fmt.Errorf("%q is not a tool's name", t)
		}
	}
	return nil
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
	if err := c.Browser.validate(); err != nil {
		return fmt.Errorf("config.json: browser: %w", err)
	}
	if err := c.Desktop.validate(); err != nil {
		return fmt.Errorf("config.json: desktop: %w", err)
	}
	for _, f := range c.Files {
		if _, err := folder(f, "/home"); err != nil {
			return fmt.Errorf("config.json: %w", err)
		}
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
