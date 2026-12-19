//go:build linux && (amd64 || arm64 || riscv64 || loong64)

package linux

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/t128n/ultrakey/internal/backend"
	"github.com/t128n/ultrakey/internal/engine"
)

const (
	controlTimeout = 5 * time.Second
	pollTimeoutMs  = 20
)

type commandKind uint8

const (
	cmdPause commandKind = iota
	cmdResume
	cmdRestore
	cmdSetTap
	cmdClose
)

// controlCommand is serialized onto the input loop goroutine.
type controlCommand struct {
	kind   commandKind
	ctx    context.Context
	action engine.TapAction
	resp   chan error
}

var errLoopStopped = &backend.Error{
	Kind:    backend.ErrNotRunning,
	Message: "Linux input loop has stopped; restart Ultrakey.",
}

type adapter struct {
	mu       sync.Mutex
	status   backend.Status
	hooks    backend.Hooks
	started  bool
	closed   bool
	cmdCh    chan *controlCommand
	loopDone chan struct{}
}

// New returns an idle Linux evdev/uinput adapter. Call Start to set up and
// capture a keyboard. Start must only be called once per adapter.
func New() backend.Adapter {
	return &adapter{
		status: backend.Status{
			State:   backend.StateStopped,
			Message: "Not started",
		},
	}
}

func validateTapAction(action engine.TapAction) error {
	switch action {
	case engine.TapEscape, engine.TapCapsLock:
		return nil
	default:
		return &backend.Error{
			Kind:    backend.ErrUnsupported,
			Message: fmt.Sprintf("Unsupported tap action %d; use TapEscape or TapCapsLock.", uint8(action)),
		}
	}
}

func (a *adapter) recordStartError(err error) {
	a.mu.Lock()
	if !a.started {
		a.status = backend.Status{
			State:   backend.StateError,
			Message: err.Error(),
		}
	}
	a.mu.Unlock()
}

// Start opens and validates the selected keyboard, creates the uinput virtual
// keyboard, grabs the physical device, and launches the input loop. It returns
// once setup has succeeded or failed with an actionable error.
func (a *adapter) Start(ctx context.Context, opts backend.Options, hooks backend.Hooks) error {
	if ctx == nil {
		ctx = context.Background()
	}
	a.mu.Lock()
	if a.started {
		a.mu.Unlock()
		return &backend.Error{
			Kind:    backend.ErrUnsupported,
			Message: "Linux input backend is already started; create a new adapter instead of starting it twice.",
		}
	}
	if a.closed {
		a.mu.Unlock()
		return &backend.Error{
			Kind:    backend.ErrNotRunning,
			Message: "Linux input backend is closed; create a new adapter to start again.",
		}
	}
	a.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validateTapAction(opts.TapAction); err != nil {
		a.recordStartError(err)
		return err
	}
	eng, err := engine.New(engineConfig(opts.TapAction))
	if err != nil {
		werr := backend.SetupError(backend.ErrUnsupported, "invalid Ultrakey engine configuration: %v", err)
		a.recordStartError(werr)
		return werr
	}

	l := &inputLoop{
		a:               a,
		eng:             eng,
		requestedDevice: opts.Device,
		physFd:          -1,
		uinputFd:        -1,
	}
	if err := l.initialSetup(ctx, opts.Enabled); err != nil {
		a.recordStartError(err)
		return err
	}
	if err := ctx.Err(); err != nil {
		l.forceCloseResources()
		a.recordStartError(err)
		return err
	}

	st := backend.Status{
		State:          backend.StateRunning,
		Message:        "",
		Device:         l.devPath,
		TapAction:      eng.TapAction(),
		OwnedModifiers: eng.Owned(),
	}
	if !opts.Enabled {
		st.State = backend.StatePaused
		st.Message = ""
	}

	ch := make(chan *controlCommand, 16)
	done := make(chan struct{})
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		l.forceCloseResources()
		return &backend.Error{
			Kind:    backend.ErrNotRunning,
			Message: "Linux input backend was closed while starting; create a new adapter.",
		}
	}
	a.started = true
	a.cmdCh = ch
	a.loopDone = done
	a.hooks = hooks
	a.status = st
	a.mu.Unlock()

	go l.run()
	return nil
}

func (a *adapter) send(ctx context.Context, cmd *controlCommand) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	a.mu.Lock()
	if !a.started || a.closed || a.cmdCh == nil || a.loopDone == nil {
		a.mu.Unlock()
		return &backend.Error{
			Kind:    backend.ErrNotRunning,
			Message: "Linux input backend is not running; start it before sending control commands.",
		}
	}
	ch, done := a.cmdCh, a.loopDone
	a.mu.Unlock()
	if cmd.resp == nil {
		cmd.resp = make(chan error, 1)
	}
	cctx, cancel := context.WithTimeout(ctx, controlTimeout)
	defer cancel()

	select {
	case ch <- cmd:
	case <-cctx.Done():
		return controlWaitError(ctx, cctx)
	case <-done:
		return errLoopStopped
	}
	select {
	case err := <-cmd.resp:
		return err
	case <-cctx.Done():
		return controlWaitError(ctx, cctx)
	case <-done:
		select {
		case err := <-cmd.resp:
			return err
		default:
			return errLoopStopped
		}
	}
}

func controlWaitError(parent, derived context.Context) error {
	if err := parent.Err(); err != nil {
		return err
	}
	return &backend.Error{
		Kind:    backend.ErrNotRunning,
		Message: "Timed out waiting for the Linux input loop to respond; the backend may be blocked or stopped.",
	}
}

func (a *adapter) Pause(ctx context.Context) error {
	return a.send(ctx, &controlCommand{kind: cmdPause, ctx: ctx})
}

func (a *adapter) Resume(ctx context.Context) error {
	return a.send(ctx, &controlCommand{kind: cmdResume, ctx: ctx})
}

func (a *adapter) Restore(ctx context.Context) error {
	return a.send(ctx, &controlCommand{kind: cmdRestore, ctx: ctx})
}

func (a *adapter) SetTapAction(ctx context.Context, action engine.TapAction) error {
	a.mu.Lock()
	started, closed := a.started, a.closed
	a.mu.Unlock()
	if !started || closed {
		return &backend.Error{
			Kind:    backend.ErrNotRunning,
			Message: "Linux input backend is not running; start it before changing the tap action.",
		}
	}
	if err := validateTapAction(action); err != nil {
		return err
	}
	return a.send(ctx, &controlCommand{kind: cmdSetTap, ctx: ctx, action: action})
}

func (a *adapter) Status() backend.Status {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.status
}

// Close stops the input loop, ungrabs the physical keyboard, releases
// engine-owned modifiers, destroys the virtual keyboard, and waits for the
// loop goroutine to exit. It is idempotent.
func (a *adapter) Close() error {
	a.mu.Lock()
	if !a.started {
		a.closed = true
		a.mu.Unlock()
		return nil
	}
	if a.closed {
		done := a.loopDone
		a.mu.Unlock()
		if done != nil {
			<-done
		}
		return nil
	}
	a.closed = true
	ch, done := a.cmdCh, a.loopDone
	a.mu.Unlock()
	if done == nil || ch == nil {
		return nil
	}
	cmd := &controlCommand{kind: cmdClose, resp: make(chan error, 1)}
	select {
	case ch <- cmd:
	case <-done:
		return nil
	}
	<-done
	return nil
}

// publishStatus stores a new status and invokes OnStatus outside the lock so
// the hook may call Status without deadlocking.
func (a *adapter) publishStatus(st backend.Status) {
	a.mu.Lock()
	a.status = st
	hook := a.hooks.OnStatus
	a.mu.Unlock()
	if hook != nil {
		hook(st)
	}
}

func (a *adapter) fireCurrentStatus() {
	a.mu.Lock()
	hook := a.hooks.OnStatus
	st := a.status
	a.mu.Unlock()
	if hook != nil {
		hook(st)
	}
}

func (a *adapter) setStoppedAndClearHooks(st backend.Status) {
	a.mu.Lock()
	a.status = st
	a.hooks = backend.Hooks{}
	a.mu.Unlock()
}

func (a *adapter) snapshotStatus() backend.Status {
	a.mu.Lock()
	st := a.status
	a.mu.Unlock()
	return st
}
