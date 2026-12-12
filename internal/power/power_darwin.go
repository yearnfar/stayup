//go:build darwin

package power

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"sync"
)

// keeper wraps `caffeinate`, which ships with every macOS install.
//
// `caffeinate -i` prevents the system from idle sleep, `-d` keeps the display
// awake, and `-w <pid>` makes the helper exit on its own if StayUp ever dies
// without cleaning up.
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

	args := []string{"-i", "-w", strconv.Itoa(os.Getpid())}
	if keepDisplay {
		args = append(args, "-d")
	}

	cmd := exec.Command("caffeinate", args...)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("could not start caffeinate: %w", err)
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
	return err
}
