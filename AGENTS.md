# AGENTS.md

Guidance for coding agents working in this repository.

## Project

**StayUp** is a small desktop app that keeps the computer awake. It is built with
Go + [Wails v3](https://v3.wails.io) and a Svelte 5 (TypeScript) frontend.

The app is a single window with:

- a big power dial that starts/stops a keep-awake session,
- duration presets (15m / 30m / 1h / 2h / indefinitely),
- a "keep display awake" switch,
- a live countdown driven by a backend-provided `endsAt` timestamp,
- a menu bar item that can start/stop sessions, choose a duration, toggle the
  display setting, and show the live countdown without opening the window,
- an optional "follow Codex" mode that tracks recent rollout logs under
  `~/.codex/sessions` and holds the sleep assertion only while a turn runs.

## Layout

```
main.go                     Wails app setup, window options, event registration
keepawake.go                KeepAwakeService: session state, timers, events (exposed to JS)
menubar.go                  SystemTray + native menu, localised labels, live countdown
menubar_test.go             Menu label/language/formatting tests
keepawake_test.go           Service tests (spawns the real platform keeper)
internal/codexwatch/        Tail Codex rollout logs to detect a running turn
internal/power/             Per-OS sleep prevention
  power.go                  Keeper interface
  power_darwin.go           caffeinate -i [-d] -w <pid>
  power_windows.go          SetThreadExecutionState on a locked OS thread
  power_linux.go            systemd-inhibit --what=idle:sleep
  power_other.go            Unsupported-platform stub
frontend/                   Svelte + Vite frontend
  src/App.svelte            Entire UI
  src/i18n.ts               English + Chinese copy
  public/style.css          All styling (no CSS framework)
  bindings/                 Generated Wails bindings — do not edit by hand
build/                      Wails build assets + Taskfiles
  trayicon-template.png     macOS menu bar template icon
  trayicon.png              Windows/Linux tray icon
```

## Commands

```bash
go test ./...                        # Go tests
cd frontend && npm run check         # svelte-check (0 errors expected)
cd frontend && npm run build         # build frontend/dist (embedded by Go)
wails3 build                         # production build -> bin/stayup
wails3 package                       # .app bundle -> bin/stayup.app
wails3 dev                           # hot-reload dev mode (Vite on port 9245)
```

Builds that invoke the Go toolchain may need access to `~/Library/Caches/go-build`
outside the sandbox; if `wails3 build` fails with "operation not permitted" on
cache files, rerun it with elevated permissions rather than changing code.

## Icons

`build/appicon.png` is the 1024x1024 RGBA source for the macOS `.icns` and
Windows `.ico`. After replacing it, regenerate the platform icons from `build/`:

```bash
wails3 generate icons -input appicon.png -macfilename darwin/icons.icns -windowsfilename windows/icon.ico
```

The bundle uses `icons.icns` through `CFBundleIconFile`. Do not reintroduce
`Assets.car` or `CFBundleIconName` unless the project also gains a matching Icon
Composer `.icon` source, because macOS will prefer that asset over `icons.icns`.

## Conventions

- Go: standard `gofmt`; keep exported service methods small and thread-safe.
- `KeepAwakeService` is bound to the frontend. Every exported method shows up in
  the generated bindings; avoid exporting helpers that should not be callable
  from JS. Methods must return `(Status, error)` where failures are possible.
- Status changes must be emitted on the `stayup:status` event (see `StatusEvent`)
  so the UI stays in sync. Update `Status` in `keepawake.go`, then regenerate
  bindings with `wails3 generate bindings` — never edit `frontend/bindings/`.
- The frontend treats `endsAt` (RFC3339) as the source of truth for the
  countdown; the backend auto-stops and emits when the timer fires.
- Closing the main window hides it; StayUp keeps running in the menu bar and
  drops out of the Dock (`NSApplicationActivationPolicyAccessory`) until the
  window is reopened from the menu bar. Quit from the menu bar (or ⌘Q while the
  app is active), not by closing the window.
- Menu bar refreshes run through `application.InvokeSync`; AppKit menu items
  must be mutated on the main thread. `snapshotFor` holds the pure menu state
  logic so it can be unit tested without a native tray.
- UI copy is dark theme with subtle motion. Keep the window at 420x640 and
  remember the macOS title bar is hidden: leave top padding in `.shell`.
- All user-facing strings live in `frontend/src/i18n.ts` with both `en` and
  `zh` dictionaries. When adding copy, update both languages. English captions
  use the `{platform}` placeholder; Chinese copy is written without it. The
  chosen language is persisted in `localStorage` and defaults to the system
  language.
- No CSS framework. All styles live in `frontend/public/style.css`.

## Platform notes

- macOS: uses `/usr/bin/caffeinate`; `-w <pid>` guarantees the helper exits if
  StayUp crashes. `-d` is only added when display sleep prevention is requested.
- Windows: `SetThreadExecutionState` is per-thread, so the keeper pins a
  goroutine to an OS thread with `runtime.LockOSThread` until the session ends.
- Linux: requires `systemd-inhibit`; display sleep is managed by the desktop
  environment and is not blocked by the app.
- The sleep assertion must be released in `ServiceShutdown` so quitting the app
  never leaves the machine stuck awake.

## Testing

Run `go test ./...` after backend changes. The tests start real keep-awake
sessions (macOS spawns `caffeinate`), so they verify the platform keeper too.
For UI changes run `npm run check` and verify the window manually with
`wails3 dev` or by launching `bin/stayup.app`.
