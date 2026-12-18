package stayup

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStartStopSession(t *testing.T) {
	s := NewKeepAwakeService()
	t.Cleanup(func() { _ = s.ServiceShutdown() })

	status, err := s.Start(0, false)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if !status.Active {
		t.Error("expected session to be active after Start")
	}
	if !status.Infinite {
		t.Error("expected a 0 minute session to be infinite")
	}
	if status.EndsAt != "" {
		t.Errorf("expected empty EndsAt for infinite session, got %q", status.EndsAt)
	}

	status, err = s.Stop()
	if err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if status.Active {
		t.Error("expected session to be inactive after Stop")
	}

	// Stopping twice is a no-op.
	if _, err := s.Stop(); err != nil {
		t.Fatalf("second Stop: %v", err)
	}
}

func TestStartWithDuration(t *testing.T) {
	s := NewKeepAwakeService()
	t.Cleanup(func() { _ = s.ServiceShutdown() })

	status, err := s.Start(30, true)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if !status.Active || status.Infinite {
		t.Fatalf("unexpected status: %+v", status)
	}
	if status.DurationSeconds != 30*60 {
		t.Errorf("DurationSeconds = %d, want 1800", status.DurationSeconds)
	}
	if status.RemainingSeconds < 29*60 || status.RemainingSeconds > 30*60 {
		t.Errorf("RemainingSeconds = %d, want about 1800", status.RemainingSeconds)
	}
	if !status.KeepDisplayAwake {
		t.Error("expected KeepDisplayAwake to be true")
	}
	if status.EndsAt == "" {
		t.Error("expected EndsAt to be set for a finite session")
	}

	if _, err := s.SetKeepDisplayAwake(false); err != nil {
		t.Fatalf("SetKeepDisplayAwake: %v", err)
	}
	if s.GetStatus().KeepDisplayAwake {
		t.Error("expected KeepDisplayAwake to be false")
	}
}

func TestSetKeepDisplayWhileIdle(t *testing.T) {
	s := NewKeepAwakeService()
	t.Cleanup(func() { _ = s.ServiceShutdown() })

	status, err := s.SetKeepDisplayAwake(false)
	if err != nil {
		t.Fatalf("SetKeepDisplayAwake: %v", err)
	}
	if status.Active {
		t.Error("expected the service to stay idle")
	}
	if status.KeepDisplayAwake {
		t.Error("expected KeepDisplayAwake to be false while idle")
	}
	if got := s.GetStatus().KeepDisplayAwake; got {
		t.Error("expected the idle preference to persist")
	}

	// A later session must use the preference chosen while idle.
	status, err = s.Start(0, s.GetStatus().KeepDisplayAwake)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if status.KeepDisplayAwake {
		t.Error("expected Start to use the stored display preference")
	}
}

// newCodexService returns a service pointed at an empty sessions directory so
// tests never touch the real Codex logs.
func newCodexService(t *testing.T) (*KeepAwakeService, string) {
	t.Helper()
	s := NewKeepAwakeService()
	s.sessionsDir = t.TempDir()
	s.watchPoll = 20 * time.Millisecond
	s.watchGrace = 60 * time.Millisecond
	t.Cleanup(func() { _ = s.ServiceShutdown() })
	return s, s.sessionsDir
}

func codexEvent(payloadType string) string {
	return `{"type":"event_msg","payload":{"type":"` + payloadType + `"}}` + "\n"
}

func writeCodexLog(t *testing.T, root string, payloadTypes ...string) string {
	t.Helper()
	now := time.Now()
	dir := filepath.Join(root, now.Format("2006"), now.Format("01"), now.Format("02"))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	content := ""
	for _, payloadType := range payloadTypes {
		content += codexEvent(payloadType)
	}
	path := filepath.Join(dir, "rollout-test.jsonl")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write log: %v", err)
	}
	return path
}

func appendCodexLog(t *testing.T, path string, payloadTypes ...string) {
	t.Helper()
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatalf("open log: %v", err)
	}
	defer file.Close()
	for _, payloadType := range payloadTypes {
		if _, err := file.WriteString(codexEvent(payloadType)); err != nil {
			t.Fatalf("append log: %v", err)
		}
	}
}

func waitStatus(t *testing.T, s *KeepAwakeService, what string, cond func(Status) bool) Status {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		status := s.GetStatus()
		if cond(status) {
			return status
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s; last status %+v", what, s.GetStatus())
	return Status{}
}

func TestCodexWatchArmsWhenIdle(t *testing.T) {
	s, _ := newCodexService(t)

	status, err := s.StartCodexWatch(false)
	if err != nil {
		t.Fatalf("StartCodexWatch: %v", err)
	}
	if !status.Watching || status.Mode != modeCodex {
		t.Fatalf("expected an armed codex watcher, got %+v", status)
	}
	if status.Active || status.CodexBusy || status.Infinite {
		t.Fatalf("expected no sleep assertion while Codex is idle, got %+v", status)
	}
	if status.KeepDisplayAwake {
		t.Error("expected the display preference to be stored while idle")
	}
}

func TestCodexWatchHoldsLockDuringTurn(t *testing.T) {
	s, root := newCodexService(t)
	path := writeCodexLog(t, root, "task_started")

	status, err := s.StartCodexWatch(true)
	if err != nil {
		t.Fatalf("StartCodexWatch: %v", err)
	}
	if !status.Active || !status.CodexBusy || !status.Watching {
		t.Fatalf("expected an active codex session, got %+v", status)
	}
	if !status.Infinite || status.EndsAt != "" || status.DurationSeconds != 0 {
		t.Fatalf("codex sessions must not expose a countdown, got %+v", status)
	}

	appendCodexLog(t, path, "task_complete")
	released := waitStatus(t, s, "sleep lock release after the turn finished", func(status Status) bool {
		return !status.Active && status.Watching && !status.CodexBusy
	})
	if released.Mode != modeCodex {
		t.Errorf("watch should stay armed after the turn, got mode %q", released.Mode)
	}

	// The next turn must re-acquire the assertion without any user action.
	appendCodexLog(t, path, "task_started")
	waitStatus(t, s, "sleep lock re-acquisition", func(status Status) bool {
		return status.Active && status.CodexBusy
	})
}

func TestCodexWatchIdleLogDoesNotHoldLock(t *testing.T) {
	s, root := newCodexService(t)
	writeCodexLog(t, root, "task_started", "task_complete")

	status, err := s.StartCodexWatch(true)
	if err != nil {
		t.Fatalf("StartCodexWatch: %v", err)
	}
	if status.Active || status.CodexBusy {
		t.Fatalf("a finished turn should not hold the lock, got %+v", status)
	}
	if !status.Watching {
		t.Error("watcher should stay armed")
	}
}

func TestStopDisarmsCodexWatch(t *testing.T) {
	s, root := newCodexService(t)
	path := writeCodexLog(t, root, "task_started")
	if _, err := s.StartCodexWatch(true); err != nil {
		t.Fatalf("StartCodexWatch: %v", err)
	}

	status, err := s.Stop()
	if err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if status.Active || status.Watching || status.Mode != "" || status.CodexBusy {
		t.Fatalf("expected a fully stopped service, got %+v", status)
	}

	// Events after Stop must be ignored.
	appendCodexLog(t, path, "task_complete", "task_started")
	time.Sleep(150 * time.Millisecond)
	if got := s.GetStatus(); got.Active || got.Watching {
		t.Fatalf("stopped watcher reacted to log updates: %+v", got)
	}
}

func TestStartTimerModeDisarmsCodexWatch(t *testing.T) {
	s, _ := newCodexService(t)
	if _, err := s.StartCodexWatch(true); err != nil {
		t.Fatalf("StartCodexWatch: %v", err)
	}

	status, err := s.Start(15, true)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if status.Mode != modeTimer || status.Watching || status.CodexBusy {
		t.Fatalf("expected a timer session, got %+v", status)
	}
	if status.DurationSeconds != 15*60 {
		t.Errorf("DurationSeconds = %d, want 900", status.DurationSeconds)
	}
}

func TestCodexWatchSafetyLimit(t *testing.T) {
	s, root := newCodexService(t)
	s.watchLimit = 120 * time.Millisecond
	writeCodexLog(t, root, "task_started")

	if _, err := s.StartCodexWatch(true); err != nil {
		t.Fatalf("StartCodexWatch: %v", err)
	}

	status := waitStatus(t, s, "safety limit release", func(status Status) bool {
		return !status.Active && status.Error != ""
	})
	if status.Watching || status.Mode != "" || status.CodexBusy {
		t.Fatalf("the watcher should be disarmed after the safety limit, got %+v", status)
	}
}
