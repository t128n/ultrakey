//go:build linux && (amd64 || arm64 || riscv64 || loong64)

// Package linux implements Ultrakey's native input adapter for Linux using the
// evdev input interface and a uinput virtual keyboard. It is pure Go (no cgo)
// and talks to the kernel through golang.org/x/sys/unix and the ioctl numbers
// defined in this package. It currently supports little-endian 64-bit Linux
// targets using asm-generic ioctl encoding (amd64, arm64, riscv64, loong64);
// amd64 is the primary target.
//
// # Input model and setup order
//
// The adapter opens one physical evdev keyboard node with
// O_RDWR|O_NONBLOCK|O_CLOEXEC (read/write is needed for EVIOCGRAB, EVIOCGKEY
// queries, and writing EV_LED events back to the physical keyboard). It then
// creates a virtual keyboard on /dev/uinput named "Ultrakey Virtual Keyboard"
// and only after that succeeds does it exclusively grab the physical device
// with EVIOCGRAB. The virtual keyboard advertises EV_SYN and EV_KEY, copies
// the physical device's EV_KEY key bitmap, forwards EV_MSC scan events when
// the physical device supports them, and copies EV_LED bits plus EV_LED when
// present so desktop LED changes can be relayed back to the physical keyboard.
// EV_REP is intentionally not advertised on the virtual device: the adapter
// forwards the physical device's own repeat edges (EV_KEY value 2) through the
// engine, and enabling kernel autorepeat on the virtual device as well would
// generate duplicate repeats. Input core still delivers EV_KEY value 2 to
// handlers without EV_REP.
//
// Every physical EV_KEY edge becomes one engine.Event (0=KeyUp, 1=KeyDown,
// 2=KeyRepeat, Origin Physical, DeviceID set to the selected /dev/input path,
// Key set to the Linux evdev key code). Physical modifiers are tracked from
// physical edges (left/right Ctrl, Alt, Shift, Meta) and passed as
// PhysicalMods. Engine decisions are applied per event:
//
//   - Pass: write the original raw input_event unchanged to uinput.
//   - Consume: write nothing for that edge.
//   - Replace: for each output in order, Forward outputs write the original
//     raw event unchanged and synthetic outputs write an EV_KEY event with
//     value 1 (KeyDown) or 0 (KeyUp); Replace outputs never contain repeats.
//
// Raw non-key events that the virtual device advertised (EV_MSC and EV_LED)
// are forwarded as-is. SYN_REPORT packet boundaries are preserved: forwarded
// and synthetic events accumulate until the physical SYN_REPORT, at which
// point one SYN_REPORT is written to the virtual keyboard (even if every key
// edge in the packet was consumed). During SYN_DROPPED recovery,
// non-SYN_REPORT events are discarded through the next SYN_REPORT.
//
// # Device selection
//
// Options.Device selects an exact /dev/input/eventN path, but the node must
// still look like an ordinary keyboard (otherwise grabbing a mouse or an
// unrelated device would break native input). When Options.Device is empty
// the adapter scans /dev/input/event* in ascending numeric event number
// order and picks the first device that satisfies all of the following:
//
//   - its EVIOCGNAME is not "Ultrakey Virtual Keyboard" (our own virtual
//     device is always excluded);
//   - it advertises EV_KEY;
//   - it does not advertise pointer axes (EV_REL or EV_ABS), excluding mice,
//     touchpads, tablets, and consumer-only/pointer-like nodes;
//   - its EV_KEY bitmap contains every letter key (KEY_Q..KEY_P, KEY_A..KEY_K
//     and KEY_Z..KEY_M, i.e. all A-Z), KEY_SPACE, KEY_ENTER, and KEY_LEFTSHIFT,
//     excluding consumer-control-only devices.
//
// The first matching node wins; discovery order is deterministic. Explicit
// selection is validated by the same rule and fails with an actionable error
// naming the node, its reported name, and the failed rule. Resuming after
// Restore reopens the originally requested path; if that node is gone
// (ENOENT/ENODEV/ENXIO) it falls back to auto-selection so a replugged
// keyboard can be picked up at a new event number.
//
// # Engine configuration
//
// Linux evdev key codes are used directly as engine.Key values:
// CapsKey=KEY_CAPSLOCK(58); Chord modifiers Ctrl=KEY_LEFTCTRL(29),
// Alt=KEY_LEFTALT(56), Shift=KEY_LEFTSHIFT(42), Super=KEY_LEFTMETA(125), in
// that order; TapEscape emits KEY_ESC(1); TapCapsLock emits CapsKey. Only the
// left-side modifier keys are synthesized by the engine, while physical
// modifier tracking covers both left and right versions.
//
// # Suspension, reset, restore, and error semantics
//
// If Options.Enabled is false the engine starts suspended via Reset(0) and
// the adapter reports StatePaused while still grabbing and forwarding input
// through the suspended engine. Pause resets the engine, injects any cleanup
// (release of engine-owned modifiers that are not physically held), keeps the
// device grabbed and forwarding ordinary input through the suspended engine,
// and reports StatePaused. Resume requires a neutral keyboard (no tracked
// pressed keys or modifiers) and otherwise returns an actionable
// backend.ErrNotNeutral error. A physical SYN_DROPPED discards events through
// the next SYN_REPORT, then queries EVIOCGKEY, updates physical modifiers and
// pressed-key tracking (eng.Reset plus eng.SyncDevice), injects cleanup
// outputs, explicitly releases any tracked virtual key that is no longer
// physically down (so a release swallowed by the dropped window is never
// silently lost), writes a SYN_REPORT to uinput, and remains suspended with
// automatic resume once the keyboard is neutral. The status message reports
// this state.
//
// Restore resets the engine and injects cleanup outputs, ungrabs the physical
// device, destroys and closes uinput, closes the physical fd, stops
// forwarding, and reports StatePaused with "Restored to native keyboard".
// Resume after Restore reopens the selected device (or auto-selects again if
// the original path is missing), recreates uinput, grabs the device, seeds
// physical key state from EVIOCGKEY, and resumes only from neutral.
//
// If a write to uinput fails or is short, the adapter calls
// eng.OutputFailed for a partially applied Replace decision (appliedCount is
// the number of outputs from the front of the decision that were delivered),
// injects the returned cleanup outputs best-effort, then ungrabs the physical
// device, destroys uinput, closes the physical fd, and enters an error state
// with an actionable message. On ENODEV/EIO/EOF, poll hangup, or a failed
// EVIOCGKEY query the keyboard is treated as removed: engine cleanup is
// emitted best-effort, the device is ungrabbed/closed and uinput destroyed
// (closing a uinput device makes input core synthesize releases for keys still
// down on it), and the status reports "Keyboard disconnected: <path>;
// reconnect and choose Resume/Restart". Close releases engine-owned modifiers
// via Reset cleanup, ungrabs, destroys uinput, closes the physical fd, and
// waits for the loop goroutine to exit; it is idempotent. Control methods are
// serialized on the loop, respect context cancellation/timeouts, and never
// touch devices directly from the caller's goroutine. Hooks.OnStatus is
// invoked from the loop goroutine and must return quickly without blocking or
// calling adapter control methods/Close (calling Status is safe).
//
// # Permissions
//
// The process needs read/write access to the selected /dev/input/eventN node
// and to /dev/uinput, and the kernel must provide the uinput module. This
// package never calls chmod/chown and never writes udev rules; permission
// failures return backend.Error with Kind backend.ErrPermission and point at
// docs/linux.md and device access (for example membership in an input/uinput
// group or a user-installed udev rule granting access).
//
// # Verification status and hardware risks
//
// No real keyboard or /dev/uinput device is exercised by the automated tests;
// they only cover constants, struct encoding, key mapping, and selection
// parsing. Unverified on hardware: Caps Lock tap latching (TapCapsLock is
// supported and selectable; latch/LED behavior still requires hardware
// validation), LED synchronization from uinput
// reads back to the physical keyboard (best effort, write errors ignored),
// SYN_DROPPED recovery, hotplug disconnects, and uinput timing. Restoring or
// failing while keys or modifiers are physically held releases the virtual
// device's keys in the kernel but does not re-synthesize presses on the
// native device; the user may need to release and press a held key again.
// Adapters using this backend should treat those paths as requiring hardware
// validation.
package linux
