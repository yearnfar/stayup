package main

import (
	"runtime"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/yearnfar/stayup/internal/power"
)

// StatusEvent is the name of the event emitted whenever the keep-awake state
// changes (started, stopped, timer expired, display preference changed...).
const StatusEvent = "stayup:status"

// Status is a snapshot of the keep-awake session, safe to send to the frontend.
type Status struct {
	Active           bool   `json:"active"`
	Infinite         bool   `json:"infinite"`
	EndsAt           string `json:"endsAt"` // RFC3339, empty when infinite or inactive
	DurationSeconds  int    `json:"durationSeconds"`
	RemainingSeconds int    `json:"remainingSeconds"`
	KeepDisplayAwake bool   `json:"keepDisplayAwake"`
	Platform         string `json:"platform"`
	Error            string `json:"error"`
}

// KeepAwakeService is exposed to the frontend by Wails.
type KeepAwakeService struct {
	mu          sync.Mutex
	keeper      power.Keeper
	active      bool
	infinite    bool
	duration    time.Duration
	endsAt      time.Time
	keepDisplay bool
	timer       *time.Timer
	lastErr     string
}

func NewKeepAwakeService() *KeepAwakeService {
	return &KeepAwakeService{
		keeper:      power.NewKeeper(),
		keepDisplay: true,
	}
}

// ServiceShutdown makes sure the sleep assertion is released when the app exits.
func (s *KeepAwakeService) ServiceShutdown() error {
	s.mu.Lock()
	s.stopLocked()
	s.mu.Unlock()
	return nil
}

// GetStatus returns the current state of the session.
func (s *KeepAwakeService) GetStatus() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.statusLocked()
}

// Start begins a keep-awake session. A duration of 0 minutes means "until
// stopped". When keepDisplay is true the display is kept awake too.
func (s *KeepAwakeService) Start(minutes int, keepDisplay bool) (Status, error) {
	s.mu.Lock()

	// Starting twice simply replaces the previous session.
	s.stopLocked()

	duration := time.Duration(minutes) * time.Minute
	if minutes <= 0 {
		duration = 0
	}

	if err := s.keeper.Start(keepDisplay); err != nil {
		s.lastErr = err.Error()
		status := s.statusLocked()
		s.mu.Unlock()
		s.emit(status)
		return status, err
	}

	now := time.Now()
	s.active = true
	s.infinite = duration == 0
	s.duration = duration
	s.keepDisplay = keepDisplay
	s.lastErr = ""
	if s.infinite {
		s.endsAt = time.Time{}
	} else {
		s.endsAt = now.Add(duration)
		s.timer = time.AfterFunc(duration, s.expire)
	}

	status := s.statusLocked()
	s.mu.Unlock()

	s.emit(status)
	return status, nil
}

// Stop ends the session and releases the sleep assertion.
func (s *KeepAwakeService) Stop() (Status, error) {
	s.mu.Lock()
	err := s.stopLocked()
	status := s.statusLocked()
	s.mu.Unlock()

	s.emit(status)
	return status, err
}

// SetKeepDisplayAwake switches display-sleep prevention on or off. When a
// session is running the underlying assertion is recreated; the remaining
// time is preserved.
func (s *KeepAwakeService) SetKeepDisplayAwake(keepDisplay bool) (Status, error) {
	s.mu.Lock()

	if !s.active || s.keepDisplay == keepDisplay {
		s.keepDisplay = keepDisplay
		status := s.statusLocked()
		s.mu.Unlock()
		s.emit(status)
		return status, nil
	}

	if err := s.keeper.Stop(); err != nil {
		s.lastErr = err.Error()
	}
	if err := s.keeper.Start(keepDisplay); err != nil {
		// Could not recreate the assertion: end the session rather than lie
		// about being active.
		s.stopLocked()
		s.lastErr = err.Error()
		status := s.statusLocked()
		s.mu.Unlock()
		s.emit(status)
		return status, err
	}

	s.keepDisplay = keepDisplay
	status := s.statusLocked()
	s.mu.Unlock()
	s.emit(status)
	return status, nil
}

// expire is invoked by the session timer when the countdown reaches zero.
func (s *KeepAwakeService) expire() {
	s.mu.Lock()
	if !s.active {
		s.mu.Unlock()
		return
	}
	s.stopLocked()
	status := s.statusLocked()
	s.mu.Unlock()
	s.emit(status)
}

// stopLocked releases the assertion and resets session state. Callers must
// hold s.mu.
func (s *KeepAwakeService) stopLocked() error {
	var err error
	if s.active {
		err = s.keeper.Stop()
		if err != nil {
			s.lastErr = err.Error()
		}
	}
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.active = false
	s.infinite = false
	s.duration = 0
	s.endsAt = time.Time{}
	return err
}

// statusLocked builds a Status snapshot. Callers must hold s.mu.
func (s *KeepAwakeService) statusLocked() Status {
	status := Status{
		Active:           s.active,
		Infinite:         s.active && s.infinite,
		DurationSeconds:  int(s.duration / time.Second),
		KeepDisplayAwake: s.keepDisplay,
		Platform:         runtime.GOOS,
		Error:            s.lastErr,
	}

	if s.active {
		if !s.infinite {
			remaining := time.Until(s.endsAt)
			if remaining > 0 {
				status.RemainingSeconds = int((remaining + time.Second - 1) / time.Second)
			}
			status.EndsAt = s.endsAt.Format(time.RFC3339Nano)
		}
	}
	return status
}

// emit publishes a status snapshot to the frontend. It is a no-op before the
// application has finished starting (e.g. in unit tests).
func (s *KeepAwakeService) emit(status Status) {
	app := application.Get()
	if app == nil {
		return
	}
	app.Event.Emit(StatusEvent, status)
}
