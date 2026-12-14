package codexwatch

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

const testPoll = 10 * time.Millisecond

// eventLine builds a rollout record shaped like the ones Codex writes.
func eventLine(payloadType string) string {
	return `{"timestamp":"2026-12-14T10:00:00Z","type":"event_msg","payload":{"type":"` +
		payloadType + `"}}` + "\n"
}

func todayDir(root string) string {
	now := time.Now()
	return filepath.Join(root, now.Format("2006"), now.Format("01"), now.Format("02"))
}

func writeLog(t *testing.T, dir, name string, lines ...string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	path := filepath.Join(dir, name)
	content := ""
	for _, line := range lines {
		content += line
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}

func appendLog(t *testing.T, path string, lines ...string) {
	t.Helper()
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer file.Close()
	for _, line := range lines {
		if _, err := file.WriteString(line); err != nil {
			t.Fatalf("append: %v", err)
		}
	}
}

// newTestWatcher starts a watcher and returns the event stream it reports.
func newTestWatcher(t *testing.T, root string) (*Watcher, <-chan Event) {
	t.Helper()
	events := make(chan Event, 16)
	w := New(root, testPoll, func(event Event) {
		select {
		case events <- event:
		default:
			t.Errorf("event channel overflow: %+v", event)
		}
	})
	t.Cleanup(w.Stop)
	return w, events
}

func waitForEvent(t *testing.T, events <-chan Event, busy bool) Event {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case event := <-events:
			if event.Busy == busy {
				return event
			}
		case <-deadline:
			t.Fatalf("timed out waiting for busy=%v", busy)
		}
	}
}

func TestWatcherReportsTurnLifecycle(t *testing.T) {
	root := t.TempDir()
	path := writeLog(t, todayDir(root), "rollout-a.jsonl", eventLine("task_started"))

	w, events := newTestWatcher(t, root)
	initial := w.Start()
	if !initial.Busy {
		t.Fatalf("initial state = %+v, want busy", initial)
	}
	if initial.Session != path {
		t.Errorf("session = %q, want %q", initial.Session, path)
	}

	appendLog(t, path, eventLine("task_complete"))
	if event := waitForEvent(t, events, false); event.Session != "" {
		t.Errorf("idle event session = %q, want empty", event.Session)
	}
}

func TestWatcherAttachesMidTurn(t *testing.T) {
	root := t.TempDir()
	writeLog(t, todayDir(root), "rollout-a.jsonl",
		`{"type":"session_meta","payload":{}}`+"\n",
		eventLine("task_started"),
		eventLine("task_complete"),
		`{"type":"event_msg","payload":{"type":"token_count"}}`+"\n",
		eventLine("task_started"),
	)

	w, _ := newTestWatcher(t, root)
	if initial := w.Start(); !initial.Busy {
		t.Fatalf("initial = %+v, want busy for an unfinished turn", initial)
	}
}

func TestWatcherIgnoresNoise(t *testing.T) {
	root := t.TempDir()
	writeLog(t, todayDir(root), "rollout-a.jsonl",
		`{"type":"session_meta","payload":{}}`+"\n",
		`not json at all`+"\n",
		`{"type":"event_msg","payload":{"type":"user_message"}}`+"\n",
	)

	w, _ := newTestWatcher(t, root)
	if initial := w.Start(); initial.Busy {
		t.Fatalf("initial = %+v, want idle", initial)
	}
}

func TestWatcherHandlesPartialLines(t *testing.T) {
	root := t.TempDir()
	path := writeLog(t, todayDir(root), "rollout-a.jsonl")

	w, events := newTestWatcher(t, root)
	if initial := w.Start(); initial.Busy {
		t.Fatal("empty log should be idle")
	}

	line := eventLine("task_started")
	if err := os.WriteFile(path, []byte(line[:20]), 0o644); err != nil {
		t.Fatalf("write partial: %v", err)
	}
	// A partial trailing line must not be parsed or skipped.
	time.Sleep(4 * testPoll)
	select {
	case event := <-events:
		t.Fatalf("unexpected event for partial line: %+v", event)
	default:
	}

	appendLog(t, path, line[20:])
	waitForEvent(t, events, true)
}

func TestWatcherTracksParallelSessions(t *testing.T) {
	root := t.TempDir()
	dir := todayDir(root)

	// A running turn lives in an older file while a newer, idle thread has
	// been written more recently: the running turn must still be reported.
	running := writeLog(t, dir, "rollout-running.jsonl", eventLine("task_started"))
	older := time.Now().Add(-time.Hour)
	if err := os.Chtimes(running, older, older); err != nil {
		t.Fatalf("chtimes: %v", err)
	}
	writeLog(t, dir, "rollout-idle.jsonl", eventLine("task_complete"))

	w, events := newTestWatcher(t, root)
	initial := w.Start()
	if !initial.Busy {
		t.Fatalf("initial = %+v, want busy from the older running thread", initial)
	}
	if initial.Session != running {
		t.Errorf("session = %q, want %q", initial.Session, running)
	}

	appendLog(t, running, eventLine("task_complete"))
	waitForEvent(t, events, false)
}

func TestWatcherStaysBusyWhileAnotherTurnRuns(t *testing.T) {
	root := t.TempDir()
	dir := todayDir(root)
	first := writeLog(t, dir, "rollout-first.jsonl", eventLine("task_started"))
	second := writeLog(t, dir, "rollout-second.jsonl", eventLine("task_started"))
	if err := os.Chtimes(first, time.Now().Add(-time.Minute), time.Now().Add(-time.Minute)); err != nil {
		t.Fatalf("chtimes: %v", err)
	}

	w, events := newTestWatcher(t, root)
	if initial := w.Start(); !initial.Busy || initial.Session != second {
		t.Fatalf("initial = %+v, want busy on the newest running thread", initial)
	}

	appendLog(t, second, eventLine("task_complete"))
	// The first turn is still running: no idle event may be emitted.
	time.Sleep(4 * testPoll)
	select {
	case event := <-events:
		if !event.Busy {
			t.Fatalf("reported idle while another turn was still running: %+v", event)
		}
	default:
	}

	appendLog(t, first, eventLine("task_complete"))
	waitForEvent(t, events, false)
}

func TestWatcherIgnoresStaleSessions(t *testing.T) {
	root := t.TempDir()
	writeLog(t, filepath.Join(root, "2024", "01", "02"), "rollout-old.jsonl", eventLine("task_started"))

	w, _ := newTestWatcher(t, root)
	if initial := w.Start(); initial.Busy {
		t.Fatalf("initial = %+v, want idle for a day-old rollout", initial)
	}
}

func TestWatcherStops(t *testing.T) {
	root := t.TempDir()
	path := writeLog(t, todayDir(root), "rollout-a.jsonl", eventLine("task_started"))

	w := New(root, testPoll, func(Event) {})
	w.Start()
	w.Stop()
	appendLog(t, path, eventLine("task_complete"))
	// Stop must be idempotent and must not block.
	w.Stop()
}
