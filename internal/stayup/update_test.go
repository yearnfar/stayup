package stayup

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/updater"
	"github.com/wailsapp/wails/v3/pkg/updater/providers/github"
)

// fakeUpdateClient drives UpdateService without touching the network.
type fakeUpdateClient struct {
	release     *updater.Release
	checkErr    error
	downloadErr error
	restartErr  error
	checkGate   <-chan struct{}

	checkCalls    atomic.Int32
	downloadCalls atomic.Int32
	restartCalls  atomic.Int32
	restarted     chan error
}

func (f *fakeUpdateClient) Check(context.Context) (*updater.Release, error) {
	f.checkCalls.Add(1)
	if f.checkGate != nil {
		<-f.checkGate
	}
	return f.release, f.checkErr
}

func (f *fakeUpdateClient) DownloadAndInstall(context.Context) error {
	f.downloadCalls.Add(1)
	return f.downloadErr
}

func (f *fakeUpdateClient) Restart(context.Context) error {
	f.restartCalls.Add(1)
	if f.restarted != nil {
		f.restarted <- f.restartErr
	}
	return f.restartErr
}

// newTestUpdateService returns a supported service wired to client, bypassing
// the Wails application so emit() is a no-op.
func newTestUpdateService(client updateClient) *UpdateService {
	ctx, cancel := context.WithCancel(context.Background())
	return &UpdateService{
		client: client,
		ctx:    ctx,
		cancel: cancel,
		status: UpdateStatus{
			CurrentVersion: "0.1.0",
			State:          string(updater.StateIdle),
			Supported:      true,
		},
	}
}

// waitForUpdateState polls until cond holds, failing the test on timeout.
func waitForUpdateState(t *testing.T, service *UpdateService, cond func(UpdateStatus) bool) UpdateStatus {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		status := service.GetUpdateStatus()
		if cond(status) {
			return status
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for update state; last status: %+v", status)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestUpdateSupportedPlatform(t *testing.T) {
	if !updateSupportedPlatform("darwin") {
		t.Error("darwin should support updates")
	}
	for _, goos := range []string{"windows", "linux", "freebsd"} {
		if updateSupportedPlatform(goos) {
			t.Errorf("%s should not claim update support", goos)
		}
	}
}

func TestNewUpdateServiceWithoutApp(t *testing.T) {
	service := NewUpdateService(nil, "v1.2.3")
	t.Cleanup(func() { _ = service.ServiceShutdown() })

	status := service.GetUpdateStatus()
	if status.Supported {
		t.Error("service without an application must report Supported=false")
	}
	if status.CurrentVersion != "1.2.3" {
		t.Errorf("CurrentVersion = %q, want 1.2.3", status.CurrentVersion)
	}
	if status.State != string(updater.StateIdle) {
		t.Errorf("State = %q, want idle", status.State)
	}

	// Manual checks on an unsupported service must be a silent no-op.
	if _, err := service.CheckForUpdates(); err != nil {
		t.Errorf("CheckForUpdates() error = %v", err)
	}
	if got := service.GetUpdateStatus(); got.State != string(updater.StateIdle) {
		t.Errorf("State after unsupported check = %q, want idle", got.State)
	}
}

func TestStayupAssetMatcher(t *testing.T) {
	darwinReq := updater.CheckRequest{Platform: "darwin", Arch: "arm64"}
	assets := []github.ReleaseAsset{
		{Name: "SHA256SUMS"},
		{Name: "stayup-darwin-universal.zip.sig"},
		{Name: "stayup-darwin-universal.zip.asc"},
		{Name: "stayup-darwin-installer.pkg"},
		{Name: "stayup-windows-amd64.zip"},
		{Name: "stayup-darwin-universal.zip"},
		{Name: "stayup-linux-amd64.tar.gz"},
	}
	if got := stayupAssetMatcher(darwinReq, assets); got != 5 {
		t.Errorf("darwin matcher = %d, want 5 (stayup-darwin-universal.zip)", got)
	}

	// A per-arch macOS build is not what the release ships; the universal
	// archive is required, so an amd64-only release must not be picked.
	amd64Only := []github.ReleaseAsset{
		{Name: "SHA256SUMS"},
		{Name: "stayup-darwin-amd64.zip"},
	}
	if got := stayupAssetMatcher(darwinReq, amd64Only); got != -1 {
		t.Errorf("darwin matcher picked %d, want -1 without a universal archive", got)
	}

	// Non-archives and no assets never match.
	if got := stayupAssetMatcher(darwinReq, []github.ReleaseAsset{{Name: "stayup-darwin-universal.tar.gz"}}); got != -1 {
		t.Errorf("darwin matcher picked %d, want -1 for a non-zip", got)
	}
	if got := stayupAssetMatcher(darwinReq, nil); got != -1 {
		t.Errorf("darwin matcher picked %d, want -1 for no assets", got)
	}

	// Other platforms fall back to the framework's default heuristics.
	windowsAssets := []github.ReleaseAsset{
		{Name: "SHA256SUMS"},
		{Name: "stayup-windows-amd64.zip"},
	}
	windowsReq := updater.CheckRequest{Platform: "windows", Arch: "amd64"}
	if got := stayupAssetMatcher(windowsReq, windowsAssets); got != 1 {
		t.Errorf("windows matcher = %d, want 1 via DefaultAssetMatcher", got)
	}
}

func TestUpdateProgressPercent(t *testing.T) {
	tests := []struct {
		written, total int64
		want           int
	}{
		{0, 100, 0},
		{-5, 100, 0},
		{50, 0, 0},
		{0, 0, 0},
		{1, 3, 33},
		{50, 100, 50},
		{100, 100, 100},
		{150, 100, 100},
	}
	for _, test := range tests {
		if got := updateProgressPercent(test.written, test.total); got != test.want {
			t.Errorf("updateProgressPercent(%d, %d) = %d, want %d", test.written, test.total, got, test.want)
		}
	}
}

func TestFormatUpdateVersion(t *testing.T) {
	tests := map[string]string{
		"1.2.3":    "v1.2.3",
		"v1.2.3":   "v1.2.3",
		" V1.2.3 ": "V1.2.3",
		"":         "",
		"   ":      "",
	}
	for input, want := range tests {
		if got := formatUpdateVersion(input); got != want {
			t.Errorf("formatUpdateVersion(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestUpdateFlowActive(t *testing.T) {
	active := []updater.State{
		updater.StateChecking,
		updater.StateAvailable,
		updater.StateDownloading,
		updater.StateVerifying,
		updater.StateInstalling,
		updater.StateReady,
	}
	for _, state := range active {
		if !updateFlowActive(string(state)) {
			t.Errorf("updateFlowActive(%q) = false, want true", state)
		}
	}
	idle := []updater.State{updater.StateIdle, updater.StateUpToDate, updater.StateError, updater.StateUnconfigured}
	for _, state := range idle {
		if updateFlowActive(string(state)) {
			t.Errorf("updateFlowActive(%q) = true, want false", state)
		}
	}
}

func TestUpdateStateAdvances(t *testing.T) {
	tests := []struct {
		current, next updater.State
		want          bool
	}{
		{updater.StateDownloading, updater.StateVerifying, true},
		{updater.StateDownloading, updater.StateInstalling, true},
		{updater.StateVerifying, updater.StateInstalling, true},
		{updater.StateVerifying, updater.StateReady, true},
		{updater.StateDownloading, updater.StateDownloading, false},
		{updater.StateVerifying, updater.StateDownloading, false},
		{updater.StateReady, updater.StateVerifying, false},
		{updater.StateReady, updater.StateInstalling, false},
		{updater.StateIdle, updater.StateVerifying, false},
		{updater.StateChecking, updater.StateVerifying, false},
		{updater.StateAvailable, updater.StateInstalling, false},
		{updater.StateError, updater.StateInstalling, false},
	}
	for _, test := range tests {
		if got := updateStateAdvances(test.current, test.next); got != test.want {
			t.Errorf("updateStateAdvances(%q, %q) = %v, want %v", test.current, test.next, got, test.want)
		}
	}
}

func TestUpdateFlowDownloadsAndStages(t *testing.T) {
	published := time.Date(2026, 12, 1, 8, 30, 0, 0, time.UTC)
	client := &fakeUpdateClient{
		release: &updater.Release{
			Version:     "1.2.3",
			Notes:       "Fixes and improvements",
			PublishedAt: published,
		},
	}
	service := newTestUpdateService(client)
	t.Cleanup(func() { _ = service.ServiceShutdown() })

	service.runFlow(context.Background(), true)

	status := service.GetUpdateStatus()
	if status.State != string(updater.StateReady) {
		t.Errorf("State = %q, want ready", status.State)
	}
	if status.LatestVersion != "1.2.3" {
		t.Errorf("LatestVersion = %q, want 1.2.3", status.LatestVersion)
	}
	if status.Progress != 100 {
		t.Errorf("Progress = %d, want 100", status.Progress)
	}
	if status.ReleaseNotes != "Fixes and improvements" {
		t.Errorf("ReleaseNotes = %q", status.ReleaseNotes)
	}
	if status.PublishedAt != published.Format(time.RFC3339) {
		t.Errorf("PublishedAt = %q, want %q", status.PublishedAt, published.Format(time.RFC3339))
	}
	if status.Error != "" {
		t.Errorf("Error = %q, want empty", status.Error)
	}
	if got := client.checkCalls.Load(); got != 1 {
		t.Errorf("Check calls = %d, want 1", got)
	}
	if got := client.downloadCalls.Load(); got != 1 {
		t.Errorf("DownloadAndInstall calls = %d, want 1", got)
	}
}

func TestUpdateFlowUpToDate(t *testing.T) {
	client := &fakeUpdateClient{release: nil}
	service := newTestUpdateService(client)
	t.Cleanup(func() { _ = service.ServiceShutdown() })

	service.runFlow(context.Background(), true)

	status := service.GetUpdateStatus()
	if status.State != string(updater.StateUpToDate) {
		t.Errorf("State = %q, want up-to-date", status.State)
	}
	if status.Error != "" || status.Progress != 0 {
		t.Errorf("unexpected status after up-to-date check: %+v", status)
	}
	if got := client.downloadCalls.Load(); got != 0 {
		t.Errorf("DownloadAndInstall calls = %d, want 0", got)
	}
}

func TestUpdateFlowManualFailureSurfacesError(t *testing.T) {
	t.Run("check", func(t *testing.T) {
		client := &fakeUpdateClient{checkErr: errors.New("network down")}
		service := newTestUpdateService(client)
		t.Cleanup(func() { _ = service.ServiceShutdown() })

		service.runFlow(context.Background(), true)

		status := service.GetUpdateStatus()
		if status.State != string(updater.StateError) {
			t.Errorf("State = %q, want error", status.State)
		}
		if status.Error != "network down" {
			t.Errorf("Error = %q, want network down", status.Error)
		}
	})

	t.Run("download", func(t *testing.T) {
		client := &fakeUpdateClient{
			release:     &updater.Release{Version: "1.2.3"},
			downloadErr: errors.New("disk full"),
		}
		service := newTestUpdateService(client)
		t.Cleanup(func() { _ = service.ServiceShutdown() })

		service.runFlow(context.Background(), true)

		status := service.GetUpdateStatus()
		if status.State != string(updater.StateError) {
			t.Errorf("State = %q, want error", status.State)
		}
		if status.Error != "disk full" {
			t.Errorf("Error = %q, want disk full", status.Error)
		}
		if status.Progress != 0 {
			t.Errorf("Progress = %d, want 0 after failure", status.Progress)
		}
	})
}

func TestUpdateFlowAutomaticFailureStaysSilent(t *testing.T) {
	client := &fakeUpdateClient{checkErr: errors.New("offline")}
	service := newTestUpdateService(client)
	t.Cleanup(func() { _ = service.ServiceShutdown() })

	service.runFlow(context.Background(), false)

	status := service.GetUpdateStatus()
	if status.State != string(updater.StateIdle) {
		t.Errorf("State = %q, want idle after a silent failure", status.State)
	}
	if status.Error != "" {
		t.Errorf("Error = %q, want empty for an automatic check", status.Error)
	}
}

func TestUpdateFlowCanceledIsSilentEvenWhenManual(t *testing.T) {
	client := &fakeUpdateClient{checkErr: context.Canceled}
	service := newTestUpdateService(client)
	t.Cleanup(func() { _ = service.ServiceShutdown() })

	service.runFlow(context.Background(), true)

	status := service.GetUpdateStatus()
	if status.State != string(updater.StateIdle) {
		t.Errorf("State = %q, want idle after cancellation", status.State)
	}
	if status.Error != "" {
		t.Errorf("Error = %q, want empty after cancellation", status.Error)
	}
}

func TestCheckForUpdatesRunsInBackground(t *testing.T) {
	gate := make(chan struct{})
	client := &fakeUpdateClient{
		release:   &updater.Release{Version: "2.0.0"},
		checkGate: gate,
	}
	service := newTestUpdateService(client)
	t.Cleanup(func() { _ = service.ServiceShutdown() })

	status, err := service.CheckForUpdates()
	if err != nil {
		t.Fatalf("CheckForUpdates() error = %v", err)
	}
	if status.State != string(updater.StateChecking) {
		t.Errorf("immediate State = %q, want checking", status.State)
	}

	// A second request while a check is running must not start another flow.
	if _, err := service.CheckForUpdates(); err != nil {
		t.Fatalf("second CheckForUpdates() error = %v", err)
	}

	close(gate)

	final := waitForUpdateState(t, service, func(status UpdateStatus) bool {
		return status.State == string(updater.StateReady)
	})
	if final.LatestVersion != "2.0.0" || final.Progress != 100 {
		t.Errorf("unexpected final status: %+v", final)
	}
	if got := client.checkCalls.Load(); got != 1 {
		t.Errorf("Check calls = %d, want 1", got)
	}
	if got := client.downloadCalls.Load(); got != 1 {
		t.Errorf("DownloadAndInstall calls = %d, want 1", got)
	}
}

func TestRestartToUpdate(t *testing.T) {
	t.Run("not ready", func(t *testing.T) {
		client := &fakeUpdateClient{}
		service := newTestUpdateService(client)
		t.Cleanup(func() { _ = service.ServiceShutdown() })

		if _, err := service.RestartToUpdate(); !errors.Is(err, errUpdateNotReady) {
			t.Fatalf("RestartToUpdate() error = %v, want errUpdateNotReady", err)
		}
		if got := client.restartCalls.Load(); got != 0 {
			t.Errorf("Restart calls = %d, want 0", got)
		}
	})

	t.Run("ready", func(t *testing.T) {
		client := &fakeUpdateClient{restarted: make(chan error, 1)}
		service := newTestUpdateService(client)
		t.Cleanup(func() { _ = service.ServiceShutdown() })
		service.status.State = string(updater.StateReady)

		if _, err := service.RestartToUpdate(); err != nil {
			t.Fatalf("RestartToUpdate() error = %v", err)
		}
		select {
		case err := <-client.restarted:
			if err != nil {
				t.Errorf("Restart error = %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("Restart was not called")
		}
		if got := client.restartCalls.Load(); got != 1 {
			t.Errorf("Restart calls = %d, want 1", got)
		}
	})

	t.Run("restart failure keeps update staged", func(t *testing.T) {
		client := &fakeUpdateClient{
			restartErr: errors.New("swap failed"),
			restarted:  make(chan error, 1),
		}
		service := newTestUpdateService(client)
		t.Cleanup(func() { _ = service.ServiceShutdown() })
		service.status.State = string(updater.StateReady)

		if _, err := service.RestartToUpdate(); err != nil {
			t.Fatalf("RestartToUpdate() error = %v", err)
		}
		<-client.restarted

		status := waitForUpdateState(t, service, func(status UpdateStatus) bool {
			return status.Error == "swap failed"
		})
		if status.State != string(updater.StateReady) {
			t.Errorf("State = %q, want ready so the restart can be retried", status.State)
		}
	})
}

func TestUpdateServiceShutdownIsIdempotent(t *testing.T) {
	service := newTestUpdateService(&fakeUpdateClient{})
	if err := service.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatalf("ServiceStartup() error = %v", err)
	}
	if err := service.ServiceShutdown(); err != nil {
		t.Fatalf("first ServiceShutdown() error = %v", err)
	}
	if err := service.ServiceShutdown(); err != nil {
		t.Fatalf("second ServiceShutdown() error = %v", err)
	}

	// Checks after shutdown must not start new work.
	if _, err := service.CheckForUpdates(); err != nil {
		t.Fatalf("CheckForUpdates() after shutdown error = %v", err)
	}
	if got := service.GetUpdateStatus(); got.State != string(updater.StateIdle) {
		t.Errorf("State after shutdown = %q, want idle", got.State)
	}
}
