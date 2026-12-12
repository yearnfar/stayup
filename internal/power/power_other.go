//go:build !darwin && !windows && !linux

package power

import (
	"fmt"
	"runtime"
)

type keeper struct{}

func NewKeeper() Keeper { return &keeper{} }

func (k *keeper) Start(keepDisplay bool) error {
	return fmt.Errorf("keeping the computer awake is not supported on %s yet", runtime.GOOS)
}

func (k *keeper) Stop() error { return nil }
