//go:build linux

package power

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"
)

// keeper uses `systemd-inhibit`, which asks systemd (and through it logind)
// to block idle and sleep transitions for the lifetime of the child process.
type keeper struct {
	mu  sync.Mutex
	cmd *exec.Cmd
}

func NewKeeper() Keeper { return &keeper{} }

func (k *keeper) Start(keepDisplay bool) error {
	k.mu.Lock()
	defer k.mu.Unlock()

	if k.cmd != nil {
		return nil
	}
	if _, err := exec.LookPath("systemd-inhibit"); err != nil {
		return errors.New("systemd-inhibit was not found; this feature needs systemd")
	}

	// NOTE: the display is managed by the desktop environment on Linux, so
	// systemd-inhibit can only block idle/sleep transitions.
	cmd := exec.Command(
		"systemd-inhibit",
		"--what=idle:sleep",
		"--who=StayUp",
		"--why=Keeping the computer awake",
		"--mode=block",
		"sleep", "infinity",
	)
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("could not start systemd-inhibit: %w", err)
	}
	k.cmd = cmd

	go func(c *exec.Cmd) { _ = c.Wait() }(cmd)
	return nil
}

func (k *keeper) Stop() error {
	k.mu.Lock()
	defer k.mu.Unlock()

	if k.cmd == nil {
		return nil
	}
	err := k.cmd.Process.Kill()
	k.cmd = nil
	if err != nil && !errors.Is(err, os.ErrProcessDone) {
		return err
	}
	return nil
}
