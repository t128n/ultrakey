# macOS backend (preview, hardware-unverified)

## Selected architecture: temporary HID Caps Lock remap + active CGEventTap

Implemented in `internal/backend/darwin/`. It uses Go with cgo and a small C
bridge (`bridge.c`, `bridge.h`) against CoreGraphics, IOKit HID/event-system
services, ApplicationServices, and Cocoa; no Swift, virtual keyboard driver,
kernel extension, or DriverKit extension is used. The backend uses Apple's
standard temporary HID `UserKeyMapping` property while active, cleared on
Pause/Restore/Quit and before each start.

Why two layers: macOS latches Caps Lock and toggles its LED below every
`CGEventTap`, so suppressing Caps Lock events in an event tap alone cannot stop
the latch. Remapping Caps Lock to F19 at the HID service layer prevents the
latch entirely; the event tap then swallows F19 and drives the shared engine.

Reverse-engineered and open-source reference findings:

- Hyperkey.app (`com.knollsoft.Hyperkey` 1.56) uses `IOHIDManager` for raw
  Caps Lock state, `CGEventSetFlags` in its session event tap,
  `IOHIDGetModifierLockState` / `IOHIDSetModifierLockState` on `IOHIDSystem`,
  and `IOHIDServiceClientSetProperty` on keyboard services with a
  `UserKeyMapping` array of `HIDKeyboardModifierMappingSrc` /
  `HIDKeyboardModifierMappingDst` entries (its `HidRemap.swift apply`).
- rymawby/hyperkey and feedthejim/hyperkey (MIT) use the same
  `hidutil`-compatible HID remap of Caps Lock to F18/F19 plus a `CGEventTap`
  that swallows the remapped key and adds hyper flags, explicitly because the
  Caps Lock latch/LED happens below every event tap. n0an/HyperKey (MIT) shows
  the minimal `IOHIDManager` + `CGEventTap` flag approach.
- PowerToys Keyboard Manager reinforces the robustness contract: a low-level
  hook handles every event, suppresses the original only when a remap applies,
  injects ordered tagged events, passes through when injection fails, and
  defines explicit release/reset behavior. Ultrakey's engine/failure contract
  follows the same suppress-only-on-replace, tagged-output, reconcile-on-failure
  discipline.

What the backend does:

- `Start` checks Accessibility before creating resources. While active, it
  enumerates `IOHIDServiceClient` services conforming to
  GenericDesktop/Keyboard and writes the temporary `UserKeyMapping` active
  mapping Caps Lock (usage `0x700000039`) -> F19 (`0x70000006E`). It clears any
  stale mapping first. An `IOHIDManager` matching keyboard devices stays open
  to refresh the mapping when a keyboard is added or removed.
- A `CGEventTap` active filter at `kCGSessionEventTap` swallows F19
  keyDown/keyUp/keyRepeat events (never letting F19 reach apps) and feeds
  them to the shared engine as Caps Lock edges. Native/programmatic Caps Lock
  CoreGraphics events pass through untouched.
- A dedicated goroutine locked to one OS thread owns the `CFRunLoop`, event
  tap, and `IOHIDManager`. The run loop blocks on its sources; a self-pipe
  wake source interrupts it for Pause/Resume/Restore/SetTapAction/Close and
  context cancellation, so control changes and HID device callbacks serialize
  on the same thread without fixed-interval polling slices.
- Physical modifier keys are tracked from `flagsChanged` events and feed the
  shared engine's physical-overlap transitions. While the engine is chorded,
  key-down events have Control+Alternate+Shift+Command ORed into
  `CGEventFlags` via `CGEventSetFlags`; key-up and flagsChanged events keep
  their native flags. No synthetic modifier key events are globally latched.
- Caps Lock tap action (Escape default or Caps Lock) fires on F19 release only
  when the gesture never chorded. Escape is posted as tagged synthetic key
  down/up; Caps Lock toggles the real OS lock/LED state through
  `IOHIDSetModifierLockState` on `IOHIDSystem`.
- Synthetic outputs use a process-specific `kCGEventSourceUserData` tag
  (`"ULKY"` magic XOR PID). The tap passes tagged events and non-HID-sourced
  synthetic events through untouched, so its own output never recurses.
- Tap timeout/disable clears the HID remap, resets engine/flags, re-enables
  the tap, reports paused status, and auto-resumes only from neutral on
  timeout; user-input disable waits for explicit Resume.
- `Pause` clears the HID remap, resets ownership, and suspends while Caps Lock
  works natively; `Restore` clears the remap and disables the tap; `Resume`
  checks HID/CG neutrality, re-enables the tap, then reapplies the remap.
  `Close` clears the remap, destroys the IOHIDManager and tap, and stops the
  locked thread. Clearing the mapping is also done in teardown on
  SIGINT/SIGTERM/context cancellation. After a forced kill, the mapping is
  temporary until reboot or the next launch clears/reapplies it.

## Permissions and setup

- Before creating a tap, `Start` calls `AXIsProcessTrusted`. If false it returns
  `backend.ErrPermission` with: "Accessibility permission required: drag
  Ultrakey into System Settings > Privacy & Security > Accessibility." It does
  not auto-prompt TCC via `AXIsProcessTrustedWithOptions`.
- **Permission wizard (desktop app):** when macOS reports missing access, the
  controller opens the matching System Settings pane and a floating,
  always-visible wizard window containing the app icon as a drag source:
  - Accessibility wizard opens
    `x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility`.
  - If AX is trusted but `CGEventTapCreate` or the HID mapping fails, the
    Input Monitoring wizard opens
    `x-apple.systempreferences:com.apple.preference.security?Privacy_ListenEvent`.
  - Drag the app icon from the floating window into the corresponding list in
    System Settings, then switch Ultrakey on. "Open System Settings" reopens
    the pane; "Close" hides the wizard without quitting.
  - A 250 ms poll checks `AXIsProcessTrusted` / `CGPreflightListenEventAccess`.
    As soon as access is granted, the wizard hides and the adapter is retried
    automatically; no manual Retry is needed. Tray `Retry`/`ultrakey resume`
    reopens the wizard if it was closed.
  - The wizard uses native Cocoa (AppKit via cgo) in
    `internal/desktop/permission_wizard_darwin.m`, matches system light/dark
    appearance, and requires no Swift, helper, or driver. Previews:
    `docs/screenshots/macos-accessibility-wizard-light.png` and
    `macos-input-monitoring-wizard-dark.png`.
  - The wizard is only spawned when the app runs with the tray/AppKit loop
    (`mise run dev` or packaged app). `--no-tray` does not run AppKit, so it
    only reports the status error.
- Whether this path separately needs Input Monitoring on the target macOS
  version remains to be tested on hardware. `IOHIDManagerOpen` or the
  `UserKeyMapping` property write failure returns an actionable permission
  error; the wizard offers Input Monitoring when Accessibility is already
  granted.
- Build/run as a signed `.app` bundle (`mise run dev` for ad-hoc, or
  `mise run package`; see `docs/development.md`). The bundle identifier is
  provisional (`dev.ultrakey.preview`) until public naming is confirmed.
  Accessibility permission is tied to the signed app identity. Dev ad-hoc
  builds use a stable `identifier "dev.ultrakey.preview"` designated
  requirement so rebuilds keep the grant; older builds that stored a cdhash
  requirement must be removed from the list (`−`) and re-added once.
- Grant: System Settings > Privacy & Security > Accessibility > enable
  Ultrakey (or use the drag wizard). Revoke by toggling it off; Ultrakey must
  show an actionable error and not bypass the protection.
- Setup errors appear in the tray menu and `ultrakey status` even when no tap
  can be created. Choose `Retry` or run `ultrakey resume` to reopen setup.

## Caps Lock tap

`Tap action` defaults to Escape; Caps Lock is selectable by default. Because
the physical key is remapped to F19 while active, tapping toggles the OS Caps
Lock state/LED explicitly through
`IOHIDGetModifierLockState`/`IOHIDSetModifierLockState`; holding it as a chord
never latches Caps Lock. Real text-case and lock/LED behavior must still be
verified on built-in, USB, and Bluetooth keyboards.

## Launch at login

Uses `SMAppService.mainAppService` via cgo (ServiceManagement/Foundation):

- State is read from the OS; `SMAppServiceStatusEnabled` is on.
  `RequiresApproval` is reported as off with an error/instruction to approve
  in System Settings > General > Login Items.
- Off by default. Toggling on calls `registerAndReturnError`; toggling off calls
  `unregisterAndReturnError`. Requires macOS 13+ and works from the app bundle.
- Undo: uncheck Launch at login, `ultrakey login off`, or remove Ultrakey from
  System Settings > General > Login Items.

## Undo / recovery

- Tray Quit or SIGINT/SIGTERM: clears the temporary HID remap, disables and
  releases the tap, resets owned modifiers/flags, closes resources.
- `ultrakey restore`: clears the HID remap, resets engine/flags, disables the
  tap so the keyboard is fully native, persists disabled state.
- `ultrakey pause`: clears the HID remap and suspends remapping while the tap
  passes native keys through; Caps Lock behaves natively.
- Revoke Accessibility permission to disable event taps system-wide.
- After a forced kill, the temporary `UserKeyMapping` may remain until reboot
  or until `ultrakey run`/`resume` clears or reapplies it; no Login Item is
  installed without opt-in.

## Hardware validation still required

At minimum: permission denied/revoked and first-run prompt behavior; built-in,
USB, and Bluetooth keyboards; real HID Caps Lock -> F19 mapping with physical
key presses; Caps Lock suppression/LED state; first-key flag ordering; both
release orders; physical modifier overlap; app/shortcut recorders honoring
per-event flags; German layout; sleep/wake; tap timeout and user-input disable;
forced quit; competing remapper; synthetic Escape and Caps Lock tap. See
`docs/validation.md` for the checklist.

Files: `doc.go` (package doc), `adapter.go`, `helpers.go`, `debug.go`,
`bridge.go`, `bridge.c`, `bridge.h`, `stub.go`, `helpers_test.go`.
