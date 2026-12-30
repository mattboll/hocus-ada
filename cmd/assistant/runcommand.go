package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/mattboll/hocus-ada/internal/access"
	named "github.com/mattboll/hocus-ada/internal/command"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/journal"
	"github.com/mattboll/hocus-ada/internal/thread"
)

// runCommand runs one of the person's named commands for her run in th (#24): exactly as they
// named it, each argument checked by its kind, with their rights. Each run is a line of the
// outside journal, before and after, so that what she ran is never lost.
func runCommand(ctx context.Context, p home.Paths, c home.Config, th thread.Thread, name string, args map[string]string) (string, error) {
	cs, err := named.Load(p.Home)
	if err != nil {
		return "", err
	}
	cmd, ok := cs[name]
	if !ok {
		return "", fmt.Errorf("the person has no command %q: when they ask for it, propose it (kind: command)", name)
	}
	given, _, err := access.Of(p, c)
	if err != nil {
		return "", err
	}
	argv, err := cmd.Argv(args, p.Home, access.Paths(given))
	if err != nil {
		return "", fmt.Errorf("the engine runs nothing: %w", err)
	}
	if _, err := cmd.Program(); err != nil {
		return "", err
	}
	what := name
	if len(args) > 0 {
		var b bytes.Buffer
		raw, _ := json.Marshal(args)
		json.Compact(&b, raw)
		what += " " + b.String()
	}
	o := journal.OpenOutside(p)
	if err := errors.Join(o.Append(time.Now(), "command · "+th.Name, what), o.Commit("a command")); err != nil {
		return "", errors.New("the engine could not write the outside journal: nothing ran")
	}
	res, err := named.Run(ctx, cmd, argv, named.Env())
	if err != nil {
		return "", err
	}
	o.Append(time.Now(), "command · "+th.Name, fmt.Sprintf("%s: exit %d", name, res.Exit))
	o.Commit("a command's end")
	out := map[string]any{"exit": res.Exit, "output": res.Output}
	if res.Cut {
		out["cut"] = true
	}
	if res.TimedOut {
		out["timed_out"] = "stopped after " + named.Timeout.String()
	}
	if cmd.Network {
		out["outside"] = "it reached the network: what it printed is outside content"
	}
	b, _ := json.Marshal(out)
	return string(b), nil
}
