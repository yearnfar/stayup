// Package power keeps the host machine from going to sleep while a keep-awake
// session is active. Each supported platform provides a Keeper implementation;
// the rest of the application only depends on this interface.
package power

// Keeper holds an operating-system sleep assertion until Stop is called.
type Keeper interface {
	// Start begins preventing the system from going idle. When keepDisplay is
	// true the display is kept awake as well (where the platform supports it).
	// Start is a no-op if a session is already running.
	Start(keepDisplay bool) error
	// Stop releases the assertion. It is safe to call when not running.
	Stop() error
}
