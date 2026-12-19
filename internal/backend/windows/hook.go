//go:build windows

package windows

import (
	"errors"
	"unsafe"

	"github.com/t128n/ultrakey/internal/backend"
	"github.com/t128n/ultrakey/internal/engine"
)

const (
	injectionFailureMessage = "Key injection failed; remapping paused. Quit other keyboard tools or restart Ultrakey."
	restoredMessage         = "Restored to native keyboard"
	sessionSuspendMessage   = "System suspended; remapping paused until resume"
	sessionLockMessage      = "Session locked; remapping paused until unlock"
)

// hookRuntime is the state owned by the locked hook thread. The hook callback
// and the message loop run serialized on that OS thread; they never access
// these fields concurrently. Only a.status is shared with other goroutines and
// protected by adapter.mu.
type hookRuntime struct {
	a         *adapter
	eng       *engine.Engine
	tracker   physicalTracker
	outputTag uintptr
	hooks     backend.Hooks

	hwnd          uintptr
	hInstance     uintptr
	classNamePtr  *uint16
	hookProc      uintptr
	wndProc       uintptr
	hook          uintptr
	sessionNotify bool

	statusState        backend.State
	statusMessage      string
	lastOwned          engine.Modifier
	pendingAutoResume  bool
	resumeAfterSession bool
	shutdownErr        error
}

func (rt *hookRuntime) publishStatus() {
	owned := rt.eng.Owned()
	st := backend.Status{
		State:          rt.statusState,
		Message:        rt.statusMessage,
		Device:         deviceLabel,
		TapAction:      rt.eng.TapAction(),
		OwnedModifiers: owned,
	}
	rt.lastOwned = owned
	rt.a.mu.Lock()
	rt.a.status = st
	rt.a.mu.Unlock()
	if rt.hooks.OnStatus != nil {
		rt.hooks.OnStatus(st)
	}
}

func (rt *hookRuntime) syncOwned() {
	if rt.eng.Owned() != rt.lastOwned && rt.statusState == backend.StateRunning {
		rt.publishStatus()
	}
}

// hookCallback is the WH_KEYBOARD_LL hook procedure. It must stay fast and
// never take a lock that is held across SendInput. Own and synthetic events
// return before touching engine or tracker state.
func (rt *hookRuntime) hookCallback(nCode int32, wParam uintptr, lParam *kbdllHookStruct) uintptr {
	if nCode < 0 || nCode != hcAction {
		if lParam == nil {
			return callNextHookEx(nCode, wParam, 0)
		}
		return callNextHookEx(nCode, wParam, uintptr(unsafe.Pointer(lParam)))
	}
	if lParam == nil {
		return callNextHookEx(nCode, wParam, 0)
	}
	rawLParam := uintptr(unsafe.Pointer(lParam))

	var down bool
	switch wParam {
	case wmKeyDown, wmSysKeyDown:
		down = true
	case wmKeyUp, wmSysKeyUp:
		down = false
	default:
		return callNextHookEx(nCode, wParam, rawLParam)
	}

	if classifyEvent(lParam.flags, lParam.dwExtraInfo, rt.outputTag) != engine.Physical {
		// Ultrakey's own tagged output and input injected by other tools
		// bypass the engine, physical tracker, and adapter locks.
		return callNextHookEx(nCode, wParam, rawLParam)
	}

	kind, physMods := rt.tracker.apply(lParam.vkCode, down)
	dec := rt.eng.Handle(engine.Event{
		Kind:         kind,
		Key:          engine.Key(lParam.vkCode),
		PhysicalMods: physMods,
		DeviceID:     deviceID,
		Origin:       engine.Physical,
	})
	if rt.pendingAutoResume {
		rt.tryAutoResume()
	}

	var result uintptr
	switch dec.Op {
	case engine.Pass:
		result = callNextHookEx(nCode, wParam, rawLParam)
	case engine.Consume:
		result = 1
	case engine.Replace:
		result = rt.applyReplace(dec, nCode, wParam, rawLParam)
	default:
		result = 1
	}
	rt.syncOwned()
	return result
}

// applyReplace delivers synthetic outputs one at a time and forwards the
// original event only after every synthetic output succeeded. Deferring the
// forward guarantees the original can always be suppressed on failure; the
// engine currently emits Forward as the last output, so native ordering is
// preserved.
func (rt *hookRuntime) applyReplace(dec engine.Decision, nCode int32, wParam, lParam uintptr) uintptr {
	forward := false
	for i, out := range dec.Outputs {
		if out.Forward {
			forward = true
			continue
		}
		if rt.injectKey(out) {
			continue
		}
		cleanup := rt.eng.OutputFailed(dec, i, rt.tracker.physicalMods())
		rt.injectCleanup(cleanup)
		rt.pendingAutoResume = false
		rt.resumeAfterSession = false
		rt.statusState = backend.StateError
		rt.statusMessage = injectionFailureMessage
		rt.publishStatus()
		return 1
	}
	if forward {
		return callNextHookEx(nCode, wParam, lParam)
	}
	return 1
}

// injectKey sends one synthetic key output tagged with this process's extra
// info marker. A single event is sent per call so partial failures are
// detectable at the exact output index.
func (rt *hookRuntime) injectKey(out engine.OutputEvent) bool {
	var in input
	in.typ = inputKeyboard
	ki := (*keybdInput)(unsafe.Pointer(&in.union))
	*ki = keybdInput{
		wVk:         uint16(out.Key),
		wScan:       uint16(mapVirtualKey(uint32(out.Key))),
		dwFlags:     0,
		time:        0,
		dwExtraInfo: rt.outputTag,
	}
	if out.Kind == engine.KeyUp {
		ki.dwFlags = keyEventFKeyUp
	}
	r, _, _ := procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(input{}))
	return r == 1
}

func (rt *hookRuntime) injectCleanup(outputs []engine.OutputEvent) {
	for _, out := range outputs {
		if out.Forward {
			continue
		}
		_ = rt.injectKey(out)
	}
}

func (rt *hookRuntime) pause() error {
	rt.pendingAutoResume = false
	rt.resumeAfterSession = false
	outputs := rt.eng.Reset(rt.tracker.physicalMods())
	rt.injectCleanup(outputs)
	rt.statusState = backend.StatePaused
	rt.statusMessage = ""
	rt.publishStatus()
	return nil
}

func (rt *hookRuntime) restore() error {
	rt.pendingAutoResume = false
	rt.resumeAfterSession = false
	outputs := rt.eng.Reset(rt.tracker.physicalMods())
	rt.injectCleanup(outputs)
	rt.statusState = backend.StatePaused
	rt.statusMessage = restoredMessage
	rt.publishStatus()
	return nil
}

func (rt *hookRuntime) resume() error {
	err := rt.eng.Resume()
	switch {
	case err == nil:
		rt.pendingAutoResume = false
		rt.resumeAfterSession = false
		rt.statusState = backend.StateRunning
		rt.statusMessage = ""
		rt.publishStatus()
		return nil
	case errors.Is(err, engine.ErrNotNeutral):
		return &backend.Error{
			Kind:    backend.ErrNotNeutral,
			Message: "Release all keys and modifiers before resuming Ultrakey.",
			Err:     err,
		}
	case errors.Is(err, engine.ErrNotSuspended):
		// Resume while already running is a no-op.
		rt.pendingAutoResume = false
		rt.resumeAfterSession = false
		if rt.statusState != backend.StateRunning {
			rt.statusState = backend.StateRunning
			rt.statusMessage = ""
			rt.publishStatus()
		}
		return nil
	default:
		return &backend.Error{
			Message: "Ultrakey could not resume keyboard remapping. Restart Ultrakey.",
			Err:     err,
		}
	}
}

func (rt *hookRuntime) setTapAction(action engine.TapAction) error {
	if err := rt.eng.SetTapAction(action); err != nil {
		return &backend.Error{
			Kind:    backend.ErrUnsupported,
			Message: "Unknown tap action; choose Escape or Caps Lock.",
			Err:     err,
		}
	}
	rt.publishStatus()
	return nil
}

func (rt *hookRuntime) tryAutoResume() bool {
	if !rt.pendingAutoResume {
		return false
	}
	if err := rt.eng.Resume(); err != nil {
		if errors.Is(err, engine.ErrNotNeutral) {
			return false
		}
		rt.pendingAutoResume = false
		return false
	}
	rt.pendingAutoResume = false
	rt.resumeAfterSession = false
	rt.statusState = backend.StateRunning
	rt.statusMessage = ""
	rt.publishStatus()
	return true
}

// suspendForSession releases remapping and owned modifiers for system suspend,
// session lock, or logoff. Only a currently running remapper is scheduled to
// auto-resume after resume/unlock; manual pauses and error states stay put.
func (rt *hookRuntime) suspendForSession(message string) {
	wasRunning := rt.statusState == backend.StateRunning
	if wasRunning {
		rt.resumeAfterSession = true
	}
	if rt.statusState == backend.StateError {
		rt.resumeAfterSession = false
	}
	outputs := rt.eng.Reset(rt.tracker.physicalMods())
	rt.injectCleanup(outputs)
	rt.pendingAutoResume = false
	if wasRunning || rt.resumeAfterSession {
		rt.statusState = backend.StatePaused
		rt.statusMessage = message
		rt.publishStatus()
	}
}

func (rt *hookRuntime) resumeAfterSessionEvent() {
	if !rt.resumeAfterSession {
		return
	}
	rt.pendingAutoResume = true
	rt.tryAutoResume()
}

func (rt *hookRuntime) emergencyRelease() {
	rt.pendingAutoResume = false
	rt.resumeAfterSession = false
	outputs := rt.eng.Reset(rt.tracker.physicalMods())
	rt.injectCleanup(outputs)
}

// windowCallback receives power, session, and end-session notifications on
// the hooked thread.
func (rt *hookRuntime) windowCallback(hwnd uintptr, message uint32, wParam, lParam uintptr) uintptr {
	switch message {
	case wmQueryEndSession:
		return 1
	case wmEndSession:
		if wParam != 0 {
			rt.emergencyRelease()
			postMessage(rt.hwnd, wmAppClose, 0, 0)
		}
		return 0
	case wmClose:
		postMessage(rt.hwnd, wmAppClose, 0, 0)
		return 0
	case wmDestroy:
		return 0
	case wmPowerBroadcast:
		switch uint32(wParam) {
		case pbtAPMSuspend:
			rt.suspendForSession(sessionSuspendMessage)
		case pbtAPMResumeAutomatic, pbtAPMResumeSuspend, pbtAPMResumeCritical:
			rt.resumeAfterSessionEvent()
		}
		return 1
	case wmWTSSessionChange:
		switch uint32(wParam) {
		case wtsSessionLock:
			rt.suspendForSession(sessionLockMessage)
		case wtsSessionLogoff, wtsSessionTerminate:
			rt.suspendForSession(sessionLockMessage)
		case wtsSessionUnlock:
			rt.resumeAfterSessionEvent()
		}
		return 0
	default:
		r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(message), wParam, lParam)
		return r
	}
}
