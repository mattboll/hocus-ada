package run

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// AnnounceTimeout bounds how long Claude Code may take to announce its tools.
const AnnounceTimeout = time.Minute

// Announced returns the tools Claude Code announces when it starts with the person's account and
// the servers it loads by itself (the account's connectors among them): the names of its init
// event. It is stopped as soon as it has said them, before the model answers, with no tool
// allowed. The engine cannot ask a connector itself; this is how it learns their tools
// (docs/architecture.md § 8). It names only the connectors connected by the time Claude Code is
// ready: one may be missing from one start to the next (checked by TestRealAnnounced).
func (r *Runner) Announced(ctx context.Context) ([]string, error) {
	claude, err := r.claude(ctx)
	if err != nil {
		return nil, err
	}
	if err := Prepare(r.Paths); err != nil {
		return nil, err
	}
	settings, err := Build(r.Paths, SettingsSpec{Role: Operator})
	if err != nil {
		return nil, err
	}
	env, err := r.env(Spec{Role: Operator, Connectors: true}) // waits for the connectors
	if err != nil {
		return nil, err
	}
	tmp, err := r.files(settings, Operator)
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	ctx, cancel := context.WithTimeout(ctx, AnnounceTimeout)
	defer cancel()
	// No --strict-mcp-config: what Claude Code loads by itself is what is asked.
	cmd := exec.CommandContext(ctx, claude, "-p",
		"--settings", filepath.Join(tmp, "settings.json"),
		"--setting-sources", "",
		"--permission-mode", "default",
		"--max-turns", "1",
		"--output-format", "stream-json", "--verbose",
		"--no-session-persistence",
		"--tools", "")
	cmd.Dir = r.Paths.Home
	cmd.Env = env
	cmd.Stdin = strings.NewReader(".")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	cmd.WaitDelay = 2 * time.Second
	inGroup(cmd)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	defer func() {
		killGroup(cmd)
		cmd.Wait()
	}()
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for sc.Scan() {
		var e struct {
			Type    string   `json:"type"`
			Subtype string   `json:"subtype"`
			Tools   []string `json:"tools"`
		}
		if json.Unmarshal(sc.Bytes(), &e) == nil && e.Type == "system" && e.Subtype == "init" {
			return e.Tools, nil
		}
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, fmt.Errorf("%w: Claude Code announced no tools in %s", ErrTimeout, AnnounceTimeout)
	}
	return nil, errors.New("Claude Code stopped without announcing its tools")
}
