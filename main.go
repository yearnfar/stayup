package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/yearnfar/stayup/internal/stayup"
)

//go:embed all:frontend/dist
var assets embed.FS

// Menu bar icons: a black template image for macOS and a small colour icon for
// the other platforms.
//
//go:embed build/trayicon-template.png
var trayTemplateIcon []byte

//go:embed build/trayicon.png
var trayIcon []byte

// version is the running application version. Release builds inject the tag
// with -ldflags "-X main.version=..."; local builds fall back to this default.
var version = "0.1.0"

func init() {
	// Register the status event so the frontend gets a strongly typed payload.
	application.RegisterEvent[stayup.Status](stayup.StatusEvent)
	application.RegisterEvent[stayup.UpdateStatus](stayup.UpdateEvent)
}

func main() {
	keepAwake := stayup.NewKeepAwakeService()

	app := application.New(application.Options{
		Name:        "StayUp",
		Description: "Keep your computer awake",
		Services: []application.Service{
			application.NewService(keepAwake),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			// Closing the window leaves StayUp running in the menu bar.
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
	})

	// The updater needs the application (it emits its events through app). It
	// only becomes active on platforms with published installable artifacts.
	updates := stayup.NewUpdateService(app, version)
	app.RegisterService(application.NewService(updates))

	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:  "StayUp",
		Width:  420,
		Height: 640,
		Mac: application.MacWindow{
			InvisibleTitleBarHeight: 52,
			Backdrop:                application.MacBackdropTranslucent,
			TitleBar:                application.MacTitleBarHiddenInset,
		},
		BackgroundColour: application.NewRGB(10, 12, 18),
		URL:              "/",
	})

	// The red close button hides the window. StayUp then drops its Dock icon
	// and lives only in the menu bar until the window is reopened or the user
	// chooses Quit.
	window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		window.Hide()
		stayup.SetDockIconVisible(false)
		e.Cancel()
	})

	menuBar := stayup.NewMenuBar(app, keepAwake, updates, window, trayTemplateIcon, trayIcon)
	app.RegisterService(application.NewService(stayup.NewMenuService(menuBar)))
	app.OnShutdown(menuBar.Close)

	// Reopening the app (Finder, Dock while visible, `open`) brings the window
	// back after it was hidden.
	app.Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, func(*application.ApplicationEvent) {
		stayup.SetDockIconVisible(true)
		window.Show().Focus()
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
