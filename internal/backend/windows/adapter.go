//go:build windows

package windows

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"

	xwindows "golang.org/x/sys/windows"

	"github.com/t128n/ultrakey/internal/backend"
	"github.com/t128n/ultrakey/internal/engine"
)

type lifecycle uint8

const (
	lifeNew lifecycle = iota
	lifeStarting
	lifeRunning
	lifeClosed
)

type commandKind uint8

const (
	cmdPause commandKind = iota
	cmdResume
	cmdRestore
	cmdSetTapAction
)

type command struct {
	kind  commandKind
	tap   engine.TapAction
	reply chan error
}

type setupResult struct {
	hwnd     uintptr
	threadID uint32
	err      error
}

type adapter struct {
	outputTag uintptr

	mu        sync.Mutex
	state     lifecycle
	status    backend.Status
	hwnd      uintptr
	threadID  uint32
	loopDone  chan struct{}
	startDone chan struct{}
	closeErr  error
	closeOnce sync.Once

	cmds chan *command
}

var windowClassSeq uint64

// New returns a fresh Windows keyboard backend adapter. A new adapter is used
// for each start or retry.
func New() backend.Adapter {
	tag := makeOutputTag(xwindows.GetCurrentProcessId())
	return &adapter{
		outputTag: tag,
		state:     lifeNew,
		status: backend.Status{
			State:     backend.StateStopped,
			Device:    deviceLabel,
			TapAction: engine.TapEscape,
		},
		cmds: make(chan *command, 16),
	}
}

func defaultConfig() engine.Config {
	return engine.Config{
		CapsKey: vkCapital,
		Chord: []engine.ChordModifier{
			{Mod: engine.ModCtrl, Key: vkLControl},
			{Mod: engine.ModAlt, Key: vkLMenu},
			{Mod: engine.ModShift, Key: vkLShift},
		},
		TapAction: engine.TapEscape,
		TapKey:    vkEscape,
	}
}

// Start validates the requested configuration, creates the hidden message
// window and low-level keyboard hook on a locked thread, and returns once the
// hook is live and the message loop is ready.
func (a *adapter) Start(ctx context.Context, opts backend.Options, hooks backend.Hooks) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return &backend.Error{
			Message: "Startup was cancelled before the Windows keyboard hook was installed.",
			Err:     err,
		}
	}

	eng, err := engine.New(defaultConfig())
	if err != nil {
		return &backend.Error{
			Message: "Ultrakey could not initialize its Windows key rules. Restart Ultrakey; if the problem continues, report this error.",
			Err:     err,
		}
	}
	if err := eng.SetTapAction(opts.TapAction); err != nil {
		return &backend.Error{
			Kind:    backend.ErrUnsupported,
			Message: "Unknown tap action; choose Escape or Caps Lock.",
			Err:     err,
		}
	}

	loopDone := make(chan struct{})
	startDone := make(chan struct{})
	a.mu.Lock()
	if a.state != lifeNew {
		a.mu.Unlock()
		return &backend.Error{
			Message: "Ultrakey's Windows keyboard hook has already been started or closed. Create a new adapter to start again.",
		}
	}
	a.state = lifeStarting
	a.loopDone = loopDone
	a.startDone = startDone
	a.mu.Unlock()
	defer close(startDone)

	ready := make(chan setupResult, 1)
	go func() {
		a.runLoop(eng, opts, hooks, ready)
		close(loopDone)
	}()

	res := <-ready
	if res.err != nil {
		a.mu.Lock()
		a.state = lifeClosed
		a.mu.Unlock()
		return res.err
	}

	a.mu.Lock()
	a.state = lifeRunning
	a.hwnd = res.hwnd
	a.threadID = res.threadID
	a.mu.Unlock()

	go func() {
		select {
		case <-ctx.Done():
			a.requestClose()
		case <-loopDone:
		}
	}()
	return nil
}

func (a *adapter) Pause(ctx context.Context) error {
	return a.doCommand(ctx, &command{kind: cmdPause})
}

func (a *adapter) Resume(ctx context.Context) error {
	return a.doCommand(ctx, &command{kind: cmdResume})
}

func (a *adapter) Restore(ctx context.Context) error {
	return a.doCommand(ctx, &command{kind: cmdRestore})
}

func (a *adapter) SetTapAction(ctx context.Context, action engine.TapAction) error {
	return a.doCommand(ctx, &command{kind: cmdSetTapAction, tap: action})
}

func (a *adapter) Status() backend.Status {
	a.mu.Lock()
	st := a.status
	a.mu.Unlock()
	return st
}

// Close stops the message loop, releases owned modifiers, removes the hook,
// destroys the hidden window, publishes StateStopped, and waits for the hooked
// thread to exit. It is safe to call more than once.
func (a *adapter) Close() error {
	a.mu.Lock()
	switch a.state {
	case lifeNew:
		a.state = lifeClosed
		a.mu.Unlock()
		return nil
	case lifeStarting:
		startDone := a.startDone
		a.mu.Unlock()
		if startDone != nil {
			<-startDone
		}
		return a.Close()
	case lifeRunning:
		a.state = lifeClosed
		done := a.loopDone
		a.mu.Unlock()
		a.requestClose()
		if done != nil {
			<-done
		}
		return a.closeResult()
	case lifeClosed:
		done := a.loopDone
		a.mu.Unlock()
		if done != nil {
			<-done
		}
		return a.closeResult()
	default:
		a.mu.Unlock()
		return nil
	}
}

func (a *adapter) closeResult() error {
	a.mu.Lock()
	err := a.closeErr
	a.mu.Unlock()
	return err
}

func (a *adapter) requestClose() {
	a.mu.Lock()
	hwnd := a.hwnd
	threadID := a.threadID
	a.mu.Unlock()
	if hwnd == 0 && threadID == 0 {
		return
	}
	a.closeOnce.Do(func() {
		if !postMessage(hwnd, wmAppClose, 0, 0) && threadID != 0 {
			postThreadMessage(threadID, wmAppClose, 0, 0)
		}
	})
}

func errNotRunning() error {
	return &backend.Error{
		Kind:    backend.ErrNotRunning,
		Message: "Ultrakey's Windows keyboard hook is not running.",
	}
}

func controlContextError(err error) error {
	message := "The request was cancelled before the Windows input loop responded."
	if errors.Is(err, context.DeadlineExceeded) {
		message = "The Windows input loop did not respond before the request timed out."
	}
	return &backend.Error{Message: message, Err: err}
}

func (a *adapter) doCommand(ctx context.Context, cmd *command) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return controlContextError(err)
	}

	a.mu.Lock()
	if a.state != lifeRunning {
		a.mu.Unlock()
		return errNotRunning()
	}
	hwnd := a.hwnd
	threadID := a.threadID
	done := a.loopDone
	a.mu.Unlock()

	cmd.reply = make(chan error, 1)
	select {
	case a.cmds <- cmd:
	case <-ctx.Done():
		return controlContextError(ctx.Err())
	case <-done:
		return errNotRunning()
	}

	if !postMessage(hwnd, wmAppWake, 0, 0) && threadID != 0 {
		postThreadMessage(threadID, wmAppWake, 0, 0)
	}

	select {
	case err := <-cmd.reply:
		return err
	case <-done:
		select {
		case err := <-cmd.reply:
			return err
		default:
			return errNotRunning()
		}
	case <-ctx.Done():
		return controlContextError(ctx.Err())
	}
}

func (a *adapter) runLoop(eng *engine.Engine, opts backend.Options, hooks backend.Hooks, ready chan<- setupResult) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	rt := &hookRuntime{
		a:         a,
		eng:       eng,
		tracker:   newPhysicalTracker(),
		outputTag: a.outputTag,
		hooks:     hooks,
	}
	if err := rt.setup(); err != nil {
		_ = rt.cleanupResources()
		rt.statusState = backend.StateError
		rt.statusMessage = err.Error()
		rt.publishStatus()
		ready <- setupResult{err: err}
		return
	}

	if opts.Enabled {
		rt.statusState = backend.StateRunning
		rt.statusMessage = ""
	} else {
		rt.injectCleanup(rt.eng.Reset(0))
		rt.statusState = backend.StatePaused
		rt.statusMessage = ""
	}
	rt.publishStatus()
	ready <- setupResult{hwnd: rt.hwnd, threadID: xwindows.GetCurrentThreadId()}

	rt.pump()
	rt.shutdown()

	a.mu.Lock()
	a.closeErr = rt.shutdownErr
	a.mu.Unlock()
}

func (rt *hookRuntime) setup() error {
	rt.hookProc = xwindows.NewCallback(rt.hookCallback)
	rt.wndProc = xwindows.NewCallback(rt.windowCallback)

	hInstance, _, _ := procGetModuleHandleW.Call(0)
	if hInstance == 0 {
		return &backend.Error{
			Message: "Could not locate the Ultrakey program module for the Windows keyboard hook. Restart Ultrakey; if the problem continues, report this error.",
		}
	}
	rt.hInstance = hInstance

	className := fmt.Sprintf("UltrakeyPowerWindow_%d_%d", xwindows.GetCurrentProcessId(), atomic.AddUint64(&windowClassSeq, 1))
	classNamePtr, err := xwindows.UTF16PtrFromString(className)
	if err != nil {
		return &backend.Error{
			Message: "Could not prepare Ultrakey's Windows message window. Restart Ultrakey.",
			Err:     err,
		}
	}
	titlePtr, err := windowTitlePtr()
	if err != nil {
		return &backend.Error{
			Message: "Could not prepare Ultrakey's Windows message window. Restart Ultrakey.",
			Err:     err,
		}
	}

	wc := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		lpfnWndProc:   rt.wndProc,
		hInstance:     hInstance,
		lpszClassName: classNamePtr,
	}
	atom, _, regErr := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	if atom == 0 {
		return &backend.Error{
			Message: fmt.Sprintf("Could not register Ultrakey's Windows message window (%s). Restart Ultrakey; if the problem continues, report this error.", winErrText(regErr)),
			Err:     regErr,
		}
	}
	rt.classNamePtr = classNamePtr

	hwnd, _, createErr := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(classNamePtr)),
		uintptr(unsafe.Pointer(titlePtr)),
		0,
		0, 0, 0, 0,
		0, 0,
		hInstance,
		0,
	)
	if hwnd == 0 {
		return &backend.Error{
			Message: fmt.Sprintf("Could not create Ultrakey's Windows message window (%s). Restart Ultrakey; if the problem continues, report this error.", winErrText(createErr)),
			Err:     createErr,
		}
	}
	rt.hwnd = hwnd

	// Session notifications are optional; power broadcasts still work without
	// them if the API is unavailable.
	if procWTSRegisterSessionNotification.Find() == nil {
		r, _, _ := procWTSRegisterSessionNotification.Call(hwnd, notifyForThisSession)
		if r != 0 {
			rt.sessionNotify = true
		}
	}

	hook, _, hookErr := procSetWindowsHookExW.Call(
		whKeyboardLL,
		rt.hookProc,
		hInstance,
		0,
	)
	if hook == 0 {
		message := fmt.Sprintf("Could not install the Windows keyboard hook (%s). Close other keyboard-remapping or macro tools and retry; if it still fails, restart Ultrakey or check your security software.", winErrText(hookErr))
		var kind error
		if errors.Is(hookErr, xwindows.ERROR_ACCESS_DENIED) {
			kind = backend.ErrPermission
		}
		return &backend.Error{Kind: kind, Message: message, Err: hookErr}
	}
	rt.hook = hook
	return nil
}

func (rt *hookRuntime) cleanupResources() error {
	var firstErr error
	if rt.hook != 0 {
		r, _, callErr := procUnhookWindowsHookEx.Call(rt.hook)
		rt.hook = 0
		if r == 0 {
			firstErr = &backend.Error{
				Message: fmt.Sprintf("Ultrakey could not remove the Windows keyboard hook (%s). Restart Ultrakey to restore native keyboard behavior.", winErrText(callErr)),
				Err:     callErr,
			}
		}
	}
	if rt.sessionNotify {
		procWTSUnRegisterSessionNotification.Call(rt.hwnd)
		rt.sessionNotify = false
	}
	if rt.hwnd != 0 {
		procDestroyWindow.Call(rt.hwnd)
		rt.hwnd = 0
	}
	if rt.classNamePtr != nil {
		procUnregisterClassW.Call(uintptr(unsafe.Pointer(rt.classNamePtr)), rt.hInstance)
		rt.classNamePtr = nil
	}
	return firstErr
}

func (rt *hookRuntime) shutdown() {
	rt.pendingAutoResume = false
	rt.resumeAfterSession = false
	outputs := rt.eng.Reset(rt.tracker.physicalMods())
	rt.injectCleanup(outputs)
	if err := rt.cleanupResources(); err != nil {
		rt.shutdownErr = err
	}
	rt.statusState = backend.StateStopped
	rt.statusMessage = ""
	rt.publishStatus()
}

func (rt *hookRuntime) pump() {
	for {
		var m msg
		r, _, callErr := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		n := int32(r)
		if n == 0 {
			return
		}
		if n == -1 {
			rt.shutdownErr = &backend.Error{
				Message: fmt.Sprintf("Windows stopped delivering input messages (%s). Restart Ultrakey.", winErrText(callErr)),
				Err:     callErr,
			}
			return
		}
		if m.message == wmAppClose {
			return
		}
		if m.message == wmAppWake {
			rt.drainCommands()
			continue
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func (rt *hookRuntime) drainCommands() {
	for {
		select {
		case cmd := <-rt.a.cmds:
			var err error
			switch cmd.kind {
			case cmdPause:
				err = rt.pause()
			case cmdResume:
				err = rt.resume()
			case cmdRestore:
				err = rt.restore()
			case cmdSetTapAction:
				err = rt.setTapAction(cmd.tap)
			default:
				err = &backend.Error{Message: "Unknown Windows input control command."}
			}
			if cmd.reply != nil {
				cmd.reply <- err
			}
		default:
			return
		}
	}
}
