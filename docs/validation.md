# Validation matrix

Hardware validation is a **release gate and has not been run** in this
repository's current environment. Deterministic engine tests, native builds,
and cross-compiled builds are not a substitute for the hardware cases below.

When a hardware run is recorded, include: date, artifact version/commit,
exact OS build, desktop/compositor and version, keyboard model/transport,
selected device path where relevant, and pass/fail evidence for every case.

## Required manual matrix

| Target | OS | Hardware | Desktop | Status |
| --- | --- | --- | --- | --- |
| Windows 11 x64 | 11 x64, exact build: _TBD_ | Native host keyboard | _TBD_ | NOT RUN |
| macOS Apple silicon | macOS 27, exact version: _TBD_ | Built-in keyboard | Menu bar | NOT RUN |
| macOS Apple silicon | macOS 27, exact version: _TBD_ | USB keyboard | Menu bar | NOT RUN |
| macOS Apple silicon | macOS 27, exact version: _TBD_ | Bluetooth keyboard | Menu bar | NOT RUN |
| Linux x64 Wayland | distro/version: _TBD_ | One selected physical keyboard | Wayland compositor/version: _TBD_ | NOT RUN |
| Linux x64 X11 | distro/version: _TBD_ | One selected physical keyboard | X11 WM/version: _TBD_ | NOT RUN |

Other hardware, OS versions, Intel Mac, Windows Arm, other distributions,
and multi-keyboard Linux chords are unsupported until tested and recorded.
WSL is not a native Windows input backend.

## Release checklist per target

Each check needs a recorded pass/fail and evidence:

1. **Two real apps:** bind the shortcut directly in each app (for example an
   IDE and a terminal), then record it and invoke it repeatedly.
2. **Text editor:** ordinary typing, key repeats, shifted characters, native
   Caps Lock, and German layout including AltGr (`@`) work.
3. **First-key ordering:** the chord modifiers are active before the first
   shortcut key reaches the app; no key-up is dropped or duplicated.
4. **Both release orders:** shortcut key up before Caps up, and Caps up before
   shortcut key up. No tap is emitted for a chord.
5. **Same hold twice:** two successive shortcut keys with one Caps hold both
   work with the same modifiers.
6. **Physical overlap:** physically press/release Ctrl or Shift while chorded;
   no stuck modifier and no cancellation of a physically held modifier.
7. **Pause mid-chord:** Pause—or `ultrakey pause`—releases Ultrakey modifiers
   and restores ordinary typing without a reboot.
8. **Sleep/wake and session lock/logout:** state resets; ordinary typing works
   after wake/unlock; held keys are not reinterpreted.
9. **Device unplug/replug:** disconnecting the selected keyboard restores
   native input; reconnecting does not leave duplicate input or stuck keys.
10. **Forced quit and crash:** kill the process during armed and chorded
    states; the physical keyboard works natively afterwards (including Linux
    ungrab/uinput cleanup, macOS tap/mapping recovery, Windows hook removal).
11. **Interrupted install/update:** cancelling or failing package install/update
    leaves a working previous/native state and does not install launch items.
12. **Permission denied/revoked:** Accessibility (macOS), input/uinput access
    (Linux), and denied consent show an actionable error; the app does not
    bypass OS protections or change unrelated settings.
13. **Competing remapper:** start alongside Hyperkey/Karabiner/other remapper;
    no duplicate output or crash; behavior is documented.
14. **Caps Lock tap latch:** verify both text case and lock state/LED for the
    Caps Lock tap option on real hardware for every supported path; also check
    the default Escape tap with long holds and fast rolls.
15. **Undo paths:** tray Quit, `ultrakey restore`, autostart off, removal of
    the macOS login item, Windows Run value, and Linux XDG autostart entry all
    restore native operation and can be repeated.
16. **No bypass of secure input/elevation:** Ctrl+Alt+Del, secure input fields,
    elevated windows, kernel/system permission dialogs are not intercepted or
    bypassed; document what the OS does.

## Deterministic checks (run locally/CI)

- `mise run check`: `gofmt` check, `go vet ./...`, `go test ./...` over the
  pure engine, fake backend traces, settings, controller/control path, and OS
  adapters with no device access.
- `mise run build`: builds `cmd/ultrakey` for the current OS.
- `mise run package`: builds the native artifact in `dist/` (unsigned unless
  release-only signing variables are set).
- CI runs the same task names on Ubuntu, Windows, and macOS runners.
- `mise run smoke`: explicit opt-in only (`ULTRAKEY_SMOKE=1`); exercises the
  running process lifecycle through local status/pause/resume/restore. It does
  not replace real-app shortcut testing above.

## Current evidence in this repo

Recorded 2026-12-19 on the development host (macOS 27.0.1 arm64, Apple clang
21.0.0, Go 1.27.4 via mise, sandboxed mise data/config):

- `mise run check` — **PASS**: portable gofmt check, `go vet ./...`, and
  `go test ./...` (engine traces, settings, controller/control path,
  single-instance lock, XDG helpers, CLI helpers, macOS backend pure tests,
  Windows backend pure tests). No device access.
- `mise run build` — **PASS** (macOS arm64, cgo linked with
  CoreGraphics/ApplicationServices/ServiceManagement/Cocoa; only a linker
  warning about duplicate `-lobjc`).
- `mise run package` with `ULTRAKEY_VERSION=0.1.0-test
  MACOS_ADHOC_SIGN=1` — **PASS**: produced `dist/Ultrakey.app` (ad-hoc signed;
  `codesign --verify --deep --strict` passed; Info.plist bundle id
  `dev.ultrakey.preview`, version `0.1.0-test`, `LSUIElement=true`,
  resources/licenses present) and `dist/ultrakey-0.1.0-test-darwin-arm64.zip`.
  CLI `--version`, `--help`, `status` (not running), `restore` (not running),
  and offline `tap capslock` were verified with an isolated HOME.
- Cross-compilation on host: `GOOS=windows GOARCH=amd64 CGO_ENABLED=0` and
  `GOOS=linux GOARCH=amd64 CGO_ENABLED=0` `go build ./cmd/ultrakey`,
  `go vet`, and `go test -exec=/usr/bin/true ./...` (test compile) —
  **PASS**. This is compile coverage only; Windows/Linux binaries were not run.
- Headless debug snapshot (`ultrakey debug --json` / `mise run debug`) with
  isolated HOME and no running instance — **PASS** (local JSON snapshot;
  `running:false`); running-instance route covered by controller/control unit
  tests.
- Headless Chromium screenshots rendered from `docs/ui/preview.html` and
  `docs/ui/wizard-preview.html` into `docs/screenshots/` — **PASS** (design
  previews of the menu/wizard contract, not OS-native chrome captures).
- macOS live backend verification in the dev app (2026-12-19, macOS 27.0.1
  arm64, real event tap + Accessibility/Input Monitoring granted; **synthetic
  HID-source events, not physical key presses**):
  - `hidutil property --get UserKeyMapping` showed Caps Lock
    (`0x700000039`) → F19 (`0x70000006E`) applied on the built-in keyboard
    while running and absent after `pause`, `restore`, and reapplied on
    `resume`; `hid_device_remaps`/`hid_mapping_active` reflected this in
    `ultrakey debug --json`.
  - Posting HID-state F19 key down/up through the real session tap drove
    Idle→Armed→Chorded→Idle; a tail event tap saw Caps Lock+J/K key-down flags
    include `0x1e0000` (Ctrl+Alt+Shift+Command) while key-ups stayed
    unmodified and F19 was never delivered; Caps Lock lock state stayed 0.
  - A native AppKit test app with a menu key equivalent
    Control+Option+Shift+Command+J received keyDown key=38 flags=`0x1e0000`
    and fired the menu action through the full F19 event path.
  - With Caps Lock tap action, an F19 tap toggled OS Caps Lock lock state
    through `IOHIDSetModifierLockState` (0→1→0), and a subsequent A key event
    carried the AlphaShift flag only while latched. With Escape tap action, an
    F19 tap emitted tagged Escape key 53 down/up at the tail tap and no Caps
    Lock state change.
  - Remaining physical-hardware checks (real Caps Lock key producing F19
    through HID mapping on built-in/USB/Bluetooth keyboards, real modifier
    overlap, sleep/wake, forced kill/reboot, TCC prompts) are still **NOT
    RUN**.
- `mise run smoke` without `ULTRAKEY_SMOKE=1` — refuses (exit 2) as designed;
  the real-device smoke was **NOT RUN** (explicit authorization required).

CI (`.github/workflows/ci.yml`) is triggered on push and pull requests to
`origin/main`, but no run has completed successfully yet: recent runs did not
start their jobs, so there is no CI result to cite. The release workflow has
not run: no tags or releases exist and signing/notarization secrets are not
configured.

Known limitation: `mise run check` has not been validated on Windows. The repo
has no `.gitattributes`, so Windows checkouts may get CRLF line endings, and
`tools/fmtcheck` compares raw bytes against `go/format` output, which likely
makes the format check fail there (tracked in #5, closed as not planned).

Native runtime/permission testing on Windows and Linux, macOS TCC/Caps hardware
testing, and every item in the manual matrix remain **NOT RUN** until a person
performs them on the target matrix.
