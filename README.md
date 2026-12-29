<img src="assets/icon.svg" width="64" height="64" alt="">

# Ultrakey

> [!WARNING]
> **Ultrakey is deprecated and no longer maintained.** Use
> [Switchblade](https://anoma.ly/switchblade/) and its **Hyperkey** setting
> instead.

Hold Caps Lock and press a key to add a modifier chord to shortcuts bound in
other apps. One small FOSS desktop utility: a shared Go core and native input
adapters, with one tray/menu bar menu and a local status/control path.

**Status: implementation preview — hardware validation has not been run.**
Deterministic tests, native macOS build/package, and Windows/Linux cross-builds
are the current evidence. Do not treat this build as release-ready until the
matrix in [`docs/validation.md`](docs/validation.md) passes on real hardware.
The name is a working name; the macOS bundle ID `dev.ultrakey.preview` is
provisional until public naming is confirmed.

## Behavior

- **Hold Caps Lock + a key:** the focused app receives its shortcut chord. No
  shortcut definitions live in Ultrakey. Default chords:
  - macOS: Ctrl+Option+Shift+Command
  - Linux: Ctrl+Alt+Shift+Super
  - Windows: Ctrl+Alt+Shift (Win is deliberately omitted to avoid the
    documented full-chord Office Key; no registry workaround or alternate
    Windows profile)
- **Tap Caps Lock alone:** sends Escape on release by default; choose Caps Lock
  in Tap action or `ultrakey tap capslock` to toggle Caps Lock instead. Both
  options are selectable by default.
- **Tray menu (one menu):** status, Pause/Resume (Retry on setup error),
  Tap action, Launch at login (off by default), Quit. Errors such as missing
  Accessibility permission or a missing input device stay visible even when
  remapping cannot start.
- **Local control (works without a visible tray on Linux):**
  `ultrakey status`, `pause`, `resume`, `restore`, `tap escape|capslock`,
  `login on|off|status`.
- **macOS permission wizard:** when Accessibility (or Input Monitoring) is
  missing, Ultrakey opens the matching System Settings pane and a floating
  window with a draggable app icon. Drag Ultrakey into the list, switch it on,
  and remapping starts automatically (polled every 250 ms).
- **Developer debug menu:** dev builds (`mise run dev`, version `dev`, or
  `ULTRAKEY_DEBUG=1`) add a `Developer` submenu showing live state, backend
  details, engine state/owned modifiers, permissions, wizard status, settings,
  login item, device, process, paths, and adapter internals. Headless:
  `ultrakey debug --json` or `mise run debug` (queries a running instance or
  prints local state).
- **No** network, telemetry, key logs, typed-text capture, clipboard access,
  automatic updates, macros, layers, app launcher, per-app bindings, shortcuts
  editor, pointer gestures, Electron/WebView, driver, kernel extension, or
  elevation.

See [`docs/architecture.md`](docs/architecture.md) for the engine contract,
reset/failure reconciliation, and backend boundary.

## Tray menu preview

Headless-rendered previews of the native menu contract (not OS chrome captures;
see [`docs/ui.md`](docs/ui.md)):

| Running | Paused | Permission error |
| --- | --- | --- |
| ![Running](docs/screenshots/tray-running-light.png) | ![Paused](docs/screenshots/tray-paused-light.png) | ![Error](docs/screenshots/tray-error-light.png) |

macOS permission wizard previews:
[Accessibility](docs/screenshots/macos-accessibility-wizard-light.png),
[Input Monitoring (dark)](docs/screenshots/macos-input-monitoring-wizard-dark.png).

More: [`tray-submenu-light.png`](docs/screenshots/tray-submenu-light.png),
[`tray-caps-tap-light.png`](docs/screenshots/tray-caps-tap-light.png),
[`tray-running-dark.png`](docs/screenshots/tray-running-dark.png).

## Build and run

Prerequisites: [mise](https://mise.jdx.dev/); macOS also needs Xcode Command
Line Tools/SDK for cgo. Linux and Windows builds are pure Go (no GTK required;
Linux tray uses D-Bus StatusNotifierItem).

```sh
mise trust mise.toml
mise install
mise run dev        # build and start the app (macOS: ad-hoc .app bundle)
mise run debug      # headless JSON internals snapshot (works with/without app)
mise run check      # gofmt check + go vet + go test, no device access
mise run build      # builds ./ultrakey
mise run package    # native artifact in dist/
mise run smoke      # explicit opt-in only; requires ULTRAKEY_SMOKE=1
```

Same task names on macOS, Linux, and Windows; CI runs `check`, `build`, and
`package` on native runners. See [`docs/development.md`](docs/development.md).

```sh
./ultrakey [run] [--device /dev/input/eventN] [--no-tray]
./ultrakey status | pause | resume | restore
./ultrakey tap escape|capslock
./ultrakey login on|off|status
./ultrakey debug [--json]
```

`mise install` never installs a login item, requests permissions, or grabs a
keyboard.

## Platform notes and undo

- [Windows](docs/platform/windows.md) — native Go WH_KEYBOARD_LL hook +
  SendInput, per-user Run key for launch at login, no driver/elevation.
- [macOS](docs/platform/macos.md) — temporary HID Caps Lock→F19 UserKeyMapping
  + cgo CoreGraphics event tap flags mode (Hyperkey-style), Accessibility
  permission, SMAppService launch at login, no driver/kernel extension.
  Signed/notarized release packaging is release-job-only.
- [Linux](docs/platform/linux.md) — evdev grab of one selected keyboard +
  uinput virtual keyboard, XDG autostart, D-Bus tray with local CLI fallback,
  explicit device permission model (preview; no broad group/world access).

Undo paths: tray Quit, `ultrakey restore`, `ultrakey login off`, and
per-platform steps in the docs above.

## Docs

- [`site/`](site/) — user documentation site (Astro Starlight, t128n design
  language): install, setup per platform, usage, CLI and files reference.
  `cd site && mise run dev`.
- [`docs/architecture.md`](docs/architecture.md) — engine, adapter, control,
  security/privacy invariants
- [`docs/validation.md`](docs/validation.md) — required hardware/OS matrix,
  release checklist, current evidence (hardware NOT RUN)
- [`docs/development.md`](docs/development.md) — tasks, testing, packaging,
  signing secrets, screenshots
- [`docs/ui.md`](docs/ui.md) — menu contract, copy, headless screenshots
- [`docs/licenses.md`](docs/licenses.md) — dependency licenses; original code
  is MIT (`LICENSE`)

## Layout

- `cmd/ultrakey` — composition root, CLI, OS adapter selection
- `internal/engine` — pure deterministic Caps Lock state machine
- `internal/backend` — adapter API; `fake`, `windows`, `macOS (darwin)`, `linux`
- `internal/settings` — atomic per-user options
- `internal/desktop` — controller, tray menu, local control server/client,
  single-instance lock, launch-at-login
- `assets`, `packaging`, `tools`, `docs/ui`
