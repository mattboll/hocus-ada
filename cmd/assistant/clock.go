package main

import (
	"cmp"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mattboll/hocus-ada/internal/agent"
	"github.com/mattboll/hocus-ada/internal/clock"
	"github.com/mattboll/hocus-ada/internal/designate"
	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/dream"
	"github.com/mattboll/hocus-ada/internal/event"
	"github.com/mattboll/hocus-ada/internal/form"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/improve"
	"github.com/mattboll/hocus-ada/internal/mission"
	"github.com/mattboll/hocus-ada/internal/reader"
	"github.com/mattboll/hocus-ada/internal/registry"
	"github.com/mattboll/hocus-ada/internal/routine"
	"github.com/mattboll/hocus-ada/internal/say"
	"github.com/mattboll/hocus-ada/internal/thread"
	"github.com/mattboll/hocus-ada/internal/turn"
)

func cmdClock(args []string, out, errOut io.Writer) int {
	if len(args) > 0 && args[0] == "install" {
		fs := flag.NewFlagSet("clock install", flag.ContinueOnError)
		fs.SetOutput(errOut)
		replace := fs.Bool("replace", false, "replace a unit that runs another engine or folder")
		if fs.Parse(args[1:]) != nil || fs.NArg() > 1 {
			fmt.Fprintln(errOut, "usage: assistant clock install [--replace] [folder]")
			return 2
		}
		p, _, err := open(fs.Arg(0))
		if err == nil {
			err = installClock(p, *replace)
		}
		if err != nil {
			fmt.Fprintln(errOut, "assistant clock install:", err)
			return 1
		}
		fmt.Fprintln(out, "The clock is running: systemctl --user status assistant-clock.timer")
		return 0
	}
	if len(args) > 1 {
		fmt.Fprintln(errOut, "usage: assistant clock [folder] | assistant clock install [--replace] [folder]")
		return 2
	}
	p, c, err := open(argOr(args, 0))
	if err == nil {
		err = clock.New(p, c).Tick()
	}
	if err != nil {
		fmt.Fprintln(errOut, "assistant clock:", err)
		return 1
	}
	return 0
}

// cmdRun runs one background run; the clock starts it: assistant run <kind> [name] [folder].
func cmdRun(args []string, out, errOut io.Writer) int {
	usage := "usage: assistant run dream|digest|watch|imagine|improve [folder] | assistant run routine|mission|designate|events|agent <name> [folder]"
	if len(args) == 0 {
		fmt.Fprintln(errOut, usage)
		return 2
	}
	if args[0] == agent.Kind {
		// An agent, which the operator or the person's answer started.
		if len(args) < 2 || len(args) > 3 || !door.ValidAgent(args[1]) {
			fmt.Fprintln(errOut, usage)
			return 2
		}
		p, c, err := open(argOr(args, 2))
		if err == nil {
			a := agent.New(p, c, func(cmd door.Command) { door.OpenOutbox(p.State).Put(cmd) })
			a.Lock = func() (func(), error) { return turn.Lock(p, true) }
			err = a.Run(context.Background(), args[1])
		}
		if err != nil {
			fmt.Fprintf(errOut, "assistant run agent %s: %v\n", args[1], err)
			return 1
		}
		return 0
	}
	kind, rest, name := args[0], args[1:], ""
	if kind == clock.Routine || kind == clock.Mission || kind == clock.Designate || kind == clock.Events {
		if len(rest) == 0 {
			fmt.Fprintln(errOut, usage)
			return 2
		}
		name, rest = rest[0], rest[1:]
	}
	if len(rest) > 1 {
		fmt.Fprintln(errOut, usage)
		return 2
	}
	p, c, err := open(argOr(rest, 0))
	if err == nil {
		k := clock.New(p, c)
		k.Log = errOut
		err = k.Run(context.Background(), kind, name, backgroundRuns(p, c))
	}
	if err != nil {
		fmt.Fprintf(errOut, "assistant run %s: %v\n", kind, err)
		return 1
	}
	return 0
}

// backgroundRuns are the runs the clock starts, by kind.
func backgroundRuns(p home.Paths, c home.Config) map[string]clock.RunFunc {
	d := dream.New(p, c)
	own := ownTurns{p: p, c: c}
	return map[string]clock.RunFunc{
		clock.Dream:   func(ctx context.Context, _ string) (clock.Report, error) { return d.Dream(ctx) },
		clock.Digest:  func(ctx context.Context, _ string) (clock.Report, error) { return d.Digest(ctx) },
		clock.Watch:   own.watch,
		clock.Imagine: own.imagine,
		clock.Mission: own.mission,
		clock.Routine: own.routine,
		clock.Improve: improving(p, c).Run,
		clock.Events: func(ctx context.Context, name string) (clock.Report, error) {
			post := func(cmd door.Command) { door.OpenOutbox(p.State).Put(cmd) }
			w := &event.Watch{Paths: p, Config: c, Post: post, Start: func(name, instruction string) (string, error) {
				a := agent.New(p, c, post)
				a.Lock = func() (func(), error) { return turn.Lock(p, true) }
				threads, err := thread.List(p.Home, say.Say(c.Lang(), "general"))
				if err != nil {
					return "", err
				}
				rec, err := a.Start(thread.Find(threads, door.General), name, instruction)
				return rec.ID, err
			}}
			started, err := w.Run(ctx, name)
			// A read that starts nothing writes nothing: the clock reads every few minutes.
			if started == 0 {
				return clock.Report{State: "nothing to do", Quiet: true}, err
			}
			return clock.Report{Line: fmt.Sprintf("%d agent(s) started by an event.", started)}, err
		},
		clock.Designate: func(ctx context.Context, name string) (clock.Report, error) {
			t := turn.New(p, c, func(cmd door.Command) { door.OpenOutbox(p.State).Put(cmd) })
			r := &designate.Runs{Home: p.Home, Registry: registry.Open(p.Home), Hand: t.Designated}
			handed, dropped, err := r.Run(ctx, name)
			// A run that hands nothing writes nothing: the clock looks every few minutes. What was dropped is
			// said with what was handed.
			if handed == 0 {
				return clock.Report{State: "nothing to do", Quiet: true}, err
			}
			return clock.Report{Line: fmt.Sprintf("%d item(s) handed to her, %d identifier(s) dropped.", handed, dropped)}, err
		},
	}
}

func argOr(args []string, i int) string {
	if i < len(args) {
		return args[i]
	}
	return ""
}

func installClock(p home.Paths, replace bool) error {
	service := fmt.Sprintf("[Unit]\nDescription=The assistant's clock\n\n[Service]\nType=oneshot\n"+
		"# The runs it starts outlive the tick.\nKillMode=process\nEnvironment=PATH=%s\nExecStart=%s clock %s\n",
		unitPath(p), systemdQuote(p.Engine), systemdQuote(p.Home))
	timer := "[Unit]\nDescription=The assistant's clock, every minute\n\n[Timer]\nOnCalendar=*-*-* *:*:00\n" +
		"Persistent=true\nAccuracySec=1s\n\n[Install]\nWantedBy=timers.target\n"
	if err := writeUnit("assistant-clock.service", service, replace); err != nil {
		return err
	}
	if err := writeUnit("assistant-clock.timer", timer, true); err != nil {
		return err
	}
	for _, a := range [][]string{{"daemon-reload"}, {"enable", "--now", "assistant-clock.timer"}} {
		if err := systemctl(a...); err != nil {
			return fmt.Errorf("systemctl --user %s: %w", strings.Join(a, " "), err)
		}
	}
	return nil
}

func unitsDir() string {
	conf := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(conf) {
		h, _ := os.UserHomeDir()
		conf = filepath.Join(h, ".config")
	}
	return filepath.Join(conf, "systemd", "user")
}

func unitPath(p home.Paths) string {
	path := []string{}
	// Claude Code, and npx for her browser's default server (and the node beside it).
	for _, prog := range []string{"claude", "npx"} {
		if found, err := exec.LookPath(prog); err == nil && !slices.Contains(path, filepath.Dir(found)) {
			path = append(path, filepath.Dir(found))
		}
	}
	path = append(path, filepath.Dir(p.Engine), "/usr/local/bin", "/usr/bin", "/bin")
	return strings.Join(path, ":")
}

// checkUnit refuses to overwrite a service unit that already runs another executable or another
// folder: it is someone else's assistant, replaced only when asked.
func checkUnit(name, content string, replace bool) error {
	path := filepath.Join(unitsDir(), name)
	old, err := os.ReadFile(path)
	if err != nil || replace || !strings.HasSuffix(name, ".service") || execStart(string(old)) == execStart(content) {
		return nil
	}
	return fmt.Errorf("%s runs something else (%s): leaving it alone; --replace to replace it", path, execStart(string(old)))
}

// writeUnit writes a systemd unit, after checkUnit.
func writeUnit(name, content string, replace bool) error {
	if err := checkUnit(name, content, replace); err != nil {
		return err
	}
	if err := os.MkdirAll(unitsDir(), 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(unitsDir(), name), []byte(content), 0o600)
}

func execStart(unit string) string {
	for _, l := range strings.Split(unit, "\n") {
		if v, ok := strings.CutPrefix(l, "ExecStart="); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// improving reads the code of the engine that runs it.
func improving(p home.Paths, c home.Config) *improve.Runs {
	r := improve.New(p, c)
	r.Version = version
	return r
}

// ownTurns are the turns she starts herself on the clock (docs/architecture.md § 3, § 5.2): a
// routine, the watch, imagining, a mission from before routines.
type ownTurns struct {
	p home.Paths
	c home.Config
}

func (o ownTurns) run(ctx context.Context, threadName, why, text string) (clock.Report, error) {
	t := turn.New(o.p, o.c, func(cmd door.Command) { door.OpenOutbox(o.p.State).Put(cmd) })
	cost, err := t.Own(ctx, threadName, why, text)
	return clock.Report{Cost: cost}, err
}

func (o ownTurns) routine(ctx context.Context, name string) (clock.Report, error) {
	rs, err := routine.Load(o.p.Home)
	if err != nil {
		return clock.Report{}, err
	}
	r, ok := rs[name]
	if !ok {
		return clock.Report{}, fmt.Errorf("no routine %q in %s", name, routine.File)
	}
	return o.run(ctx, cmp.Or(r.Thread, door.General), fmt.Sprintf("your routine %q is due (%s)", name, r.Schedule), r.Text)
}

// WatchText is what the morning watch asks of her.
const WatchText = "The morning watch. Look at what is coming and what matters today for the person: your view, " +
	"your notes, your journal of the last days, and what you can check yourself (their mail, their calendar) when " +
	"it helps. Tell them, in one short message, only what they would want to know today, with what you prepared " +
	"for it. Do not tell again what you told them the last days. Most days, nothing."

func (o ownTurns) watch(ctx context.Context, _ string) (clock.Report, error) {
	return o.run(ctx, door.General, "the morning watch is due", WatchText)
}

func (o ownTurns) imagine(ctx context.Context, _ string) (clock.Report, error) {
	topics, err := form.Lists{Home: o.p.Home}.Items(mission.TopicsList)
	if err != nil {
		return clock.Report{}, err
	}
	if len(topics) == 0 {
		return clock.Report{State: "nothing to do", Line: "No topic yet."}, nil
	}
	return o.run(ctx, door.General, "imagining is due", "Ideas on the person's topics:\n- "+strings.Join(topics, "\n- ")+
		"\n\nLook on the web for what is new on them, and give them a few ideas worth their time, each with its source. Nothing if nothing is worth it.")
}

// mission runs a skill with a schedule, from before routines, as a routine: its brief is its text.
func (o ownTurns) mission(ctx context.Context, name string) (clock.Report, error) {
	sk, err := reader.LoadSkill(o.p.Home, name)
	if err != nil {
		return clock.Report{}, err
	}
	if sk.Schedule == "" {
		return clock.Report{}, fmt.Errorf("the skill %s has no schedule: it is not a mission", name)
	}
	text := strings.TrimSpace(sk.Brief)
	if text == "" {
		text = sk.Description
	}
	return o.run(ctx, cmp.Or(sk.Thread, door.General), fmt.Sprintf("your mission %q is due (%s)", name, sk.Schedule), text)
}
