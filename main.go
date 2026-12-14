package main

import (
	"embed"
	"log"
	"os"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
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

func init() {
	// Register the status event so the frontend gets a strongly typed payload.
	application.RegisterEvent[Status](StatusEvent)
}

func main() {
	keepAwake := NewKeepAwakeService()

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
		setDockIconVisible(false)
		e.Cancel()
	})

	menuBar := NewMenuBar(app, keepAwake, window)
	app.RegisterService(application.NewService(&MenuService{bar: menuBar}))
	app.OnShutdown(menuBar.Close)

	// Reopening the app (Finder, Dock while visible, `open`) brings the window
	// back after it was hidden.
	app.Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, func(*application.ApplicationEvent) {
		setDockIconVisible(true)
		window.Show().Focus()
	})

	// TEMP smoke test
	if os.Getenv("STAYUP_SMOKE_TEST") != "" {
		go func() {
			time.Sleep(4 * time.Second)
			window.Hide()
			setDockIconVisible(false)
			log.Println("smoke: switched to accessory policy")
		}()
	}

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
