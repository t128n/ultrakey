// Package darwin implements the macOS native input backend for Ultrakey.
//
// # Architecture: temporary HID Caps Lock remap + active CGEventTap
//
// macOS latches Caps Lock and toggles its LED below every CGEventTap, so
// suppressing Caps Lock events in an event tap alone cannot stop the latch.
// The backend follows the architecture used by Hyperkey.app and the small
// Hyperkey implementations:
//
//  1. While remapping is active, keyboard IOHIDServiceClient services receive
//     the temporary Apple UserKeyMapping property remapping HID Caps Lock
//     (page 0x07, usage 0x39) to F19 (usage 0x6E). This prevents macOS from
//     ever latching Caps Lock or toggling its LED.
//  2. A CGEventTap active filter at kCGSessionEventTap swallows the F19
//     keyDown/keyUp/keyRepeat events and feeds them to the shared Go engine as
//     Caps Lock edges. While the engine is Chorded, key-down events have the
//     four chord flags (Control|Alternate|Shift|Command) ORed into
//     CGEventFlags with CGEventSetFlags.
//  3. The temporary HID remap is cleared on Pause, Restore, Close, shutdown,
//     and context cancellation, and is cleared before being applied at start
//     to recover from an unclean exit. IOHIDManager matching keyboard devices
//     stays open only to refresh the remap when a keyboard is added or removed.
//
// Native Caps Lock CoreGraphics events are passed through untouched: physical
// Caps Lock was remapped to F19 at the HID level, while a programmatic Caps
// Lock toggle from the Caps Lock tap action should reach applications. The
// Caps Lock tap action toggles the real OS lock/LED state via
// IOHIDGetModifierLockState / IOHIDSetModifierLockState on IOHIDSystem. The
// Escape tap action posts tagged synthetic key-down/up events at
// kCGSessionEventTap.
//
// Both the event tap and IOHIDManager run on a dedicated goroutine locked to
// one OS thread with its own CFRunLoop. The loop runs in short slices and
// drains control commands between slices, so Pause, Resume, Restore,
// SetTapAction, Close, and HID device callbacks serialize with the tap
// callback on one thread.
//
// Physical modifier keys are tracked from flagsChanged events and feed the
// shared engine's physical-overlap transitions. Key-up and flagsChanged events
// keep their native flags. No global synthetic modifier key events are posted
// or latched. Engine synthetic modifier outputs are ignored in flags mode.
//
// # Reference implementations
//
// Reverse-engineered and open-source findings:
//   - Hyperkey.app (com.knollsoft.Hyperkey 1.56) uses IOHIDManager for raw
//     Caps Lock state, CGEventSetFlags in its session event tap, IOKit
//     IOHIDServiceClientSetProperty on GenericDesktop/Keyboard services with
//     UserKeyMapping dictionaries (HIDKeyboardModifierMappingSrc/Dst), and
//     IOHIDGetModifierLockState/IOHIDSetModifierLockState on IOHIDSystem.
//   - rymawby/hyperkey and feedthejim/hyperkey (MIT) remap Caps Lock to F18 or
//     F19 at the HID level and use a CGEventTap to swallow the remapped key and
//     add hyper flags, explicitly because the Caps Lock LED/latch happens below
//     every event tap. n0an/HyperKey (MIT) shows the minimal IOHIDManager +
//     CGEventTap flag approach.
//   - PowerToys Keyboard Manager reinforces the robustness contract: the
//     original event is suppressed only when a remap applies, injected events
//     carry a process-specific tag, injection failure must clean up or suspend
//     rather than strand keys, and release/reset behavior is explicit.
//     Ultrakey adapts those findings to its shared Go engine and flags-mode
//     tap without borrowing implementation code.
//
// # Permissions
//
// Start checks AXIsProcessTrusted (ApplicationServices) before creating any
// tap, HID manager, or mapping. If false, Start returns an error wrapping
// backend.ErrPermission with instructions to drag Ultrakey into Accessibility,
// and does not call AXIsProcessTrustedWithOptions. IOHIDManagerOpen or the
// UserKeyMapping property write can fail; that returns an actionable
// ErrPermission message and the tray/controller retries after access is
// granted. Some macOS versions may also list Input Monitoring.
//
// # Synthetic events, tagging, and foreign events
//
// Synthetic keyboard events posted by this backend use a process-specific
// kCGEventSourceUserData tag (high-bit magic "ULKY" XOR pid). The tap checks
// that tag first and returns own events unchanged without touching the engine,
// so posted tap actions reach their destination without recursion. Other
// processes' synthetic events are classified by kCGEventSourceStateID and
// passed unchanged when not HID-sourced.
//
// # Tap timeout/disable, Pause, Resume, Restore, Close
//
// On kCGEventTapDisabledByTimeout or kCGEventTapDisabledByUserInput the tap
// clears the HID remap, resets the engine, re-enables the tap, reports paused
// status, and auto-resumes only from neutral state on timeout. Pause resets
// ownership, clears the remap, and suspends; Restore clears the remap and
// disables the tap; Resume checks HID/CG neutrality and reapplies the remap
// after the tap is live. Close clears the remap, destroys the HID manager and
// tap, releases the run loop, and stops the locked thread.
//
// # Hardware validation gaps
//
// Automated tests cover pure normalization/translation logic. Live dev-app
// checks verified HID UserKeyMapping apply/clear, the real event tap path with
// HID-source F19 events, chord flags reaching a native AppKit menu key
// equivalent, Escape and Caps Lock tap actions, and Pause/Resume/Restore.
// Physical Caps Lock presses on built-in, USB, and Bluetooth keyboards,
// TCC prompt behavior, real physical modifier overlap, sleep/wake, tap
// timeout, and forced-quit recovery still require the validation matrix.
package darwin
