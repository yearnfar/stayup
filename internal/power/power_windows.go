//go:build windows

package power

import (
	"fmt"
	"runtime"
	"sync"
	"syscall"
)

const (
	esContinuous      = 0x80000000
	esSystemRequired  = 0x00000001
	esDisplayRequired = 0x00000002
)

var (
	kernel32                    = syscall.NewLazyDLL("kernel32.dll")
	procSetThreadExecutionState = kernel32.NewProc("SetThreadExecutionState")
)

// keeper calls SetThreadExecutionState from a dedicated OS thread. The
// assertion is tied to that thread, so the goroutine locks itself to a thread
// and stays alive (with ES_CONTINUOUS) until Stop is called.
type keeper struct {
	mu   sync.Mutex
	stop chan struct{}
	done chan struct{}
}

func NewKeeper() Keeper { return &keeper{} }

func setThreadExecutionState(flags uint32) error {
	r1, _, err := procSetThreadExecutionState.Call(uintptr(flags))
	if r1 == 0 {
		return fmt.Errorf("SetThreadExecutionState failed: %w", err)
	}
	return nil
}

func (k *keeper) Start(keepDisplay bool) error {
	k.mu.Lock()
	defer k.mu.Unlock()

	if k.stop != nil {
		return nil
	}

	flags := uint32(esContinuous | esSystemRequired)
	if keepDisplay {
		flags |= esDisplayRequired
	}

	stop := make(chan struct{})
	done := make(chan struct{})
	ready := make(chan error, 1)

	go func() {
		// The power assertion is per-thread: pin this goroutine so the thread
		// stays alive for the whole session.
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(done)

		if err := setThreadExecutionState(flags); err != nil {
			ready <- err
			return
		}
		ready <- nil

		<-stop
		_ = setThreadExecutionState(esContinuous)
	}()

	if err := <-ready; err != nil {
		return err
	}
	k.stop = stop
	k.done = done
	return nil
}

func (k *keeper) Stop() error {
	k.mu.Lock()
	if k.stop == nil {
		k.mu.Unlock()
		return nil
	}
	stop, done := k.stop, k.done
	k.stop, k.done = nil, nil
	k.mu.Unlock()

	close(stop)
	<-done
	return nil
}
