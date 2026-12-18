package stayup

import (
	"fmt"
	"runtime"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/yearnfar/stayup/internal/codexwatch"
	"github.com/yearnfar/stayup/internal/power"
)

// StatusEvent is the name of the event emitted whenever the keep-awake state
// changes (started, stopped, timer expired, display preference changed...).
const StatusEvent = "stayup:status"

// Session modes reported in Status.Mode.
const (
	modeTimer = "timer"
	modeCodex = "codex"
)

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
	// Mode is "timer" for duration-based sessions, "codex" while StayUp
	// follows Codex rollout logs, and "" when nothing is running.
	Mode string `json:"mode"`
	// Watching is true while the Codex watcher is armed, even if the sleep
	// assertion is currently released because Codex is idle.
	Watching bool `json:"watching"`
	// CodexBusy is true while a Codex turn is running.
	CodexBusy bool `json:"codexBusy"`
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

	// Codex watch mode.
	mode       string
	watch      *codexwatch.Watcher
	codexBusy  bool
	idleTimer  *time.Timer // releases the lock after a turn ends
	limitTimer *time.Timer // safety cap for a single busy stretch

	// Test seams; zero values select the production defaults.
	sessionsDir string
	watchPoll   time.Duration
	watchGrace  time.Duration
	watchLimit  time.Duration
}

const (
	defaultWatchGrace = 30 * time.Second
	defaultWatchLimit = 8 * time.Hour
)

func NewKeepAwakeService() *KeepAwakeService {
	return &KeepAwakeService{
		keeper:      power.NewKeeper(),
		keepDisplay: true,
		watchGrace:  defaultWatchGrace,
		watchLimit:  defaultWatchLimit,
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
	s.mode = modeTimer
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

// StartCodexWatch follows Codex instead of a clock. StayUp tracks every
// recently written rollout log under the Codex sessions directory and keeps
// the machine awake while any turn is running. When the turn finishes the
// sleep assertion is released after a short grace period, while the watcher
// stays armed so the next turn re-acquires it. Codex keeps running while
// idle, which is why the log is the only reliable "busy" signal.
func (s *KeepAwakeService) StartCodexWatch(keepDisplay bool) (Status, error) {
	s.mu.Lock()
	s.stopLocked()

	root := s.sessionsDir
	if root == "" {
		root = codexwatch.DefaultRoot()
	}
	var watcher *codexwatch.Watcher
	watcher = codexwatch.New(root, s.watchPoll, func(event codexwatch.Event) {
		s.onCodexEvent(watcher, event)
	})

	s.mode = modeCodex
	s.watch = watcher
	s.keepDisplay = keepDisplay
	s.lastErr = ""
	initial := watcher.Start()
	s.codexBusy = initial.Busy

	var startErr error
	if initial.Busy {
		startErr = s.beginCodexBusyLocked()
	}

	status := s.statusLocked()
	s.mu.Unlock()
	s.emit(status)
	return status, startErr
}

// Stop ends the session and releases the sleep assertion. In Codex watch mode
// it also disarms the watcher.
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
	if !s.active || s.mode != modeTimer {
		s.mu.Unlock()
		return
	}
	s.stopLocked()
	status := s.statusLocked()
	s.mu.Unlock()
	s.emit(status)
}

// onCodexEvent applies a turn state change reported by the watcher.
func (s *KeepAwakeService) onCodexEvent(w *codexwatch.Watcher, event codexwatch.Event) {
	s.mu.Lock()
	if s.watch != w || s.mode != modeCodex {
		s.mu.Unlock()
		return
	}
	if event.Busy == s.codexBusy {
		s.mu.Unlock()
		return
	}

	s.codexBusy = event.Busy
	if event.Busy {
		_ = s.beginCodexBusyLocked()
	} else {
		s.stopLimitLocked()
		if s.active {
			s.cancelIdleLocked()
			s.idleTimer = time.AfterFunc(s.gracePeriod(), s.releaseCodex)
		}
	}

	status := s.statusLocked()
	s.mu.Unlock()
	s.emit(status)
}

// beginCodexBusyLocked acquires the sleep assertion for a running Codex turn.
// Callers must hold s.mu.
func (s *KeepAwakeService) beginCodexBusyLocked() error {
	s.cancelIdleLocked()

	if !s.active {
		if err := s.keeper.Start(s.keepDisplay); err != nil {
			s.lastErr = err.Error()
			return err
		}
		s.active = true
		s.infinite = true
		s.duration = 0
		s.endsAt = time.Time{}
		s.timer = nil
	}

	s.lastErr = ""
	s.scheduleLimitLocked()
	return nil
}

// releaseCodex drops the sleep assertion once Codex has been idle for the grace
// period. The watcher stays armed.
func (s *KeepAwakeService) releaseCodex() {
	s.mu.Lock()
	if s.mode != modeCodex || s.codexBusy || !s.active {
		s.mu.Unlock()
		return
	}
	s.idleTimer = nil
	_ = s.stopKeeperLocked()
	status := s.statusLocked()
	s.mu.Unlock()
	s.emit(status)
}

// codexLimitHit enforces a hard cap on a single busy stretch so a malformed or
// stalled log can never pin the machine awake forever. The watcher is disarmed
// too: its own turn state would be out of sync with the session we just ended.
func (s *KeepAwakeService) codexLimitHit() {
	s.mu.Lock()
	if s.mode != modeCodex || !s.active {
		s.mu.Unlock()
		return
	}
	s.limitTimer = nil
	_ = s.stopLocked()
	s.lastErr = fmt.Sprintf("Codex watch stopped after %s; sleep lock released", formatWatchLimit(s.watchLimit))
	status := s.statusLocked()
	s.mu.Unlock()
	s.emit(status)
}

func (s *KeepAwakeService) scheduleLimitLocked() {
	s.stopLimitLocked()
	limit := s.watchLimit
	if limit <= 0 {
		limit = defaultWatchLimit
	}
	s.limitTimer = time.AfterFunc(limit, s.codexLimitHit)
}

func (s *KeepAwakeService) stopLimitLocked() {
	if s.limitTimer != nil {
		s.limitTimer.Stop()
		s.limitTimer = nil
	}
}

func (s *KeepAwakeService) cancelIdleLocked() {
	if s.idleTimer != nil {
		s.idleTimer.Stop()
		s.idleTimer = nil
	}
}

func (s *KeepAwakeService) gracePeriod() time.Duration {
	if s.watchGrace > 0 {
		return s.watchGrace
	}
	return defaultWatchGrace
}

// stopLocked ends any session (timer or Codex watch) and resets state. Callers
// must hold s.mu.
func (s *KeepAwakeService) stopLocked() error {
	err := s.stopKeeperLocked()
	s.stopLimitLocked()
	s.cancelIdleLocked()
	if s.watch != nil {
		s.watch.Stop()
		s.watch = nil
	}
	s.mode = ""
	s.codexBusy = false
	return err
}

// stopKeeperLocked releases the assertion and clears the timer session fields.
// It keeps the watcher, if any, armed. Callers must hold s.mu.
func (s *KeepAwakeService) stopKeeperLocked() error {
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
		Infinite:         s.active && (s.infinite || s.mode == modeCodex),
		DurationSeconds:  int(s.duration / time.Second),
		KeepDisplayAwake: s.keepDisplay,
		Platform:         runtime.GOOS,
		Error:            s.lastErr,
		Mode:             s.mode,
		Watching:         s.watch != nil,
		CodexBusy:        s.codexBusy,
	}

	if s.active && s.mode != modeCodex && !s.infinite {
		remaining := time.Until(s.endsAt)
		if remaining > 0 {
			status.RemainingSeconds = int((remaining + time.Second - 1) / time.Second)
		}
		status.EndsAt = s.endsAt.Format(time.RFC3339Nano)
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

// formatWatchLimit renders the safety cap for the error message.
func formatWatchLimit(limit time.Duration) string {
	if limit <= 0 {
		limit = defaultWatchLimit
	}
	if limit%time.Hour == 0 {
		return fmt.Sprintf("%dh", int(limit/time.Hour))
	}
	return limit.String()
}
