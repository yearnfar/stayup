//go:build !darwin

package stayup

// SetDockIconVisible is a no-op outside macOS: Windows and Linux keep their
// regular taskbar behaviour when the window is hidden.
func SetDockIconVisible(bool) {}
