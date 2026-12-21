# Development

## Prerequisites

- [mise](https://mise.jdx.dev/) (pins Go `1.27.4` in `mise.toml`/`mise.lock`)
- `go.mod` declares language version `1.27.4`; `GOTOOLCHAIN=local` prevents
  toolchain auto-downloads.
- macOS builds use cgo with Xcode Command Line Tools/SDK and Apple frameworks
  (Cocoa, CoreGraphics, ApplicationServices, ServiceManagement, Foundation).
  Documented here rather than installed by mise.
- Linux builds are pure Go (`CGO_ENABLED=0` works): uinput/evdev via
  `golang.org/x/sys/unix`; tray uses D-Bus StatusNotifierItem via
  `fyne.io/systray`/`godbus`, with no GTK dependency.
- Windows builds are pure Go using `golang.org/x/sys/windows`.

`mise install` only installs the pinned Go toolchain. It never installs a
login item, requests permissions, or grabs a keyboard.

## Tasks

Run from the repository root; identical task names on all target OSes:

```sh
mise trust mise.toml
mise install
mise run dev        # build and start the app in development mode
mise run debug      # headless JSON debug snapshot (local or running instance)
mise run check      # fmt + vet + test, no device access
mise run build      # go build -trimpath ./cmd/ultrakey
mise run fmt        # portable go/format check (tools/fmtcheck)
mise run vet
mise run test
mise run package    # native artifact in dist/ (unsigned unless release vars set)
mise run smoke      # explicit opt-in real-device lifecycle smoke; requires ULTRAKEY_SMOKE=1
```

CI (`.github/workflows/ci.yml`) runs the same `mise run check`, `build`, and
`package` on Ubuntu, Windows, and macOS runners. Signing secrets are never
present in CI tests or in the repository.

## Running locally

```sh
mise run build
./ultrakey [run] [--device /dev/input/eventN] [--no-tray]
./ultrakey status
./ultrakey pause
./ultrakey resume
./ultrakey restore
./ultrakey tap escape|capslock
./ultrakey login on|off|status
./ultrakey version
```

- `mise run dev` stops any running Ultrakey dev instance first (via the
  per-user instance lock PID, SIGTERM on Unix), then builds and starts the app:
  on macOS it builds an ad-hoc signed `dist/Ultrakey.app` and opens it; when
  Accessibility is missing, the app
  opens System Settings and the draggable-icon wizard automatically (drag
  Ultrakey into the list, switch it on; it retries within ~250 ms). On
  Linux/Windows it builds `dist/ultrakey-dev[.exe]`, starts it in the
  background, and prints the `status` command path. Use
  `go run ./tools/dev -build-only` to only build the dev artifact.
- `--device` (Linux) selects one `/dev/input/eventN`; `ULTRAKEY_DEVICE` is the
  environment fallback. Empty auto-selects one physical keyboard and excludes
  the Ultrakey virtual device.
- `--no-tray` is useful on Linux without a visible tray host; local commands
  use the per-user control directory.
- Platform setup and undo: `docs/platform/windows.md`, `macos.md`, `linux.md`.
- Both `Escape` and `Caps Lock` tap actions are selectable by default.

## Debugging headlessly (agents)

`mise run debug` prints indented JSON from `ultrakey debug --json`. It queries
the running instance over the local control path when present, and otherwise
returns a local snapshot (`running:false`, paths, persisted settings, login
item, macOS permission flags, process info). It never opens GUI or requires a
tray.

The debug snapshot includes: runtime version/PID/OS/arch/args/executable/working
dir, config/settings/control/lock paths, persisted-active settings, backend
state/message/setup/action errors/device/tap action/owned modifiers, login
item state/error, macOS Accessibility + Input Monitoring booleans, wizard
supported/enabled/watching, and adapter `Details` (macOS: event tap
created/active, restored, auto-resume, physical modifiers, engine
state/owned/physical modifiers/pressed keys, hooks installed, temporary HID
remap active, IOHIDManager devices/remap refreshes, F19 Caps trigger counters
(`caps_down`, `caps_presses`, `caps_releases`, `caps_repeats`,
`caps_events_dropped`, `caps_toggle_failures`), chord proof counters
(`chords_committed`, `chord_keydowns`, `last_chord_key`, `last_chord_flags`),
tap key events; Windows:
lifecycle/hwnd/thread/tag/status; Linux: lifecycle/status/device).

`mise run dev` automatically stops a previously running instance before
rebuilding/launching, so you do not need to quit it manually. If the running
instance is an older build without the `debug` action, `mise run debug` still
returns a reduced status-based snapshot with a `warning` telling you to
restart for the full snapshot.

Dev builds also accept the control action `debug-caps` (`down`/`up`) through
the local control directory to feed a Caps trigger edge into the macOS engine
path without hardware. Automated checks additionally post HID-state F19 key
down/up events through the real event tap, query `hidutil property --get
UserKeyMapping` for the temporary Caps Lock → F19 mapping, use a tail event
logger, and run a native AppKit menu-shortcut harness. `debug-caps` is
rejected in non-dev builds.

For a headless running app use the existing `--no-tray` flag (e.g.
`dist/ultrakey-dev --no-tray` with a selected Linux device) and query it with
`ultrakey debug --json`. In dev builds (`version == "dev"` or
`ULTRAKEY_DEBUG=1`) the tray adds a live `Developer` submenu refreshed every
500 ms with the same fields; release builds hide it by default.

## Verification and tests

- `internal/engine`: deterministic state machine tests using synthetic keys
  and the fake adapter trace harness; no live keyboard access.
- `internal/settings`: atomic load/save, defaults, malformed input rejection.
- `internal/desktop`: controller lifecycle/persistence/error recovery, file
  control server/client, single-instance lock, XDG autostart/quoting helpers.
- `cmd/ultrakey`: CLI parsing, help/version, status formatting.
- Native adapters have pure-helper unit tests where possible. Hardware paths
  require real-device validation recorded in `docs/validation.md`.

Cross-compile checks used when developing on a single host:

```sh
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/ultrakey
GOOS=linux   GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/ultrakey
go test ./...                          # host (macOS uses cgo)
```

## Packaging and signing

`mise run package` builds a native artifact for the current OS. Set
`ULTRAKEY_TARGET=os/arch` (for example `linux/arm64` or `windows/amd64`) to
cross-build instead; Linux and Windows targets build from any host, `darwin`
targets only on macOS:

- **macOS**: `dist/Ultrakey.app` and `ultrakey-<version>-darwin-<arch>.zip`.
  `Info.plist` sets `LSUIElement` (no Dock icon) and the provisional bundle ID
  `dev.ultrakey.preview` (`ULTRAKEY_BUNDLE_ID` overrides only after naming
  review). Code signing runs only when `MACOS_SIGN_IDENTITY` is set in a
  release job; notarization runs only when `MACOS_NOTARY_PROFILE` is set.
  `MACOS_ADHOC_SIGN=1` is a local development option; it signs with a stable
  `designated => identifier` requirement so Accessibility/Input Monitoring
  grants survive dev rebuilds (release builds keep the certificate-anchored
  requirement).
- **Windows**: `dist/ultrakey.exe` and `ultrakey-<version>-windows-<arch>.zip`;
  `packaging/windows/installer.iss` is a per-user (`PrivilegesRequired=lowest`)
  Inno Setup script. Optional release signing uses `WINDOWS_SIGN_PFX`,
  `WINDOWS_SIGN_PASSWORD`, and `signtool` on PATH (see release workflow).
- **Linux**: `ultrakey-<version>-linux-<arch>.tar.gz` with binary, notices,
  desktop entry, and an example udev `uaccess` rule. The rule is explicitly a
  preview convenience, not a validated least-privilege distribution model.

Release-only signing/notarization environment variables are documented in
`.github/workflows/release.yml`; secrets are supplied there and never committed.
Version is set with `ULTRAKEY_VERSION` (default `dev`). The bundle identifier
is provisional until the public name is confirmed.

## Screenshots

Headless menu previews are generated from `docs/ui/preview.html` with Chromium
headless (see `docs/ui.md`). They verify copy, hierarchy, light/dark contrast,
and error/Caps Lock tap states without requiring an interactive tray session.

## Dependencies and licenses

Direct dependencies are pinned in `go.mod`/`go.sum`; toolchain checksums in
`mise.lock`. See `docs/licenses.md`. Do not copy implementation from projects
with incompatible licenses; review licenses before adding dependencies.
