package run

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"github.com/mattboll/hocus-ada/internal/home"
)

// Detach starts the engine with args in its own session, so that it outlives whoever started it;
// what it writes goes to runs.log, in the engine's state.
func Detach(p home.Paths, args ...string) error {
	if err := os.MkdirAll(p.State, 0o700); err != nil {
		return err
	}
	log, err := os.OpenFile(filepath.Join(p.State, "runs.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer log.Close()
	cmd := exec.Command(p.Engine, args...)
	cmd.Stdout, cmd.Stderr = log, log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
