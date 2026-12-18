//go:build darwin

package stayup

import (
	"github.com/ebitengine/purego/objc"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// NSApplicationActivationPolicy values from AppKit.
const (
	activationPolicyRegular   = 0
	activationPolicyAccessory = 1
)

// SetDockIconVisible switches StayUp between a regular app (Dock icon plus a
// normal app menu) and a menu-bar-only accessory app. Accessory apps keep
// their system tray item but disappear from the Dock and ⌘-Tab, which is the
// state StayUp stays in while its window is hidden.
func SetDockIconVisible(visible bool) {
	application.InvokeSync(func() {
		nsapp := objc.ID(objc.GetClass("NSApplication")).Send(objc.RegisterName("sharedApplication"))
		if nsapp == 0 {
			return
		}
		policy := activationPolicyAccessory
		if visible {
			policy = activationPolicyRegular
		}
		nsapp.Send(objc.RegisterName("setActivationPolicy:"), policy)
		if visible {
			nsapp.Send(objc.RegisterName("activateIgnoringOtherApps:"), true)
		}
	})
}
