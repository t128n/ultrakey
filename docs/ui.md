# Tray menu and local control

Ultrakey has one tray/menu bar menu. There is no main window, settings window,
or shortcut recorder. On Linux the same status/actions are reachable through
CLI commands over the per-user control directory when a tray host is missing
or hidden.

## Menu contract

| Item | Behavior / copy |
| --- | --- |
| Status | Disabled headline row plus up to three disabled detail rows. The headline is `Running`, `Paused`, or `Stopped`; on a setup error it is the message's short leading clause (for example `Accessibility permission required`), or `Setup required` when there is none. The rest of the message, including action errors such as a non-neutral Resume, is word-wrapped at 44 characters into the detail rows and clipped with `…` after three rows. Native menu rows never wrap, so this keeps the menu at its normal width. The full message stays in the row tooltips and in `ultrakey status`. The tray icon tooltip reads `Ultrakey — <headline>`. |
| Pause / Resume / Retry | `Pause` while running, `Resume` while paused, `Retry` after a setup error. Persists `enabled` for Pause/Resume. |
| Tap action | Submenu with checkable `Escape` (default) and `Caps Lock`; both are selectable without extra flags. |
| Launch at login | Checkbox read from the OS launch item (`SMAppService` on macOS, per-user `HKCU\...\Run` on Windows, XDG autostart on Linux). Off by default. Errors surface in status; the checkbox stays synced to OS state. |
| Developer | Dev builds only (`version == "dev"` or `ULTRAKEY_DEBUG=1`): live debug submenu refreshed every 500 ms with state, backend, engine, permissions, wizard, settings, login, device, message, process, paths, and adapter details. Disabled rows for inspection. |
| Quit | Stops input handling, releases owned modifiers/grabs/taps, removes the tray, exits. |

Copy rules: short noun/verb labels; no subtitles, status badges, or helper
paragraphs; errors state the failed condition and next action. The menu is the
only UI surface; no CLI command edits a configuration file by hand.

## Local control path

The running instance owns a per-user control directory under the config
directory (`ControlDir`, mode `0700`). The CLI writes an atomic command file
and waits for an atomic response; the server watches the directory on its own
goroutine, never on the input loop, and falls back to polling if native file
notifications are unavailable. This works without a tray on Linux and avoids
network sockets/ports.

Commands:

```sh
ultrakey status
ultrakey pause
ultrakey resume
ultrakey restore
ultrakey tap escape|capslock
ultrakey login on|off|status
```

- `status` fails clearly when no instance is running.
- `pause` suspends remapping but keeps ordinary keyboard pass-through.
- `resume` requires neutral physical state; otherwise it returns an actionable
  error and remains paused. When the input loop stopped after a backend error,
  `resume` retries backend setup.
- `restore` is the emergency native-input path: resets ownership, releases
  Ultrakey modifiers, releases native grabs/taps where applicable, and
  persists `enabled=false` so the next launch starts native.
- `tap` and `login` fall back to direct settings/OS changes when no instance
  is running (login only changes the OS login item, never grants permissions).

## Headless screenshots

`docs/ui/preview.html` renders the menu contract using the tray icon and copy
from the implementation. Screenshots are produced headlessly with Chromium
`--headless` mode and saved under `docs/screenshots/`:

- `tray-running-light.png`
- `tray-paused-light.png`
- `tray-error-light.png`
- `tray-submenu-light.png`
- `tray-caps-tap-light.png`
- `tray-running-dark.png`
- `tray-debug-menu-light.png`

These are deterministic design previews of the menu contract (not captures of
the OS-native menu chrome), because this environment has no granted screen
recording/tray capture session. The real native menu is implemented with
`fyne.io/systray` and uses the same icon bytes and labels. Native OS captures
remain part of manual hardware validation.

Reproduce:

```sh
CHROME="$HOME/Library/Caches/ms-playwright/chromium_headless_shell-1255/chrome-headless-shell-mac-arm64/chrome-headless-shell"
"$CHROME" --disable-gpu --hide-scrollbars --force-device-scale-factor=2 \
  --window-size=560,340 \
  --screenshot="$PWD/docs/screenshots/tray-running-light.png" \
  "file://$PWD/docs/ui/preview.html?state=running&theme=light"
```

Substitute `state=paused|error|submenu|caps|debug` and `theme=dark`. The
debug submenu preview uses `--window-size=900,560`.

## macOS permission wizards

`docs/ui/wizard-preview.html` renders the native Cocoa setup wizard used when
macOS Accessibility or Input Monitoring access is missing. It opens the
matching System Settings pane, floats above other windows, and shows the app
icon as a drag source. Copy:

- Titles: `Enable Accessibility`, `Enable Input Monitoring`
- Body: `Ultrakey needs Accessibility access to remap Caps Lock.` /
  `Ultrakey needs Input Monitoring access for its keyboard event tap.`
- Drag panel: caption `Ultrakey`, heading `Drag Ultrakey`, detail `Drop it into
  the Accessibility list in System Settings, then switch it on.` (or `Input
  Monitoring`)
- Status: `Waiting for permission…`; buttons: `Open System Settings`, `Close`.

Screenshots: `docs/screenshots/macos-accessibility-wizard-light.png`,
`docs/screenshots/macos-input-monitoring-wizard-dark.png` (headless Chromium
previews of the native layout/copy, not OS screen captures). Reproduce with
`--window-size=580,500` and
`file://$PWD/docs/ui/wizard-preview.html?kind=accessibility&theme=light`
(`kind=input|accessibility`).
