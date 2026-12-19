# Linux backend (preview, hardware-unverified)

Implemented in `internal/backend/linux/` as pure Go (no cgo) using
`golang.org/x/sys/unix` and kernel evdev/uinput ioctls. Supported build
targets are little-endian 64-bit Linux architectures using asm-generic ioctl
encoding (amd64 primary; arm64/riscv64/loong64 compiled). Wayland and X11 sit
above evdev/uinput, so the same backend serves both.

## Input and output model

- Opens one selected physical `/dev/input/eventN` with
  `O_RDWR|O_NONBLOCK|O_CLOEXEC` (read/write needed for `EVIOCGRAB`,
  `EVIOCGKEY`, and LED writes).
- Creates `/dev/uinput` virtual keyboard `"Ultrakey Virtual Keyboard"` first:
  enables `EV_SYN`, `EV_KEY`, copies the physical `EV_KEY` key bitmap,
  forwards `EV_MSC` scan events when advertised, copies `EV_LED` bits and
  `EV_LED` so desktop LED changes can be relayed back to the physical
  keyboard, and does not advertise `EV_REP` (physical repeat edges value 2 are
  forwarded; avoiding virtual autorepeat prevents duplicate repeats).
- Only after uinput creation succeeds does it `EVIOCGRAB(1)` the physical
  device. Setup failure closes/destroys everything and never leaves a grabbed
  keyboard.
- Every physical `EV_KEY` edge (0=up, 1=down, 2=repeat) becomes an engine event
  with evdev key code identity, `Origin=Physical`, `DeviceID=<event path>`,
  and physical modifier state tracked from left/right Ctrl/Alt/Shift/Meta
  edges. Decisions:
  - `Pass`: write the original raw `input_event` unchanged to uinput.
  - `Consume`: write nothing for that edge.
  - `Replace`: ordered outputs — `Forward` writes the original raw event;
    synthetic writes `EV_KEY` with value 1/0. Packet `SYN_REPORT` boundaries
    are preserved with one report written when anything was emitted.
- Raw non-key events (EV_MSC/EV_LED) are forwarded as-is. LED events read from
  uinput are written back to the physical device best-effort; write failures
  are ignored.
- Engine config uses evdev codes: Caps `KEY_CAPSLOCK` (58), chord
  Ctrl+Alt+Shift+Super = `KEY_LEFTCTRL`(29), `KEY_LEFTALT`(56),
  `KEY_LEFTSHIFT`(42), `KEY_LEFTMETA`(125), tap Escape `KEY_ESC`(1).
- Device selection: `--device`/`ULTRAKEY_DEVICE` names one event path, still
  validated as a keyboard. Empty auto-selects the first event node in numeric
  order that (a) is not named `Ultrakey Virtual Keyboard`, (b) advertises
  `EV_KEY`, (c) has no pointer axes (`EV_REL`/`EV_ABS`), and (d) advertises
  all letters A-Z, Space, Enter, and LeftShift. Explicit selection validates
  the same keyboard rule so a mouse/consumer node cannot be grabbed. Only one
  selected keyboard is supported; chords split across devices are out of
  scope for this preview.

## Resync, disconnect, and native recovery

- `SYN_DROPPED`: discards through the next `SYN_REPORT`, queries
  `EVIOCGKEY`, updates physical modifier/pressed-key tracking
  (`engine.Reset` + `engine.SyncDevice`), injects cleanup outputs, writes a
  `SYN_REPORT` to uinput, and remains suspended; auto-resumes when neutral.
  A release is never silently dropped.
- Uinput write failure/short write: `engine.OutputFailed` reconciles applied
  outputs, cleanup is injected best-effort, then the adapter ungrabs the
  physical device, destroys uinput, closes descriptors, and enters error state
  with an actionable message.
- Disconnect (`ENODEV`/`EIO`/EOF/poll HUP or failed `EVIOCGKEY`): cleanup is
  emitted best-effort, physical device is ungrabbed/closed, uinput destroyed
  (removing the virtual keyboard), error status says which path disconnected
  and to reconnect then choose Resume/Restart. No duplicate input or stuck
  virtual keys.
- Pause: resets engine, injects cleanup, keeps the device grabbed and forwards
  ordinary input through the suspended engine; `Resume` requires neutral
  physical state (`ErrNotNeutral` message otherwise). Error state can be
  retried via controller Resume (fresh adapter).
- Restore: resets/injects cleanup, ungrabs the selected device, destroys
  uinput, closes the physical fd, stops forwarding; native keyboard works
  directly. `Resume` after Restore reopens the device (or auto-selects if the
  original path disappeared), recreates/grab uinput, seeds state from
  `EVIOCGKEY`, and resumes only from neutral. This is the fail-safe ungrab
  path independent of the selected keyboard.
- Close/SIGINT/SIGTERM: releases engine-owned modifiers via Reset cleanup,
  ungrabs, destroys uinput, closes descriptors, waits for loop exit;
  idempotent. Control methods are serialized on the loop with context
  timeouts.

## Undo paths

- Tray Quit / SIGINT / SIGTERM: ungrab and uinput cleanup.
- `ultrakey restore`: release remapping, ungrab selected device, destroy uinput,
  stop forwarding; persist disabled state.
- Remove launch at login with `ultrakey login off` or delete
  `$XDG_CONFIG_HOME/autostart/ultrakey.desktop`.
- Undo temporary device ACLs with `sudo setfacl -x u:$USER /dev/input/eventN
  /dev/uinput` (or reboot); remove any installed udev rule and reload/trigger
  udev. No group membership or world permissions are changed.

## Permissions

The process needs read/write access to the selected `/dev/input/eventN` and
`/dev/uinput`; the `uinput` kernel module must be available. The backend never
calls `chmod`/`chown` and never writes udev rules; `EACCES` returns
`backend.ErrPermission` with an actionable message pointing to
`packaging/linux/README-linux.txt`.

Development/preview setup uses an explicitly authorized test device with
temporary ACLs (for example `setfacl -m u:$USER:rw` on that event node and
`/dev/uinput`). `packaging/linux/99-ultrakey-input.rules.example` is an
optional preview `uaccess` rule; it is **not** a validated least-privilege
distribution model because it grants active-seat access to keyboard event
nodes and raw uinput injection. Do not make input nodes world-readable or add
the user to a broad input group by default. A narrowly scoped supervised
helper for distribution remains an open packaging task before Linux can be
called release-ready.

## Tray/autostart/local fallback

- Tray uses `fyne.io/systray` over D-Bus StatusNotifierItem (pure Go, no GTK).
  When no tray host is visible or `--no-tray` is used, the local control
  directory commands (`status`, `pause`, `resume`, `restore`, `tap`, `login`)
  work. No display (`DISPLAY`/`WAYLAND_DISPLAY` unset) automatically runs
  headless.
- Launch at login: XDG autostart entry
  `$XDG_CONFIG_HOME/autostart/ultrakey.desktop` (mode 0644) with quoted Exec;
  off by default; disabled by removing the entry. Read state honors `Hidden`
  and `X-GNOME-Autostart-enabled`.
- Settings: `$XDG_CONFIG_HOME/Ultrakey/settings.json`, atomic.
- Packaging: tar.gz (`ultrakey-<version>-linux-<arch>.tar.gz`) with binary,
  licenses, desktop entry, and permission example.

## Hardware validation still required

One Wayland and one X11 desktop (record distro/compositor versions): two real
apps, German layout/AltGr, repeats, both release orders, physical overlap,
Pause mid-chord, restore/ungrab, process kill, unplug/replug, sleep/wake,
lock/logout, LED/Caps state, SYN_DROPPED injection, and forwarding failure.
Sleep/wake and session lock/logout are not wired to logind signals in this
preview; they rely on evdev event flow/SYN_DROPPED resync and must be verified
(and hardened if needed) on hardware. Restore while keys are physically held
releases the virtual device keys in the kernel but does not re-synthesize
presses on the native device; release and re-press a held key. See
`docs/validation.md`.

Files: `adapter.go`, `device.go`, `loop.go`, `consts.go`, `doc.go`,
`linux_test.go`.
