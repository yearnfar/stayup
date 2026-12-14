package main

import (
	"fmt"
	"log"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// presetMinutes lists the durations available from the menu bar. Zero means
// "until stopped".
var presetMinutes = []int{15, 30, 60, 120, 0}

type menuLanguage int

const (
	menuEnglish menuLanguage = iota
	menuChinese
)

type menuCopy struct {
	idle         string
	activeUntil  string // %s = end clock, %s = remaining time
	infinite     string
	presets      [5]string
	stop         string
	watchCodex   string
	codexBusy    string
	codexWaiting string
	keepDisplay  string
	open         string
	quit         string
	errorPrefix  string
	tooltip      string // %s = status line
}

var menuCopies = map[menuLanguage]menuCopy{
	menuEnglish: {
		idle:         "Idle — computer may sleep",
		activeUntil:  "Awake until %s · %s left",
		infinite:     "Awake until stopped",
		presets:      [5]string{"15 minutes", "30 minutes", "1 hour", "2 hours", "Indefinitely"},
		stop:         "Stop",
		watchCodex:   "Watch Codex tasks",
		codexBusy:    "Following a Codex task",
		codexWaiting: "Waiting for a Codex task",
		keepDisplay:  "Keep display awake",
		open:         "Open StayUp",
		quit:         "Quit StayUp",
		errorPrefix:  "Error: ",
		tooltip:      "StayUp — %s",
	},
	menuChinese: {
		idle:         "未启用 — 电脑可以正常休眠",
		activeUntil:  "保持清醒至 %s · 剩余 %s",
		infinite:     "保持清醒，直到手动停止",
		presets:      [5]string{"15 分钟", "30 分钟", "1 小时", "2 小时", "直到手动停止"},
		stop:         "停止",
		watchCodex:   "跟随 Codex 任务",
		codexBusy:    "Codex 任务进行中，保持清醒",
		codexWaiting: "等待 Codex 任务…",
		keepDisplay:  "保持屏幕常亮",
		open:         "打开 StayUp",
		quit:         "退出 StayUp",
		errorPrefix:  "错误：",
		tooltip:      "StayUp — %s",
	},
}

// MenuService lets the frontend keep the native menu in the same language as
// the window.
type MenuService struct {
	bar *MenuBar
}

// SetLanguage updates the menu bar copy. Unknown languages fall back to
// English.
func (s *MenuService) SetLanguage(language string) {
	if s.bar != nil {
		s.bar.SetLanguage(language)
	}
}

// MenuBar owns the system tray item and the native menu used to control the
// keep-awake session without opening the window.
type MenuBar struct {
	app     *application.App
	service *KeepAwakeService
	window  application.Window

	mu          sync.Mutex
	lang        menuLanguage
	tray        *application.SystemTray
	statusItem  *application.MenuItem
	presetItems []*application.MenuItem
	stopItem    *application.MenuItem
	codexItem   *application.MenuItem
	displayItem *application.MenuItem
	openItem    *application.MenuItem
	quitItem    *application.MenuItem
	last        menuSnapshot
	closeOnce   sync.Once
	done        chan struct{}
}

// NewMenuBar creates the menu bar item and its menu. Call it before app.Run.
func NewMenuBar(app *application.App, service *KeepAwakeService, window application.Window) *MenuBar {
	bar := &MenuBar{
		app:     app,
		service: service,
		window:  window,
		lang:    menuEnglish,
		done:    make(chan struct{}),
	}

	bar.tray = app.SystemTray.New()
	bar.tray.OnClick(bar.tray.OpenMenu)

	switch runtime.GOOS {
	case "darwin":
		bar.tray.SetTemplateIcon(trayTemplateIcon)
	default:
		bar.tray.SetIcon(trayIcon)
	}

	menu := app.NewMenu()
	bar.statusItem = menu.Add("")
	bar.statusItem.SetEnabled(false)
	menu.AddSeparator()

	bar.presetItems = make([]*application.MenuItem, 0, len(presetMinutes))
	for i, minutes := range presetMinutes {
		item := menu.AddRadio(menuCopies[menuEnglish].presets[i], false)
		minutes := minutes
		item.OnClick(func(*application.Context) {
			bar.start(minutes)
		})
		bar.presetItems = append(bar.presetItems, item)
	}

	menu.AddSeparator()
	bar.stopItem = menu.Add(menuCopies[menuEnglish].stop)
	bar.stopItem.OnClick(func(*application.Context) {
		bar.stop()
	})
	bar.stopItem.SetEnabled(false)

	menu.AddSeparator()
	bar.codexItem = menu.AddCheckbox(menuCopies[menuEnglish].watchCodex, false)
	bar.codexItem.OnClick(func(ctx *application.Context) {
		bar.toggleCodexWatch(ctx.IsChecked())
	})

	menu.AddSeparator()
	bar.displayItem = menu.AddCheckbox(menuCopies[menuEnglish].keepDisplay, true)
	bar.displayItem.OnClick(func(ctx *application.Context) {
		bar.setKeepDisplay(ctx.IsChecked())
	})

	menu.AddSeparator()
	bar.openItem = menu.Add(menuCopies[menuEnglish].open)
	bar.openItem.OnClick(func(*application.Context) {
		// Coming back from the menu-bar-only state restores the Dock icon.
		setDockIconVisible(true)
		bar.window.Show().Focus()
	})
	bar.quitItem = menu.Add(menuCopies[menuEnglish].quit)
	bar.quitItem.OnClick(func(*application.Context) {
		bar.app.Quit()
	})

	bar.tray.SetMenu(menu)
	bar.refresh()

	go bar.tick()

	return bar
}

// Close stops the menu refresh loop.
func (b *MenuBar) Close() {
	b.closeOnce.Do(func() {
		close(b.done)
	})
}

// SetLanguage switches the native menu between English and Chinese.
func (b *MenuBar) SetLanguage(language string) {
	lang := menuLanguageFor(language)

	b.mu.Lock()
	defer b.mu.Unlock()
	if b.lang == lang {
		return
	}
	b.lang = lang

	text := menuCopies[lang]
	for i, item := range b.presetItems {
		item.SetLabel(text.presets[i])
	}
	b.stopItem.SetLabel(text.stop)
	b.codexItem.SetLabel(text.watchCodex)
	b.displayItem.SetLabel(text.keepDisplay)
	b.openItem.SetLabel(text.open)
	b.quitItem.SetLabel(text.quit)

	b.refreshLocked()
}

func (b *MenuBar) start(minutes int) {
	status := b.service.GetStatus()
	if _, err := b.service.Start(minutes, status.KeepDisplayAwake); err != nil {
		log.Printf("stayup: start from menu: %v", err)
	}
	b.refresh()
}

// toggleCodexWatch arms or disarms the Codex log watcher from the menu.
func (b *MenuBar) toggleCodexWatch(checked bool) {
	if !checked {
		b.stop()
		return
	}
	status := b.service.GetStatus()
	if _, err := b.service.StartCodexWatch(status.KeepDisplayAwake); err != nil {
		log.Printf("stayup: watch codex from menu: %v", err)
	}
	b.refresh()
}

func (b *MenuBar) stop() {
	if _, err := b.service.Stop(); err != nil {
		log.Printf("stayup: stop from menu: %v", err)
	}
	b.refresh()
}

func (b *MenuBar) setKeepDisplay(keepDisplay bool) {
	if _, err := b.service.SetKeepDisplayAwake(keepDisplay); err != nil {
		log.Printf("stayup: update display setting from menu: %v", err)
	}
	b.refresh()
}

func (b *MenuBar) tick() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-b.done:
			return
		case <-ticker.C:
			// Menu items are AppKit objects, so every refresh must run on the
			// main thread. InvokeSync also keeps a menu click callback from
			// racing a periodic refresh.
			application.InvokeSync(b.refresh)
		}
	}
}

func (b *MenuBar) refresh() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.refreshLocked()
}

// menuSnapshot is everything the native menu displays for one Status value.
// Keeping it separate from the AppKit objects makes the menu logic testable.
type menuSnapshot struct {
	header             string
	trayLabel          string
	tooltip            string
	stopEnabled        bool
	codexChecked       bool
	keepDisplayChecked bool
	checkedPreset      int // index into presetMinutes, -1 when none applies
}

func snapshotFor(status Status, lang menuLanguage) menuSnapshot {
	text := menuCopies[lang]
	header := menuHeader(status, text)
	snapshot := menuSnapshot{
		header:             header,
		tooltip:            fmt.Sprintf(text.tooltip, header),
		stopEnabled:        status.Active || status.Watching,
		codexChecked:       status.Mode == modeCodex,
		keepDisplayChecked: status.KeepDisplayAwake,
		checkedPreset:      -1,
	}

	if status.Mode == modeCodex {
		if status.CodexBusy {
			snapshot.trayLabel = "∞"
		} else {
			snapshot.trayLabel = "◎"
		}
	} else if status.Active {
		if status.Infinite {
			snapshot.trayLabel = "∞"
		} else {
			snapshot.trayLabel = formatTrayTime(status.RemainingSeconds)
		}
	}

	if status.Active && status.Mode != modeCodex {
		for i, minutes := range presetMinutes {
			if status.Infinite {
				if minutes == 0 {
					snapshot.checkedPreset = i
				}
			} else if minutes > 0 && status.DurationSeconds == minutes*60 {
				snapshot.checkedPreset = i
			}
		}
	}

	return snapshot
}

// refreshLocked updates the native menu to match the current session. Callers
// must hold b.mu. It only touches AppKit objects when a value actually changed
// so the once-per-second countdown does not rebuild the whole menu.
func (b *MenuBar) refreshLocked() {
	snapshot := snapshotFor(b.service.GetStatus(), b.lang)
	if b.tray == nil || b.statusItem == nil {
		// Unit tests exercise the handlers without a native tray.
		b.last = snapshot
		return
	}

	if snapshot.header != b.last.header {
		b.statusItem.SetLabel(snapshot.header)
	}
	if snapshot.stopEnabled != b.last.stopEnabled {
		b.stopItem.SetEnabled(snapshot.stopEnabled)
	}
	if snapshot.codexChecked != b.last.codexChecked {
		b.codexItem.SetChecked(snapshot.codexChecked)
	}
	if snapshot.keepDisplayChecked != b.last.keepDisplayChecked {
		b.displayItem.SetChecked(snapshot.keepDisplayChecked)
	}
	if snapshot.checkedPreset != b.last.checkedPreset {
		for _, item := range b.presetItems {
			item.SetChecked(false)
		}
		if snapshot.checkedPreset >= 0 {
			b.presetItems[snapshot.checkedPreset].SetChecked(true)
		}
	}
	if snapshot.trayLabel != b.last.trayLabel {
		b.tray.SetLabel(snapshot.trayLabel)
	}
	if snapshot.tooltip != b.last.tooltip {
		b.tray.SetTooltip(snapshot.tooltip)
	}

	b.last = snapshot
}

func menuLanguageFor(language string) menuLanguage {
	if strings.HasPrefix(strings.ToLower(language), "zh") {
		return menuChinese
	}
	return menuEnglish
}

// formatTrayTime renders a countdown for the menu bar: m:ss below an hour and
// h:mm:ss above it. Seconds are always shown so the menu bar stays live.
func formatTrayTime(seconds int) string {
	if seconds < 0 {
		seconds = 0
	}
	h := seconds / 3600
	m := (seconds % 3600) / 60
	s := seconds % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}

func formatEndsAt(endsAt string) string {
	t, err := time.Parse(time.RFC3339Nano, endsAt)
	if err != nil {
		return "--:--"
	}
	return t.Format("15:04")
}

func menuHeader(status Status, text menuCopy) string {
	if status.Error != "" {
		return text.errorPrefix + status.Error
	}
	if status.Mode == modeCodex {
		if status.CodexBusy {
			return text.codexBusy
		}
		return text.codexWaiting
	}
	if !status.Active {
		return text.idle
	}
	if status.Infinite {
		return text.infinite
	}
	return fmt.Sprintf(text.activeUntil, formatEndsAt(status.EndsAt), formatTrayTime(status.RemainingSeconds))
}
