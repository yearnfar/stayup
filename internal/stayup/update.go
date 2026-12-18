package stayup

import (
	"context"
	"errors"
	"log"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/updater"
	"github.com/wailsapp/wails/v3/pkg/updater/providers/github"
)

// UpdateEvent is the name of the event emitted whenever the updater state
// changes (new release found, download progress, update ready, error...).
const UpdateEvent = "stayup:update"

// updateRepository is the GitHub repository that publishes StayUp releases.
const updateRepository = "yearnfar/stayup"

// updateChecksumAsset is the release asset holding SHA-256 digests for the
// published archives. The updater verifies the download against it while the
// bytes stream to disk.
const updateChecksumAsset = "SHA256SUMS"

// Update timing. The first check runs shortly after launch so startup stays
// fast; later checks run a few times per day in the background.
const (
	updateStartupDelay  = 5 * time.Second
	updateCheckInterval = 6 * time.Hour
)

// errUpdateNotReady is returned when RestartToUpdate is called before an
// update has been downloaded and staged.
var errUpdateNotReady = errors.New("stayup: no update is ready to install")

// UpdateStatus is a snapshot of the updater, safe to send to the frontend and
// the menu bar. State mirrors the framework updater states
// ("idle", "checking", "up-to-date", "available", "downloading", "verifying",
// "installing", "ready", "error").
type UpdateStatus struct {
	CurrentVersion string `json:"currentVersion"`
	LatestVersion  string `json:"latestVersion"`
	State          string `json:"state"`
	Supported      bool   `json:"supported"`
	Progress       int    `json:"progress"` // 0-100 while downloading
	ReleaseNotes   string `json:"releaseNotes"`
	PublishedAt    string `json:"publishedAt"` // RFC3339, empty when unknown
	Error          string `json:"error"`
}

// updateClient is the slice of *updater.Updater that the service drives. It
// exists so tests can exercise the state machine without touching the network.
type updateClient interface {
	Check(ctx context.Context) (*updater.Release, error)
	DownloadAndInstall(ctx context.Context) error
	Restart(ctx context.Context) error
}

// UpdateService owns the update lifecycle: it checks GitHub Releases in the
// background, downloads and verifies new versions, and restarts into them when
// the user asks. It is exposed to the frontend by Wails.
type UpdateService struct {
	app    *application.App
	client updateClient

	mu          sync.Mutex
	status      UpdateStatus
	ctx         context.Context
	cancel      context.CancelFunc
	wg          sync.WaitGroup
	started     bool
	closed      bool
	restarting  bool
	unsubscribe []func()
}

// NewUpdateService configures the Wails updater and returns the service that
// drives it. Update failures never prevent the app from starting: when the
// updater cannot be configured the service reports Supported=false.
func NewUpdateService(app *application.App, version string) *UpdateService {
	ctx, cancel := context.WithCancel(context.Background())
	service := &UpdateService{
		app:    app,
		ctx:    ctx,
		cancel: cancel,
		status: UpdateStatus{
			CurrentVersion: strings.TrimPrefix(strings.TrimSpace(version), "v"),
			State:          string(updater.StateIdle),
		},
	}

	if app == nil || app.Updater == nil {
		return service
	}
	if !updateSupportedPlatform(runtime.GOOS) {
		return service
	}

	provider, err := github.New(github.Config{
		Repository:    updateRepository,
		ChecksumAsset: updateChecksumAsset,
		AssetMatcher:  stayupAssetMatcher,
	})
	if err != nil {
		log.Printf("stayup: updater disabled: %v", err)
		return service
	}

	// CheckInterval stays zero: this service schedules its own checks so it can
	// keep its own status (and the menu bar) in sync.
	if err := app.Updater.Init(updater.Config{
		CurrentVersion: service.status.CurrentVersion,
		Providers:      []updater.Provider{provider},
		Window:         updater.WindowNone,
	}); err != nil {
		log.Printf("stayup: updater disabled: %v", err)
		return service
	}

	service.client = app.Updater
	service.status.Supported = true
	return service
}

// updateSupportedPlatform reports whether StayUp publishes installable
// artifacts for this platform. Only macOS currently ships a release archive.
func updateSupportedPlatform(goos string) bool {
	return goos == "darwin"
}

// GetUpdateStatus returns the current updater state.
func (s *UpdateService) GetUpdateStatus() UpdateStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

// CheckForUpdates starts a manual check in the background and returns
// immediately with the updated status. Any newer release is downloaded and
// verified automatically; installing waits for the user to restart.
func (s *UpdateService) CheckForUpdates() (UpdateStatus, error) {
	s.trigger(true)
	return s.GetUpdateStatus(), nil
}

// RestartToUpdate hands the staged update to the updater's swap helper, which
// replaces the app once this process exits and relaunches it. The helper work
// happens off the caller's thread because spawning it blocks.
func (s *UpdateService) RestartToUpdate() (UpdateStatus, error) {
	s.mu.Lock()
	status := s.status
	if s.closed || s.client == nil || status.State != string(updater.StateReady) {
		s.mu.Unlock()
		return status, errUpdateNotReady
	}
	if s.restarting {
		s.mu.Unlock()
		return status, nil
	}
	s.restarting = true
	s.mu.Unlock()

	// Deliberately not tracked by s.wg: Restart blocks in app.Quit() until the
	// shutdown sequence (which waits on s.wg) has finished, so waiting for this
	// goroutine would deadlock.
	go func() {
		err := s.client.Restart(context.Background())

		s.mu.Lock()
		s.restarting = false
		closed := s.closed
		s.mu.Unlock()

		if err != nil && !closed {
			// Keep the staged update so the user can simply retry the restart.
			s.set(func(status *UpdateStatus) {
				status.Error = err.Error()
			})
		}
	}()

	return status, nil
}

// ServiceStartup subscribes to the updater's progress events and schedules the
// background checks.
func (s *UpdateService) ServiceStartup(_ context.Context, _ application.ServiceOptions) error {
	s.mu.Lock()
	if s.started || s.closed {
		s.mu.Unlock()
		return nil
	}
	s.started = true
	supported := s.status.Supported
	s.mu.Unlock()

	s.subscribe()

	if supported {
		s.mu.Lock()
		s.wg.Add(1)
		s.mu.Unlock()
		go s.autoLoop()
	}
	return nil
}

// ServiceShutdown stops the background checks and drops the updater event
// subscriptions. It is safe to call more than once.
func (s *UpdateService) ServiceShutdown() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	cancel := s.cancel
	unsubscribe := s.unsubscribe
	s.unsubscribe = nil
	s.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	for _, off := range unsubscribe {
		off()
	}
	s.wg.Wait()
	return nil
}

// subscribe mirrors the updater's download stages into the service status.
// Updater events arrive through an async mailbox, so they only ever move the
// status forward: a late event can never undo a stage we already reached.
func (s *UpdateService) subscribe() {
	if s.app == nil {
		return
	}

	register := func(name string, callback func(*application.CustomEvent)) {
		off := s.app.Event.On(name, callback)
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			off()
			return
		}
		s.unsubscribe = append(s.unsubscribe, off)
		s.mu.Unlock()
	}

	register(updater.EventDownloadProgress, func(event *application.CustomEvent) {
		switch progress := event.Data.(type) {
		case updater.Progress:
			s.applyProgress(progress)
		case *updater.Progress:
			if progress != nil {
				s.applyProgress(*progress)
			}
		}
	})
	register(updater.EventVerifying, func(*application.CustomEvent) {
		s.advance(updater.StateVerifying)
	})
	register(updater.EventInstalling, func(*application.CustomEvent) {
		s.advance(updater.StateInstalling)
	})
}

func (s *UpdateService) autoLoop() {
	defer s.wg.Done()

	timer := time.NewTimer(updateStartupDelay)
	defer timer.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-timer.C:
			s.trigger(false)
			timer.Reset(updateCheckInterval)
		}
	}
}

// trigger starts a check in the background. It is a no-op while another check
// or download is in flight, or once the service is shutting down.
func (s *UpdateService) trigger(manual bool) {
	s.mu.Lock()
	if s.closed || !s.status.Supported || s.client == nil || updateFlowActive(s.status.State) {
		s.mu.Unlock()
		return
	}
	s.status.State = string(updater.StateChecking)
	s.status.Error = ""
	status := s.status
	s.wg.Add(1)
	s.mu.Unlock()

	s.emit(status)

	go func() {
		defer s.wg.Done()
		s.runFlow(s.ctx, manual)
	}()
}

// runFlow checks for a release, downloads and stages it, and leaves the status
// at "ready" for the user to restart into.
func (s *UpdateService) runFlow(ctx context.Context, manual bool) {
	release, err := s.client.Check(ctx)
	if err != nil {
		s.fail(err, manual)
		return
	}
	if release == nil {
		s.set(func(status *UpdateStatus) {
			status.State = string(updater.StateUpToDate)
			status.Error = ""
			status.Progress = 0
		})
		return
	}

	s.set(func(status *UpdateStatus) {
		status.LatestVersion = release.Version
		status.ReleaseNotes = release.Notes
		status.PublishedAt = ""
		if !release.PublishedAt.IsZero() {
			status.PublishedAt = release.PublishedAt.UTC().Format(time.RFC3339)
		}
		status.State = string(updater.StateDownloading)
		status.Progress = 0
		status.Error = ""
	})

	if err := s.client.DownloadAndInstall(ctx); err != nil {
		s.fail(err, manual)
		return
	}

	s.set(func(status *UpdateStatus) {
		status.State = string(updater.StateReady)
		status.Progress = 100
		status.Error = ""
	})
}

// fail records an update failure. Manual checks surface the error; automatic
// background checks stay silent so a flaky network never nags the user.
func (s *UpdateService) fail(err error, manual bool) {
	if manual && !errors.Is(err, context.Canceled) {
		message := err.Error()
		s.set(func(status *UpdateStatus) {
			status.State = string(updater.StateError)
			status.Error = message
			status.Progress = 0
		})
		return
	}
	s.set(func(status *UpdateStatus) {
		status.State = string(updater.StateIdle)
		status.Error = ""
		status.Progress = 0
	})
}

func (s *UpdateService) applyProgress(progress updater.Progress) {
	percent := updateProgressPercent(progress.Written, progress.Total)

	s.mu.Lock()
	if s.closed || updater.State(s.status.State) != updater.StateDownloading || s.status.Progress == percent {
		s.mu.Unlock()
		return
	}
	s.status.Progress = percent
	status := s.status
	s.mu.Unlock()

	s.emit(status)
}

func (s *UpdateService) advance(next updater.State) {
	s.mu.Lock()
	if s.closed || !updateStateAdvances(updater.State(s.status.State), next) {
		s.mu.Unlock()
		return
	}
	s.status.State = string(next)
	if next == updater.StateVerifying {
		s.status.Progress = 100
	}
	status := s.status
	s.mu.Unlock()

	s.emit(status)
}

// set applies a mutation to the status and emits an event when it changed.
func (s *UpdateService) set(mutate func(*UpdateStatus)) {
	s.mu.Lock()
	before := s.status
	mutate(&s.status)
	after := s.status
	closed := s.closed
	s.mu.Unlock()

	if after != before && !closed {
		s.emit(after)
	}
}

func (s *UpdateService) emit(status UpdateStatus) {
	if s.app == nil {
		return
	}
	s.app.Event.Emit(UpdateEvent, status)
}

// updateFlowActive reports whether a check, download, or restart hand-off is
// already in progress.
func updateFlowActive(state string) bool {
	switch updater.State(state) {
	case updater.StateChecking,
		updater.StateAvailable,
		updater.StateDownloading,
		updater.StateVerifying,
		updater.StateInstalling,
		updater.StateReady:
		return true
	}
	return false
}

// updateStateAdvances reports whether next is a later stage of the download
// already in flight. Events arrive asynchronously, so this keeps a late
// "verifying" event from overwriting a "ready" status.
func updateStateAdvances(current, next updater.State) bool {
	return stateRank(current) >= stateRank(updater.StateDownloading) &&
		stateRank(current) < stateRank(updater.StateReady) &&
		stateRank(next) > stateRank(current)
}

func stateRank(state updater.State) int {
	switch state {
	case updater.StateIdle:
		return 0
	case updater.StateChecking:
		return 1
	case updater.StateAvailable:
		return 2
	case updater.StateDownloading:
		return 3
	case updater.StateVerifying:
		return 4
	case updater.StateInstalling:
		return 5
	case updater.StateReady:
		return 6
	default:
		return 0
	}
}

// updateProgressPercent turns downloaded/total byte counts into 0-100. A
// missing total (unknown length) reports 0 rather than a bogus percentage.
func updateProgressPercent(written, total int64) int {
	if written <= 0 || total <= 0 {
		return 0
	}
	if written >= total {
		return 100
	}
	return int(written * 100 / total)
}

// formatUpdateVersion renders a release version for display, prefixing it with
// "v" unless it already carries one or is empty.
func formatUpdateVersion(version string) string {
	version = strings.TrimSpace(version)
	if version == "" {
		return ""
	}
	if strings.HasPrefix(version, "v") || strings.HasPrefix(version, "V") {
		return version
	}
	return "v" + version
}

// stayupAssetMatcher picks the release asset for the running platform.
//
// macOS ships one universal archive (`stayup-darwin-universal.zip`) containing
// both arm64 and amd64 slices, so the framework's default matcher — which
// requires the concrete GOARCH in the filename — never matches it. Other
// platforms fall back to the default heuristics if archives are published
// later.
func stayupAssetMatcher(req updater.CheckRequest, assets []github.ReleaseAsset) int {
	if strings.EqualFold(req.Platform, "darwin") {
		for i, asset := range assets {
			name := strings.ToLower(asset.Name)
			if !strings.HasSuffix(name, ".zip") {
				continue
			}
			if strings.Contains(name, "darwin") && strings.Contains(name, "universal") {
				return i
			}
		}
		return -1
	}
	return github.DefaultAssetMatcher(req, assets)
}

// compile-time guard: *updater.Updater satisfies updateClient.
var _ updateClient = (*updater.Updater)(nil)
