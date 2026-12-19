# Architecture

## Repository layout

- `cmd/ultrakey` — composition root, CLI/local-control commands, per-OS adapter
  selection via build tags.
- `internal/engine` — pure deterministic remap state machine; no I/O, no
  platform imports.
- `internal/backend` — adapter lifecycle/status boundary and sentinel errors.
- `internal/backend/fake` — in-memory adapter harness producing ordered traces.
- `internal/backend/darwin`, `windows`, `linux` — native input adapters.
- `internal/settings` — atomic per-user settings.
- `internal/desktop` — tray menu, controller, local control server/client,
  single-instance lock, and per-OS launch-at-login.
- `assets`, `tools`, `packaging`, `docs` — embedded icons, format check,
  smoke/package tools, platform packaging templates, and documentation.

## Engine contract

`internal/engine` consumes normalized physical key edges and returns one
ordered decision per edge.

### Inputs

`Event`:

- `Kind`: `KeyDown`, `KeyUp`, `KeyRepeat`.
- `Key`: opaque adapter key identity (`uint32`). Adapters choose native/stable
  identities (scancode/virtual-key, macOS keycode, Linux evdev code) so
  forwarding preserves native identity.
- `PhysicalMods`: modifiers physically held at the edge, **excluding**
  modifiers synthesized by Ultrakey. Adapters populate this from OS state or
  their own physical edge tracking.
- `DeviceID`: source device when exposed (Linux event path, etc.).
- `Origin`: `Physical`, or `Synthetic`/`OwnOutput` for injected edges. Both
  synthetic origins bypass state changes and return `Pass`. `OwnOutput` is
  identified by each adapter's process-specific output tag; foreign injected
  events are not confused with Ultrakey's output.

### Decisions and outputs

`Decision.Op` is `Pass` (forward original event untouched), `Consume` (drop),
or `Replace` (drop original, deliver ordered `Outputs`). An output either has
`Forward: true` (deliver the input event unchanged after preceding synthetic
outputs) or synthesizes a key edge for `OutputEvent.Key`; chord modifiers carry
their logical `Modifier` role for failure reconciliation.

### States

- **Idle**: non-Caps edges pass. A physical Caps down is consumed and enters
  Armed. No synthetic modifiers are emitted yet.
- **Armed**: Caps repeats are consumed. Releasing Caps emits one tap action:
  Escape by default, or Caps Lock when enabled and verified/opted in. A fresh
  non-Caps key-down commits the chord. Keys already down before Caps (or
  duplicate down edges) never commit by repeating; repeats pass through.
- **Chorded**: the commit decision emits synthetic down edges for chord
  modifiers not physically held, in chord order, followed by the original key
  down (`Forward: true`). Subsequent key downs/ups/repeats pass with native
  identity. Releasing Caps emits up edges for only owned, non-physically-held
  modifiers in reverse chord order, clears ownership, returns to Idle, and
  emits no tap.
- **Suspended**: entered by reset/pause/restore, session loss, device loss,
  failed output, or input desync. Every edge passes as ordinary native input.
  A pending tap is dropped. `Resume` succeeds only when no physical key or
  physical modifier is tracked.

### Physical overlap and ownership

`owned` is the set of chord modifiers whose logical down state Ultrakey is
maintaining. At commit, `owned = Chord \ physicalMods`.

While Chorded:

- A physical chord-modifier release is consumed so the destination keeps the
  modifier logically down; that modifier becomes owned. No up is sent that
  would cancel a modifier still physically held.
- A physical press for a chord modifier Ultrakey already owns is consumed to
  avoid a duplicate down.
- On Caps up, owned modifiers are released only if not physically held at that
  edge. A modifier that was held at commit and never released stays native and
  is not touched.
- Modifiers outside the chord pass normally.

Both release orders and physical overlap produce balanced destination streams:
modifiers are added before the original key down; the key-up is forwarded
exactly once; no synthetic tap accompanies a chord.

### Failure, reset, and replay

- `OutputFailed(decision, applied, physicalMods)` reconciles a partially
  applied `Replace`: it releases synthetic downs that were applied (in reverse
  order, skipping physically held modifiers), retries owned-modifier releases
  from the decision that never applied, clears ownership, and enters
  Suspended. `applied` is the prefix length delivered before failure.
- `Reset(physicalMods)` clears ownership, drops any pending gesture/tap,
  returns ordered synthetic up outputs for owned modifiers not physically held,
  and enters Suspended while preserving pressed-key tracking for neutrality
  checks.
- `DeviceLost(device, physicalMods)` forgets that device's pressed keys and
  resets an active gesture.
- `SyncDevice(device, keys)` replaces pressed-key bookkeeping for a device
  after a queried resync (for example Linux `SYN_DROPPED`); it does not release
  ownership itself.
- `SetTapAction` switches between Escape and Caps Lock for future taps without
  disrupting an active gesture. Caps Lock is only accepted by adapters when
  their capability gate allows it.
- `KeyDown` for a key already tracked down is treated as repeat-like and never
  starts a chord, even if an adapter fails to label a repeat edge.

## Backend boundary

`internal/backend.Adapter` is implemented per OS:

- `Start(ctx, Options, Hooks)` validates permissions/setup, creates the engine
  with platform key identities and default chord, starts the input loop in the
  background, and returns an actionable error if it cannot.
- `Pause`, `Resume`, `Restore`, `SetTapAction`, and `Close` serialize controls
  onto the input loop. Hooks are fast/non-blocking status notifications.
- `Status` returns the snapshot consumed by the controller/tray.
- Default chords: macOS Ctrl+Option+Shift+Command; Linux
  Ctrl+Alt+Shift+Super; Windows Ctrl+Alt+Shift (deliberately omitting Win to
  avoid the documented Office Key chord). No Windows registry workaround or
  alternate profile is applied.
- macOS uses a temporary HID `UserKeyMapping` (Caps Lock usage 0x700000039 →
  F19 0x70000006E) applied through `IOHIDServiceClientSetProperty` on keyboard
  services so macOS never latches Caps Lock below the event tap. The session
  event tap swallows F19 and feeds Caps Lock edges to the shared engine, applies
  chord flags to key-down events, and passes native/programmatic Caps Lock
  events through. `IOHIDManager` refreshes the mapping when keyboards are added
  or removed. Caps Lock tap toggles OS lock state via
  `IOHIDSetModifierLockState`; the mapping is cleared on Pause/Restore/Close.
- Every adapter tags its synthetic output with a process-specific marker,
  bypasses tagged/foreign synthetic edges, preserves native forwarding, and
  never performs UI/disk/network/blocking logging inside the input hook/tap.
- Input loops are bounded and ordered: Windows low-level hook thread, macOS
  event-tap run loop thread, Linux poll loop. Control changes are processed on
  that same loop; releases are preserved or input is reset, never silently
  dropped.
- Tap action supports both Escape (default) and Caps Lock in every adapter;
  both are selectable by default through the tray and `ultrakey tap`.

Platform details and hardware-verification gaps are in
`docs/platform/windows.md`, `docs/platform/macos.md`, and
`docs/platform/linux.md`.

## Runtime composition

`cmd/ultrakey`:

1. Resolves the per-user config directory and takes an exclusive single
   instance lock.
2. Loads `settings.json` (default: Escape tap, enabled). Settings writes are
   atomic (temp file, fsync, rename; owner-only permissions).
3. Starts the OS adapter and the local control server. Setup errors are stored
   in status rather than preventing the tray/control path from running; `Retry`
   or `resume` recreates the adapter.
4. Runs the tray (unless `--no-tray`, unsupported, or Linux without a display).
   On macOS a missing Accessibility/Input Monitoring permission spawns the
   native drag-and-drop wizard, opens the matching System Settings pane, and
   polls at 250 ms until access is granted; setup is retried automatically.
   Otherwise waits for SIGINT/SIGTERM while the control server stays usable.
5. On exit: closes the control server, releases native input/owned modifiers,
   releases the instance lock.

`internal/desktop.Controller` owns adapter lifecycle, persistence, status
composition, login-item access, control command dispatch, and the debug
snapshot (`ActionDebug` / `DebugSnapshot`). Optional
`backend.DebugInfoProvider` adapters add platform internals without putting
diagnostic data in the input callback path. `ultrakey debug --json` and
`mise run debug` expose the snapshot headlessly; dev builds add a live
`Developer` tray submenu. The control path
uses per-user files (`cmd-*.json` / `resp-*.json`, 0600 in a 0700 directory);
the server watches that directory on a separate goroutine (native OS file
notifications, with a polling fallback) and calls controller methods that
serialize on the adapter input loop. No network sockets or telemetry exist.

## Privacy and security properties

- No network, telemetry, key logging, typed-text capture, clipboard access, or
  automatic updates. Key events exist only in memory on the input loop.
- Settings contain only tap action and enabled state; launch-at-login state is
  read from and written to the OS.
- Tray runs unprivileged. Windows uses no elevation/UIAccess/driver. macOS uses
  cgo with CoreGraphics/ApplicationServices and ServiceManagement, no kernel or
  DriverKit extension. Linux uses evdev/uinput for one selected keyboard and
  never changes world permissions or adds a user to a broad input group.
- Errors are actionable and do not bypass OS permission protections.
- Undo paths: tray Quit, `ultrakey restore`, `ultrakey login off`, `ultrakey
  pause`, and documented per-OS removal steps in platform docs.
