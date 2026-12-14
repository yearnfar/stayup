// Package codexwatch follows Codex rollout logs and reports whether a Codex
// turn is currently running.
//
// Codex appends one JSONL "rollout" file per thread under
// ~/.codex/sessions/YYYY/MM/DD/. Every turn emits event_msg records with
// payload types task_started and task_complete (or turn_aborted), which is the
// only reliable "busy" signal: the Codex process itself stays alive while it
// waits for the next prompt.
//
// Many thread files can exist at once (several windows, background threads),
// so the watcher tracks every rollout file touched in the last day and reports
// busy while any of them has an unfinished turn.
//
// The log format is internal to Codex and may change between releases. The
// watcher ignores records it does not recognise, and reports "idle" when it
// cannot find a lifecycle event at all, so a format change degrades to "do not
// keep the machine awake" instead of pinning it awake forever.
package codexwatch

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	// tailWindow bounds the initial scan of a long rollout file. The most
	// recent lifecycle event almost always sits in the last few megabytes.
	tailWindow = 4 << 20
	// wholeScanMax bounds the fallback scan used when the tail window contains
	// no lifecycle event.
	wholeScanMax = 64 << 20
	// candidateWindow limits the files that may hold the sleep lock. A rollout
	// that has not been written for a day cannot belong to a running turn.
	candidateWindow = 24 * time.Hour
)

// Event is a change in Codex turn state.
type Event struct {
	// Busy is true while any tracked Codex turn is running.
	Busy bool
	// Session is the most recently written rollout file that is running, or
	// empty when idle.
	Session string
}

// Watcher polls the Codex sessions directory for rollout updates and reports
// turn lifecycle changes. It is safe to Stop from any goroutine.
type Watcher struct {
	root     string
	poll     time.Duration
	onChange func(Event)

	stopOnce sync.Once
	stop     chan struct{}

	// Owned by the polling goroutine after Start returns.
	files   map[string]*fileState
	session string
	busy    bool
}

type fileState struct {
	offset  int64
	busy    bool
	modTime time.Time
}

type candidate struct {
	path    string
	size    int64
	modTime time.Time
}

// New creates a watcher rooted at root (pass "" for the default location) that
// checks for updates every poll interval (0 means once per second). onChange is
// called from the watcher goroutine only when the busy state changes.
func New(root string, poll time.Duration, onChange func(Event)) *Watcher {
	if root == "" {
		root = DefaultRoot()
	}
	if poll <= 0 {
		poll = time.Second
	}
	return &Watcher{
		root:     root,
		poll:     poll,
		onChange: onChange,
		stop:     make(chan struct{}),
		files:    make(map[string]*fileState),
	}
}

// DefaultRoot returns the Codex sessions directory, honouring CODEX_HOME.
func DefaultRoot() string {
	if home := os.Getenv("CODEX_HOME"); home != "" {
		return filepath.Join(home, "sessions")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".codex", "sessions")
}

// Start reports the current state synchronously and then polls in the
// background. Later changes are delivered through the onChange callback.
func (w *Watcher) Start() Event {
	event := w.scan(false)
	go w.loop()
	return event
}

// Stop ends the background loop. It never blocks, so it is safe to call while
// the watcher goroutine is inside onChange.
func (w *Watcher) Stop() {
	w.stopOnce.Do(func() { close(w.stop) })
}

func (w *Watcher) loop() {
	ticker := time.NewTicker(w.poll)
	defer ticker.Stop()
	for {
		select {
		case <-w.stop:
			return
		case <-ticker.C:
			w.scan(true)
		}
	}
}

// scan advances every candidate file to its end and calls onChange when the
// aggregate busy state changed.
func (w *Watcher) scan(notify bool) Event {
	found := w.candidates()
	seen := make(map[string]bool, len(found))

	for _, c := range found {
		seen[c.path] = true
		state, known := w.files[c.path]
		if !known {
			// A thread we have not read yet: replay its latest state, then
			// continue from the end.
			state = &fileState{}
			w.files[c.path] = state
			state.busy = initialBusy(c.path, c.size)
			state.offset = c.size
		} else {
			if c.size < state.offset {
				// The file shrank: treat it as rewritten.
				state.offset = 0
				state.busy = false
			}
			if c.size > state.offset {
				busy, consumed := scanFrom(c.path, state.offset, state.busy)
				state.busy = busy
				// Only advance past complete lines so a partially written
				// record is re-read on the next poll.
				state.offset += consumed
			}
		}
		state.modTime = c.modTime
	}

	// Forget threads that fell out of the candidate window.
	for path := range w.files {
		if !seen[path] {
			delete(w.files, path)
		}
	}

	busy := false
	latest := ""
	var latestMod time.Time
	for path, state := range w.files {
		if !state.busy {
			continue
		}
		busy = true
		if latest == "" || state.modTime.After(latestMod) {
			latest, latestMod = path, state.modTime
		}
	}

	if busy != w.busy {
		w.busy = busy
		w.session = latest
		if notify {
			w.notify()
		}
		return w.event()
	}
	if busy {
		w.session = latest
	}
	return w.event()
}

func (w *Watcher) event() Event {
	return Event{Busy: w.busy, Session: w.session}
}

func (w *Watcher) notify() {
	if w.onChange == nil {
		return
	}
	w.onChange(w.event())
}

// candidates lists every rollout file touched within candidateWindow. Recent
// date directories are checked instead of walking the whole history.
func (w *Watcher) candidates() []candidate {
	if w.root == "" {
		return nil
	}

	cutoff := time.Now().Add(-candidateWindow)
	seen := make(map[string]bool)
	var out []candidate

	collect := func(dir string) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, entry := range entries {
			if entry.IsDir() || !isRollout(entry.Name()) {
				continue
			}
			path := filepath.Join(dir, entry.Name())
			if seen[path] {
				continue
			}
			info, err := entry.Info()
			if err != nil {
				continue
			}
			if info.ModTime().Before(cutoff) {
				continue
			}
			seen[path] = true
			out = append(out, candidate{path: path, size: info.Size(), modTime: info.ModTime()})
		}
	}

	collect(w.root)
	now := time.Now()
	for i := 0; i < 3; i++ {
		day := now.AddDate(0, 0, -i)
		collect(filepath.Join(w.root, day.Format("2006"), day.Format("01"), day.Format("02")))
	}
	return out
}

func isRollout(name string) bool {
	return strings.HasPrefix(name, "rollout-") && strings.HasSuffix(name, ".jsonl")
}

// initialBusy reconstructs the turn state of a file we just attached to.
func initialBusy(path string, size int64) bool {
	start := int64(0)
	if size > tailWindow {
		start = size - tailWindow
	}
	if busy, found := lastState(path, start, size); found {
		return busy
	}
	if start > 0 {
		// Fall back to the last wholeScanMax bytes rather than the first: the
		// newest lifecycle event is what matters.
		from := int64(0)
		if size > wholeScanMax {
			from = size - wholeScanMax
		}
		if busy, found := lastState(path, from, size); found {
			return busy
		}
	}
	return false
}

// lastState returns the final lifecycle state among complete lines in
// [start, end).
func lastState(path string, start, end int64) (busy bool, found bool) {
	file, err := os.Open(path)
	if err != nil {
		return false, false
	}
	defer file.Close()

	if _, err := file.Seek(start, io.SeekStart); err != nil {
		return false, false
	}
	reader := bufio.NewReaderSize(io.LimitReader(file, end-start), 64<<10)
	for {
		line, err := reader.ReadBytes('\n')
		if err == nil {
			if state, ok := parseLine(line); ok {
				busy, found = state, true
			}
			continue
		}
		break
	}
	return busy, found
}

// scanFrom applies every complete line after offset and returns the new state
// together with the number of bytes consumed. An incomplete trailing line is
// left for the next poll.
func scanFrom(path string, offset int64, busy bool) (bool, int64) {
	file, err := os.Open(path)
	if err != nil {
		return busy, 0
	}
	defer file.Close()

	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		return busy, 0
	}
	reader := bufio.NewReaderSize(file, 64<<10)
	var consumed int64
	for {
		line, err := reader.ReadBytes('\n')
		if err != nil {
			break
		}
		consumed += int64(len(line))
		if state, ok := parseLine(line); ok {
			busy = state
		}
	}
	return busy, consumed
}

// parseLine extracts a turn lifecycle state from one rollout record.
func parseLine(line []byte) (busy bool, ok bool) {
	var record struct {
		Type    string `json:"type"`
		Payload struct {
			Type string `json:"type"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(line, &record); err != nil {
		return false, false
	}
	if record.Type != "event_msg" {
		return false, false
	}
	switch record.Payload.Type {
	case "task_started":
		return true, true
	case "task_complete", "turn_aborted", "turn_failed":
		return false, true
	}
	return false, false
}
