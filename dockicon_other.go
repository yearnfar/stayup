//go:build !darwin

package main

// setDockIconVisible is a no-op outside macOS: Windows and Linux keep their
// regular taskbar behaviour when the window is hidden.
func setDockIconVisible(bool) {}
