package stayup

import (
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/updater"
)

func TestFormatTrayTime(t *testing.T) {
	tests := []struct {
		seconds int
		want    string
	}{
		{-5, "0:00"},
		{0, "0:00"},
		{9, "0:09"},
		{59, "0:59"},
		{60, "1:00"},
		{754, "12:34"},
		{3599, "59:59"},
		{3600, "1:00:00"},
		{3661, "1:01:01"},
		{7200, "2:00:00"},
	}
	for _, test := range tests {
		if got := formatTrayTime(test.seconds); got != test.want {
			t.Errorf("formatTrayTime(%d) = %q, want %q", test.seconds, got, test.want)
		}
	}
}

func TestMenuLanguageFor(t *testing.T) {
	tests := map[string]menuLanguage{
		"zh":      menuChinese,
		"zh-CN":   menuChinese,
		"ZH-hans": menuChinese,
		"en":      menuEnglish,
		"fr":      menuEnglish,
		"":        menuEnglish,
	}
	for input, want := range tests {
		if got := menuLanguageFor(input); got != want {
			t.Errorf("menuLanguageFor(%q) = %v, want %v", input, got, want)
		}
	}
}

func TestMenuHeader(t *testing.T) {
	text := menuCopies[menuChinese]

	if got, want := menuHeader(Status{}, text), text.idle; got != want {
		t.Errorf("idle header = %q, want %q", got, want)
	}
	if got, want := menuHeader(Status{Active: true, Infinite: true}, text), text.infinite; got != want {
		t.Errorf("infinite header = %q, want %q", got, want)
	}
	if got, want := menuHeader(Status{Error: "boom"}, text), "错误：boom"; got != want {
		t.Errorf("error header = %q, want %q", got, want)
	}

	active := Status{
		Active:           true,
		EndsAt:           "2026-12-12T21:30:00+08:00",
		RemainingSeconds: 754,
	}
	if got, want := menuHeader(active, text), "保持清醒至 21:30 · 剩余 12:34"; got != want {
		t.Errorf("active header = %q, want %q", got, want)
	}
}

func TestMenuSnapshotIdle(t *testing.T) {
	got := snapshotFor(Status{KeepDisplayAwake: true}, menuChinese)
	if got.header != menuCopies[menuChinese].idle {
		t.Errorf("header = %q", got.header)
	}
	if got.trayLabel != "" {
		t.Errorf("trayLabel = %q, want empty while idle", got.trayLabel)
	}
	if got.stopEnabled {
		t.Error("stop should be disabled while idle")
	}
	if !got.keepDisplayChecked {
		t.Error("display checkbox should mirror the backend preference")
	}
	if got.checkedPreset != -1 {
		t.Errorf("checkedPreset = %d, want -1", got.checkedPreset)
	}
}

func TestMenuSnapshotActivePreset(t *testing.T) {
	status := Status{
		Active:           true,
		EndsAt:           "2026-12-12T21:30:00+08:00",
		DurationSeconds:  900,
		RemainingSeconds: 754,
	}
	got := snapshotFor(status, menuEnglish)
	if got.checkedPreset != 0 {
		t.Errorf("checkedPreset = %d, want 0 (15 minutes)", got.checkedPreset)
	}
	if got.trayLabel != "12:34" {
		t.Errorf("trayLabel = %q, want 12:34", got.trayLabel)
	}
	if !got.stopEnabled {
		t.Error("stop should be enabled while active")
	}
	if got.tooltip == "" {
		t.Error("tooltip should include the status line")
	}
}

func TestMenuSnapshotInfinite(t *testing.T) {
	status := Status{Active: true, Infinite: true, KeepDisplayAwake: true}
	got := snapshotFor(status, menuEnglish)
	if got.checkedPreset != len(presetMinutes)-1 {
		t.Errorf("checkedPreset = %d, want the infinite preset", got.checkedPreset)
	}
	if got.trayLabel != "∞" {
		t.Errorf("trayLabel = %q, want ∞", got.trayLabel)
	}
}

func TestMenuSnapshotUnknownDuration(t *testing.T) {
	status := Status{Active: true, DurationSeconds: 7 * 60, RemainingSeconds: 400}
	if got := snapshotFor(status, menuEnglish); got.checkedPreset != -1 {
		t.Errorf("checkedPreset = %d, want -1 for a non-preset duration", got.checkedPreset)
	}
}

func TestMenuBarHandlersDriveService(t *testing.T) {
	service := NewKeepAwakeService()
	t.Cleanup(func() { _ = service.ServiceShutdown() })
	// No native tray in unit tests: refreshLocked stores the snapshot and
	// returns before touching AppKit objects.
	bar := &MenuBar{service: service, lang: menuEnglish, done: make(chan struct{})}

	bar.setKeepDisplay(false)
	if service.GetStatus().KeepDisplayAwake {
		t.Fatal("expected the display preference to be off")
	}

	bar.start(15)
	status := service.GetStatus()
	if !status.Active || status.Infinite || status.DurationSeconds != 900 {
		t.Fatalf("unexpected status after start: %+v", status)
	}
	if !bar.last.stopEnabled || bar.last.checkedPreset != 0 {
		t.Errorf("menu snapshot not refreshed after start: %+v", bar.last)
	}

	bar.stop()
	if service.GetStatus().Active {
		t.Error("expected the session to stop")
	}
	if bar.last.stopEnabled || bar.last.checkedPreset != -1 {
		t.Errorf("menu snapshot not refreshed after stop: %+v", bar.last)
	}
}

func TestMenuHeaderCodex(t *testing.T) {
	text := menuCopies[menuChinese]

	busy := Status{Active: true, Infinite: true, Mode: modeCodex, Watching: true, CodexBusy: true}
	if got, want := menuHeader(busy, text), text.codexBusy; got != want {
		t.Errorf("busy codex header = %q, want %q", got, want)
	}

	waiting := Status{Mode: modeCodex, Watching: true}
	if got, want := menuHeader(waiting, text), text.codexWaiting; got != want {
		t.Errorf("waiting codex header = %q, want %q", got, want)
	}
}

func TestMenuSnapshotCodexBusy(t *testing.T) {
	status := Status{Active: true, Infinite: true, Mode: modeCodex, Watching: true, CodexBusy: true}
	got := snapshotFor(status, menuEnglish)
	if !got.codexChecked {
		t.Error("codex checkbox should be checked")
	}
	if !got.stopEnabled {
		t.Error("stop should be enabled while watching")
	}
	if got.checkedPreset != -1 {
		t.Errorf("checkedPreset = %d, want -1 in codex mode", got.checkedPreset)
	}
	if got.trayLabel != "∞" {
		t.Errorf("trayLabel = %q, want ∞", got.trayLabel)
	}
}

func TestMenuSnapshotCodexWaiting(t *testing.T) {
	status := Status{Mode: modeCodex, Watching: true}
	got := snapshotFor(status, menuChinese)
	if !got.codexChecked {
		t.Error("codex checkbox should stay checked while armed")
	}
	if !got.stopEnabled {
		t.Error("stop should be enabled so the watcher can be disarmed")
	}
	if got.trayLabel != "◎" {
		t.Errorf("trayLabel = %q, want ◎", got.trayLabel)
	}
}

func TestUpdateMenuFor(t *testing.T) {
	en := menuCopies[menuEnglish]
	zh := menuCopies[menuChinese]

	tests := []struct {
		name        string
		status      UpdateStatus
		lang        menuLanguage
		wantLabel   string
		wantEnabled bool
	}{
		{"unsupported", UpdateStatus{State: "idle", Supported: false}, menuEnglish, en.updateUnsupported, false},
		{"unsupported zh", UpdateStatus{State: "idle", Supported: false}, menuChinese, zh.updateUnsupported, false},
		{"idle", UpdateStatus{State: "idle", Supported: true}, menuEnglish, en.updateCheck, true},
		{"up to date", UpdateStatus{State: "up-to-date", Supported: true}, menuChinese, zh.updateCheck, true},
		{"checking", UpdateStatus{State: "checking", Supported: true}, menuEnglish, en.updateChecking, false},
		{"downloading", UpdateStatus{State: "downloading", Supported: true, Progress: 42}, menuEnglish, "Downloading Update 42%", false},
		{"download zero", UpdateStatus{State: "available", Supported: true}, menuChinese, "正在下载更新 0%", false},
		{"verifying", UpdateStatus{State: "verifying", Supported: true}, menuEnglish, en.updateVerifying, false},
		{"installing", UpdateStatus{State: "installing", Supported: true}, menuChinese, zh.updatePreparing, false},
		{"ready", UpdateStatus{State: "ready", Supported: true, LatestVersion: "1.2.3"}, menuEnglish, "Restart to Update v1.2.3", true},
		{"ready zh", UpdateStatus{State: "ready", Supported: true, LatestVersion: "v1.2.3"}, menuChinese, "重启以更新到 v1.2.3", true},
		{"error", UpdateStatus{State: "error", Supported: true}, menuEnglish, en.updateRetry, true},
	}
	for _, test := range tests {
		label, enabled := updateMenuFor(test.status, test.lang)
		if label != test.wantLabel || enabled != test.wantEnabled {
			t.Errorf("%s: updateMenuFor() = (%q, %v), want (%q, %v)", test.name, label, enabled, test.wantLabel, test.wantEnabled)
		}
	}
}

func TestMenuBarUpdateClickStartsCheck(t *testing.T) {
	gate := make(chan struct{})
	client := &fakeUpdateClient{release: &updater.Release{Version: "1.2.3"}, checkGate: gate}
	updates := newTestUpdateService(client)
	t.Cleanup(func() { _ = updates.ServiceShutdown() })
	service := NewKeepAwakeService()
	t.Cleanup(func() { _ = service.ServiceShutdown() })

	bar := &MenuBar{service: service, updates: updates, lang: menuEnglish, done: make(chan struct{})}
	bar.refresh()
	if label, enabled := bar.last.updateLabel, bar.last.updateEnabled; label != menuCopies[menuEnglish].updateCheck || !enabled {
		t.Fatalf("initial update item = (%q, %v), want (%q, true)", label, enabled, menuCopies[menuEnglish].updateCheck)
	}

	bar.handleUpdateClick()
	if got := updates.GetUpdateStatus().State; got != string(updater.StateChecking) {
		t.Fatalf("state after menu click = %q, want checking", got)
	}
	if bar.last.updateLabel != menuCopies[menuEnglish].updateChecking || bar.last.updateEnabled {
		t.Errorf("menu item while checking = (%q, %v), want (%q, false)", bar.last.updateLabel, bar.last.updateEnabled, menuCopies[menuEnglish].updateChecking)
	}

	close(gate)
	waitForUpdateState(t, updates, func(status UpdateStatus) bool {
		return status.State == string(updater.StateReady)
	})
	bar.refresh()
	if bar.last.updateLabel != "Restart to Update v1.2.3" || !bar.last.updateEnabled {
		t.Errorf("menu item when ready = (%q, %v), want (Restart to Update v1.2.3, true)", bar.last.updateLabel, bar.last.updateEnabled)
	}
}

func TestMenuBarUpdateClickRestartsWhenReady(t *testing.T) {
	client := &fakeUpdateClient{restarted: make(chan error, 1)}
	updates := newTestUpdateService(client)
	updates.status.State = string(updater.StateReady)
	updates.status.LatestVersion = "1.2.3"
	t.Cleanup(func() { _ = updates.ServiceShutdown() })
	service := NewKeepAwakeService()
	t.Cleanup(func() { _ = service.ServiceShutdown() })

	bar := &MenuBar{service: service, updates: updates, lang: menuEnglish, done: make(chan struct{})}
	bar.handleUpdateClick()

	select {
	case err := <-client.restarted:
		if err != nil {
			t.Errorf("Restart error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Restart was not called")
	}
	if got := client.checkCalls.Load(); got != 0 {
		t.Errorf("Check calls = %d, want 0 when an update is already staged", got)
	}
}

func TestMenuBarUpdateMenuDisabledWithoutUpdater(t *testing.T) {
	service := NewKeepAwakeService()
	t.Cleanup(func() { _ = service.ServiceShutdown() })
	bar := &MenuBar{service: service, lang: menuEnglish, done: make(chan struct{})}

	// Nil updates must be safe for the old literal construction used above
	// and for tests that only care about the session menu.
	bar.refresh()
	if bar.last.updateLabel != "" || bar.last.updateEnabled {
		t.Errorf("update item without an updater = (%q, %v), want empty/disabled", bar.last.updateLabel, bar.last.updateEnabled)
	}
	bar.handleUpdateClick()
}
