// Package windows implements Ultrakey's native Windows keyboard backend using
// a WH_KEYBOARD_LL hook and SendInput.
//
// # Architecture
//
// Start launches a dedicated goroutine locked to one OS thread. That thread
// owns a hidden top-level message window, installs the low-level keyboard
// hook, and pumps the Win32 message loop. All engine calls, physical-state
// tracking, and SendInput calls happen on that hooked thread: the low-level
// hook callback runs there, and control commands (Pause, Resume, Restore,
// SetTapAction, Close) and power/session notifications are marshaled onto it
// through the window message queue. No lock is held across SendInput.
//
// # Hook contract
//
// The hook observes WM_KEYDOWN/WM_SYSKEYDOWN and WM_KEYUP/WM_SYSKEYUP. Events
// are classified by their dwExtraInfo marker and LLKHF_INJECTED flags before
// touching any adapter state:
//
//   - Events carrying this process's output tag are Origin OwnOutput. They
//     bypass the engine and physical tracker and are forwarded unchanged with
//     CallNextHookEx.
//   - Other injected events (including lower-integrity injection) are Origin
//     Synthetic. They also bypass the engine and are forwarded unchanged.
//   - Hardware events are Origin Physical. They update the physical modifier
//     and repeat tracker, are fed to the engine even while remapping is
//     suspended (so neutral checks track what is really held), and are then
//     passed, consumed, or replaced per the engine decision.
//
// Physical modifier state comes from observed hardware edges, not from
// GetKeyState/GetAsyncKeyState. It is initialized as neutral when the hook
// starts; the hook API does not replay keys already held at installation time.
// Left and right Ctrl/Alt/Shift/Win are tracked separately and OR-ed into
// ModCtrl/ModAlt/ModShift/ModSuper. Options.Device is ignored because the hook
// observes every keyboard attached to the desktop session.
//
// # Injection and failure handling
//
// Synthetic outputs are sent one at a time with SendInput and carry a
// process-specific dwExtraInfo tag so our own nested hook callbacks can pass
// them straight through without re-entering the engine or any adapter lock.
// If an injection fails, Engine.OutputFailed reconciles the partially applied
// decision, cleanup releases are injected best-effort, the original suppressed
// event is never passed to CallNextHookEx, and the backend enters the error
// state with the engine suspended. Ordinary keyboard input continues to pass.
//
// # Power and session changes
//
// The hidden top-level window receives WM_POWERBROADCAST suspend/resume
// notifications and, when WTSRegisterSessionNotification succeeds,
// WM_WTSSESSION_CHANGE lock/unlock/logoff notifications. Suspend or lock
// resets the engine and releases owned synthetic modifiers. If remapping was
// running before the suspend/lock, resume/unlock re-enables remapping
// automatically once no physical key or modifier is held; releases are
// observed because physical events continue to flow through the engine while
// it is suspended. Manual pauses and error states are not auto-resumed.
// WM_QUERYENDSESSION and WM_ENDSESSION also release owned modifiers and shut
// the loop down. If WTS registration is unavailable, only power broadcasts and
// end-session messages are handled. Process termination without a Windows
// message (for example a hard kill) cannot release injected modifiers.
//
// # Unverified hardware state
//
// Caps Lock tap behavior is supported and selectable alongside Escape. Real
// hardware injection/latch behavior has not been validated by these unit
// tests, which cover only pure state helpers and never install a hook or
// inject input.
package windows
