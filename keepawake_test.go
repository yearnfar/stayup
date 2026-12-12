package main

import "testing"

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
