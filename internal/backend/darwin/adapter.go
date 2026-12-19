//go:build darwin && cgo

package darwin

/*
#include "bridge.h"
*/
import "C"

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/t128n/ultrakey/internal/backend"
	"github.com/t128n/ultrakey/internal/engine"
)

const (
	deviceID = "macOS event tap"

	msgPermission      = "Accessibility permission required: drag Ultrakey into System Settings > Privacy & Security > Accessibility and switch it on."
	msgTapCreateFailed = "Could not start the keyboard event tap: grant Accessibility (and Input Monitoring if listed) to Ultrakey, then Retry."
	msgNotNeutral      = "Cannot resume: release all keys and modifiers first, then Resume."
	msgNotRunning      = "Ultrakey macOS input backend is not running"
	msgRestored        = "Restored to native keyboard"
	msgStopped         = "Stopped"
	msgStoppedContext  = "Stopped (context cancelled)"
	msgTimeout         = "Event tap disabled by macOS after a timeout; remapping reset. Release all keys to resume automatically, or Resume."
	msgDisabledByUser  = "Event tap disabled by macOS user input; remapping paused. Grant Accessibility permission in System Settings > Privacy & Security > Accessibility if needed, then Resume."
	msgOutputFailed    = "Synthetic key output failed; remapping paused. Release all keys, then Resume."
	msgHIDMapFailed    = "Could not activate the macOS HID Caps Lock remap (Caps Lock to F19). Grant Accessibility and Input Monitoring to Ultrakey, then Retry."
)

type controlOp uint8

const (
	ctrlPause controlOp = iota
	ctrlResume
	ctrlRestore
	ctrlSetTapAction
	ctrlDebugCaps
	ctrlClose
)

type controlRequest struct {
	op      controlOp
	action  engine.TapAction
	pressed bool
	resp    chan error
}

var (
	nextTapID atomic.Int64
	// sessions maps the C-side tap ID to its adapter. The event tap callback
	// runs from C and looks the adapter up by ID because no Go pointer may be
	// stored in C.
	sessions sync.Map
)

type adapter struct {
	tag int64

	mu                 sync.Mutex
	eng                *engine.Engine
	norm               *eventNormalizer
	hooks              backend.Hooks
	status             backend.Status
	ctrlCh             chan *controlRequest
	done               chan struct{}
	started            bool
	closed             bool
	tap                *C.UKTap
	hid                *C.UKHID
	tapEnabled         bool
	restored           bool
	autoResume         bool
	physMods           engine.Modifier
	mappingActive      bool
	f19Down            bool
	f19Presses         int
	f19Releases        int
	f19Repeats         int
	f19Dropped         int
	deviceRemaps       int
	capsToggleFailures int
	chordCommits       int
	chordKeyDowns      int
	lastChordKey       engine.Key
	lastChordFlags     uint64
	hasLastChord       bool
	tapKeys            int
}

func setupPermissionError() error {
	return &backend.Error{Kind: backend.ErrPermission, Message: msgPermission}
}

func tapCreateError() error {
	return &backend.Error{Kind: backend.ErrPermission, Message: msgTapCreateFailed}
}

func errNotRunning() error {
	return &backend.Error{Kind: backend.ErrNotRunning, Message: msgNotRunning}
}

func errNotNeutral(cause error) error {
	return &backend.Error{Kind: backend.ErrNotNeutral, Message: msgNotNeutral, Err: cause}
}

// New returns a macOS CoreGraphics event-tap adapter. It performs no system
// access until Start.
func New() backend.Adapter {
	return &adapter{
		tag:  outputTag(os.Getpid()),
		norm: newEventNormalizer(),
		status: backend.Status{
			State:  backend.StateStopped,
			Device: deviceID,
		},
	}
}

// Start validates options, checks Accessibility permission, creates the event
// tap on a dedicated locked thread, and returns once setup has succeeded or
// failed.
func (a *adapter) Start(ctx context.Context, opts backend.Options, hooks backend.Hooks) error {
	if ctx == nil {
		ctx = context.Background()
	}

	switch opts.TapAction {
	case engine.TapEscape, engine.TapCapsLock:
	default:
		return &backend.Error{
			Kind:    backend.ErrUnsupported,
			Message: fmt.Sprintf("Unsupported tap action %d: choose Escape or Caps Lock.", opts.TapAction),
		}
	}

	eng, err := engine.New(engineConfig(opts.TapAction))
	if err != nil {
		return fmt.Errorf("darwin backend: engine config: %w", err)
	}
	if !opts.Enabled {
		// Disabled starts suspended while still tracking physical state.
		eng.Reset(0)
	}

	// Check permission before creating any tap so no TCC prompt is triggered
	// automatically. The tray reports the returned error and offers Retry.
	if C.uk_ax_is_process_trusted() == 0 {
		return setupPermissionError()
	}

	status := backend.Status{
		State:          backend.StateRunning,
		Message:        "",
		Device:         deviceID,
		TapAction:      opts.TapAction,
		OwnedModifiers: eng.Owned(),
	}
	if !opts.Enabled {
		status.State = backend.StatePaused
		status.Message = ""
	}

	a.mu.Lock()
	if a.started || a.closed {
		a.mu.Unlock()
		return fmt.Errorf("darwin backend: adapter already started or closed")
	}
	a.eng = eng
	a.norm = newEventNormalizer()
	a.hooks = hooks
	a.status = status
	a.physMods = 0
	a.restored = false
	a.autoResume = false
	a.tapEnabled = false
	a.ctrlCh = make(chan *controlRequest, 16)
	a.done = make(chan struct{})
	ctrlCh := a.ctrlCh
	done := a.done
	a.started = true
	a.mu.Unlock()

	startCh := make(chan error, 1)
	go a.loop(ctx, ctrlCh, done, startCh)
	if err := <-startCh; err != nil {
		<-done
		return err
	}
	return nil
}

// loop owns the CFRunLoop and event tap on a locked OS thread. The run loop
// blocks until an input source fires or a control request/context cancellation
// explicitly wakes it.
func (a *adapter) loop(ctx context.Context, ctrlCh <-chan *controlRequest, done chan struct{}, startCh chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	watchStop := make(chan struct{})
	defer close(watchStop)
	go func() {
		select {
		case <-ctx.Done():
			a.wakeTap()
		case <-watchStop:
		}
	}()

	id := nextTapID.Add(1)
	tap := C.uk_tap_create(C.int64_t(id), C.int64_t(a.tag))
	var hid *C.UKHID
	defer func() {
		// Mark closed before tearing down IOHIDManager so late device callbacks
		// cannot reapply the mapping after we clear it. Always clear the
		// temporary HID Caps Lock remap on teardown, including startup failures
		// and context cancellation. Clear the shared pointers before freeing so
		// concurrent wake calls cannot touch destroyed C state.
		a.mu.Lock()
		a.closed = true
		a.tapEnabled = false
		a.mappingActive = false
		a.tap = nil
		a.hid = nil
		a.mu.Unlock()
		_ = C.uk_hid_remap_caps(0)
		if hid != nil {
			C.uk_hid_destroy(hid)
		}
		if tap != nil {
			C.uk_tap_destroy(tap)
		}
		_ = C.uk_hid_remap_caps(0)
		sessions.Delete(int64(id))
		close(done)
	}()

	if tap == nil {
		a.mu.Lock()
		a.status.State = backend.StateError
		a.status.Message = msgTapCreateFailed
		a.mu.Unlock()
		startCh <- tapCreateError()
		return
	}
	sessions.Store(int64(id), a)

	var hidStatus C.int
	hid = C.uk_hid_create(C.int64_t(id), &hidStatus)
	if hid == nil {
		msg := fmt.Sprintf("Could not open IOHIDManager for keyboard hotplug tracking (IOKit status 0x%x). Grant Accessibility and Input Monitoring to Ultrakey in System Settings, then Retry.", uint32(hidStatus))
		a.mu.Lock()
		a.status.State = backend.StateError
		a.status.Message = msg
		a.mu.Unlock()
		startCh <- &backend.Error{Kind: backend.ErrPermission, Message: msg}
		return
	}

	// Seed physical state so the first flagsChanged release of a modifier
	// already held at start is not mistaken for a press and a suspended start
	// knows the keyboard is not neutral. Caps edges arrive as F19 when the HID
	// remap is active, or natively as Caps Lock while suspended.
	phys, _, modDown := a.queryHIDState()
	a.mu.Lock()
	a.tap = tap
	a.hid = hid
	a.tapEnabled = true
	a.restored = false
	a.autoResume = false
	a.f19Down = false
	a.mappingActive = false
	a.physMods = phys
	a.norm.resync(modDown)
	if a.eng != nil {
		held := make([]engine.Key, 0, len(modDown))
		for key, down := range modDown {
			if down {
				held = append(held, key)
			}
		}
		a.eng.SyncDevice(deviceID, held)
		if a.eng.State() == engine.StateSuspended {
			// Keep the suspended engine's physical modifier view aligned.
			_ = a.eng.Reset(phys)
		}
	}
	// Clear any stale remap left by an unclean exit before deciding whether
	// this instance is active.
	_ = a.setCapsMappingLocked(false)
	if a.eng != nil && a.eng.State() != engine.StateSuspended {
		if err := a.setCapsMappingLocked(true); err != nil {
			a.status.State = backend.StateError
			a.status.Message = msgHIDMapFailed
			a.mu.Unlock()
			startCh <- &backend.Error{Kind: backend.ErrPermission, Message: msgHIDMapFailed, Err: err}
			return
		}
	}
	a.mu.Unlock()

	startCh <- nil

	for {
		select {
		case <-ctx.Done():
			a.shutdown(tap, msgStoppedContext)
			return
		case req := <-ctrlCh:
			if req.op == ctrlClose {
				a.shutdown(tap, msgStopped)
				req.resp <- nil
				return
			}
			req.resp <- a.handleControl(req, tap)
		default:
			C.uk_tap_run(tap)
		}
	}
}

// wakeTap interrupts the run loop so pending control requests or context
// cancellation are handled promptly.
func (a *adapter) wakeTap() {
	a.mu.Lock()
	if !a.closed && a.tap != nil {
		C.uk_tap_wake(a.tap)
	}
	a.mu.Unlock()
}

func (a *adapter) handleControl(req *controlRequest, tap *C.UKTap) error {
	switch req.op {
	case ctrlPause:
		return a.pause()
	case ctrlResume:
		return a.resume(tap)
	case ctrlRestore:
		return a.restore(tap)
	case ctrlSetTapAction:
		return a.setTapAction(req.action)
	case ctrlDebugCaps:
		a.injectDebugCaps(req.pressed)
		return nil
	default:
		return fmt.Errorf("darwin backend: unknown control op %d", req.op)
	}
}

func (a *adapter) setCapsMappingLocked(enable bool) error {
	var result C.int
	if enable {
		result = C.uk_hid_remap_caps(1)
	} else {
		result = C.uk_hid_remap_caps(0)
	}
	if enable && result <= 0 {
		return fmt.Errorf("HID Caps Lock remap failed (IOKit status %d)", int(result))
	}
	if !enable && result < 0 {
		return fmt.Errorf("clearing HID Caps Lock remap failed (IOKit status %d)", int(result))
	}
	a.mappingActive = enable
	return nil
}

func (a *adapter) queryHIDState() (engine.Modifier, bool, map[engine.Key]bool) {
	phys := mapCGFlags(uint64(C.uk_hid_flags()))
	capsHeld := C.uk_hid_key_state(C.uint16_t(uint16(keyCapsLock))) != 0 ||
		C.uk_hid_key_state(C.uint16_t(uint16(keyF19))) != 0
	modDown := make(map[engine.Key]bool, len(physicalModifierKeys))
	for _, key := range physicalModifierKeys {
		if C.uk_hid_key_state(C.uint16_t(uint16(key))) != 0 {
			modDown[key] = true
		}
	}
	return phys, capsHeld, modDown
}

func (a *adapter) currentPhysicalModsLocked() engine.Modifier {
	if a.tap != nil && a.tapEnabled {
		return mapCGFlags(uint64(C.uk_hid_flags()))
	}
	return a.physMods
}

// shutdown disables the tap, clears the HID remap, resets the engine, and
// publishes stopped status. The loop defer releases the tap and run-loop
// resources before done closes.
func (a *adapter) shutdown(tap *C.UKTap, message string) {
	a.mu.Lock()
	_ = a.setCapsMappingLocked(false)
	if a.eng != nil {
		phys := a.currentPhysicalModsLocked()
		_ = a.eng.Reset(phys)
		a.physMods = phys
		a.status.OwnedModifiers = a.eng.Owned()
	}
	a.status.State = backend.StateStopped
	a.status.Message = message
	a.tapEnabled = false
	a.restored = false
	a.autoResume = false
	a.f19Down = false
	a.mu.Unlock()

	if tap != nil {
		C.uk_tap_enable(tap, 0)
	}

	a.mu.Lock()
	st := a.status
	hook := a.hooks.OnStatus
	a.mu.Unlock()
	if hook != nil {
		hook(st)
	}
}

func (a *adapter) pause() error {
	a.mu.Lock()
	if a.closed || a.eng == nil {
		a.mu.Unlock()
		return errNotRunning()
	}
	if a.mappingActive {
		if err := a.setCapsMappingLocked(false); err != nil {
			a.mu.Unlock()
			return fmt.Errorf("darwin backend: pause: %w", err)
		}
	}
	phys := a.currentPhysicalModsLocked()
	// Flags mode: Reset releases ownership logically and suspends remapping.
	// Its synthetic modifier KeyUp outputs are ignored; no modifier up events
	// are posted and chord flags stop being added on subsequent events.
	// Keep the suspended engine's physical modifier view aligned.
	_ = a.eng.Reset(phys)
	a.physMods = phys
	a.autoResume = false
	st := a.status
	st.State = backend.StatePaused
	if a.restored || !a.tapEnabled {
		st.Message = msgRestored
	} else {
		st.Message = ""
	}
	st.OwnedModifiers = a.eng.Owned()
	a.status = st
	hook := a.hooks.OnStatus
	a.mu.Unlock()
	if hook != nil {
		hook(st)
	}
	return nil
}

func (a *adapter) resume(tap *C.UKTap) error {
	a.mu.Lock()
	if a.closed || a.eng == nil {
		a.mu.Unlock()
		return errNotRunning()
	}

	if a.restored || !a.tapEnabled {
		// Restore disabled the tap, so key tracking is stale. Check the HID
		// state for neutrality, clear stale key bookkeeping, resume, then
		// re-enable the tap before callbacks can run. The HID remap is applied
		// only after the tap is live so F19 can never escape to applications.
		phys, capsHeld, modDown := a.queryHIDState()
		if phys != 0 || capsHeld || len(modDown) > 0 {
			a.mu.Unlock()
			return errNotNeutral(nil)
		}
		a.eng.SyncDevice(deviceID, nil)
		_ = a.eng.Reset(phys)
		if err := a.eng.Resume(); err != nil {
			a.mu.Unlock()
			if errors.Is(err, engine.ErrNotNeutral) {
				return errNotNeutral(err)
			}
			return fmt.Errorf("darwin backend: resume: %w", err)
		}
		a.norm.resync(modDown)
		a.physMods = phys
		a.f19Down = false
		a.tapEnabled = true
		a.restored = false
		a.autoResume = false
		C.uk_tap_enable(tap, 1)
		if err := a.setCapsMappingLocked(true); err != nil {
			a.tapEnabled = false
			C.uk_tap_enable(tap, 0)
			_ = a.eng.Reset(phys)
			a.mu.Unlock()
			return fmt.Errorf("darwin backend: resume: %w", err)
		}
		st := a.status
		st.State = backend.StateRunning
		st.Message = ""
		st.OwnedModifiers = a.eng.Owned()
		a.status = st
		hook := a.hooks.OnStatus
		a.mu.Unlock()
		if hook != nil {
			hook(st)
		}
		return nil
	}

	switch a.eng.State() {
	case engine.StateSuspended:
		phys, capsHeld, modDown := a.queryHIDState()
		if phys != 0 || capsHeld || len(modDown) > 0 {
			a.mu.Unlock()
			return errNotNeutral(nil)
		}
		if err := a.eng.Resume(); err != nil {
			a.mu.Unlock()
			if errors.Is(err, engine.ErrNotNeutral) {
				return errNotNeutral(err)
			}
			return fmt.Errorf("darwin backend: resume: %w", err)
		}
		if err := a.setCapsMappingLocked(true); err != nil {
			_ = a.eng.Reset(phys)
			a.mu.Unlock()
			return fmt.Errorf("darwin backend: resume: %w", err)
		}
		a.norm.resync(modDown)
		a.physMods = phys
		a.f19Down = false
		a.autoResume = false
		a.restored = false
		st := a.status
		st.State = backend.StateRunning
		st.Message = ""
		st.OwnedModifiers = a.eng.Owned()
		a.status = st
		hook := a.hooks.OnStatus
		a.mu.Unlock()
		if hook != nil {
			hook(st)
		}
		return nil
	default:
		// Already active: Resume is idempotent, but ensure a missing HID remap
		// (for example after a partial failure) is restored.
		if !a.mappingActive {
			if err := a.setCapsMappingLocked(true); err != nil {
				a.mu.Unlock()
				return fmt.Errorf("darwin backend: resume: %w", err)
			}
		}
		if a.status.State == backend.StateRunning {
			a.mu.Unlock()
			return nil
		}
		st := a.status
		st.State = backend.StateRunning
		st.Message = ""
		st.OwnedModifiers = a.eng.Owned()
		a.status = st
		hook := a.hooks.OnStatus
		a.mu.Unlock()
		if hook != nil {
			hook(st)
		}
		return nil
	}
}

func (a *adapter) restore(tap *C.UKTap) error {
	a.mu.Lock()
	if a.closed || a.eng == nil {
		a.mu.Unlock()
		return errNotRunning()
	}
	if a.mappingActive {
		if err := a.setCapsMappingLocked(false); err != nil {
			a.mu.Unlock()
			return fmt.Errorf("darwin backend: restore: %w", err)
		}
	}
	phys := a.currentPhysicalModsLocked()
	_ = a.eng.Reset(phys)
	a.physMods = phys
	a.autoResume = false
	a.restored = true
	a.tapEnabled = false
	C.uk_tap_enable(tap, 0)
	st := a.status
	st.State = backend.StatePaused
	st.Message = msgRestored
	st.OwnedModifiers = a.eng.Owned()
	a.status = st
	hook := a.hooks.OnStatus
	a.mu.Unlock()
	if hook != nil {
		hook(st)
	}
	return nil
}

func (a *adapter) setTapAction(action engine.TapAction) error {
	a.mu.Lock()
	if a.closed || a.eng == nil {
		a.mu.Unlock()
		return errNotRunning()
	}
	switch action {
	case engine.TapEscape, engine.TapCapsLock:
	default:
		a.mu.Unlock()
		return &backend.Error{
			Kind:    backend.ErrUnsupported,
			Message: fmt.Sprintf("Unsupported tap action %d: choose Escape or Caps Lock.", action),
		}
	}
	if err := a.eng.SetTapAction(action); err != nil {
		a.mu.Unlock()
		return fmt.Errorf("darwin backend: set tap action: %w", err)
	}
	st := a.status
	st.TapAction = action
	a.status = st
	hook := a.hooks.OnStatus
	a.mu.Unlock()
	if hook != nil {
		hook(st)
	}
	return nil
}

// request sends one control operation to the loop goroutine and waits for its
// serialized result or context cancellation.
func (a *adapter) request(ctx context.Context, op controlOp, action engine.TapAction) error {
	return a.requestControl(ctx, &controlRequest{op: op, action: action})
}

func (a *adapter) requestControl(ctx context.Context, req *controlRequest) error {
	if ctx == nil {
		ctx = context.Background()
	}
	a.mu.Lock()
	if !a.started || a.closed || a.ctrlCh == nil {
		a.mu.Unlock()
		return errNotRunning()
	}
	ctrlCh, done := a.ctrlCh, a.done
	a.mu.Unlock()

	req.resp = make(chan error, 1)
	select {
	case ctrlCh <- req:
		a.wakeTap()
	case <-done:
		return errNotRunning()
	case <-ctx.Done():
		return &backend.Error{
			Kind:    backend.ErrNotRunning,
			Message: "Timed out sending control request to the macOS input loop; Retry.",
			Err:     ctx.Err(),
		}
	}
	select {
	case err := <-req.resp:
		return err
	case <-done:
		select {
		case err := <-req.resp:
			return err
		default:
			return errNotRunning()
		}
	case <-ctx.Done():
		return &backend.Error{
			Kind:    backend.ErrNotRunning,
			Message: "Timed out waiting for the macOS input loop; Retry.",
			Err:     ctx.Err(),
		}
	}
}

func (a *adapter) Pause(ctx context.Context) error {
	return a.request(ctx, ctrlPause, 0)
}

func (a *adapter) Resume(ctx context.Context) error {
	return a.request(ctx, ctrlResume, 0)
}

func (a *adapter) Restore(ctx context.Context) error {
	return a.request(ctx, ctrlRestore, 0)
}

func (a *adapter) SetTapAction(ctx context.Context, action engine.TapAction) error {
	return a.request(ctx, ctrlSetTapAction, action)
}

// DebugInjectCaps drives the HID Caps Lock edge path without hardware for
// automated verification in dev builds.
func (a *adapter) DebugInjectCaps(pressed bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return a.requestControl(ctx, &controlRequest{op: ctrlDebugCaps, pressed: pressed})
}

func (a *adapter) Status() backend.Status {
	a.mu.Lock()
	st := a.status
	a.mu.Unlock()
	return st
}

// Close stops the loop, disables and releases the tap, resets the engine, and
// is idempotent.
func (a *adapter) Close() error {
	a.mu.Lock()
	if !a.started {
		a.closed = true
		a.mu.Unlock()
		return nil
	}
	if a.closed {
		done := a.done
		a.mu.Unlock()
		if done != nil {
			<-done
		}
		return nil
	}
	ctrlCh, done := a.ctrlCh, a.done
	a.mu.Unlock()

	req := &controlRequest{op: ctrlClose, resp: make(chan error, 1)}
	select {
	case ctrlCh <- req:
		select {
		case err := <-req.resp:
			<-done
			return err
		case <-done:
			return nil
		}
	case <-done:
		return nil
	}
}

func (a *adapter) handleTapDisabled(evType uint32) {
	a.mu.Lock()
	if a.closed || a.eng == nil || a.tap == nil {
		a.mu.Unlock()
		return
	}
	if a.restored || !a.tapEnabled {
		// Restore intentionally disabled the tap; do not override it.
		a.mu.Unlock()
		return
	}

	// Drop the temporary HID remap while paused so Caps Lock behaves natively.
	_ = a.setCapsMappingLocked(false)
	phys, _, modDown := a.queryHIDState()
	a.norm.resync(modDown)
	a.physMods = phys
	// Reset clears ownership and suspends. Flags mode has no globally latched
	// synthetic modifiers to clear and posts no synthetic modifier ups.
	_ = a.eng.Reset(phys)

	// Re-enable the tap immediately so later release events can be observed.
	C.uk_tap_enable(a.tap, 1)

	st := a.status
	st.State = backend.StatePaused
	if evType == cgEventTapDisabledByTimeout {
		a.autoResume = true
		st.Message = msgTimeout
	} else {
		a.autoResume = false
		st.Message = msgDisabledByUser
	}
	st.OwnedModifiers = a.eng.Owned()
	a.status = st
	hook := a.hooks.OnStatus
	a.mu.Unlock()
	if hook != nil {
		hook(st)
	}
}

// handleTapEvent is the hot path called from the C event tap callback on the
// locked loop thread. Own and foreign synthetic events pass without touching
// the engine.
func (a *adapter) handleTapEvent(raw rawEvent, event unsafe.Pointer) int32 {
	if raw.isOwnOutput(a.tag) {
		return actionPass
	}
	switch raw.evType {
	case cgEventKeyDown, cgEventKeyUp, cgEventFlagsChanged:
	default:
		return actionPass
	}
	if raw.isForeignSynthetic() {
		return actionPass
	}

	a.mu.Lock()
	action, notify, st := a.handlePhysicalEventLocked(raw, event)
	a.mu.Unlock()
	if notify {
		a.mu.Lock()
		hook := a.hooks.OnStatus
		a.mu.Unlock()
		if hook != nil {
			hook(st)
		}
	}
	return action
}

func (a *adapter) handlePhysicalEventLocked(raw rawEvent, event unsafe.Pointer) (int32, bool, backend.Status) {
	if a.closed || a.eng == nil || !a.tapEnabled {
		return actionPass, false, backend.Status{}
	}
	if engine.Key(raw.keycode) == keyF19 {
		// HID UserKeyMapping converts physical Caps Lock into F19. Never let
		// F19 escape to applications; it drives the engine's Caps Lock edges.
		return a.handleCapsTriggerLocked(raw)
	}
	if engine.Key(raw.keycode) == keyCapsLock {
		// Native/programmatic Caps Lock is left untouched. Physical Caps Lock
		// is remapped to F19 while active, while programmatic lock-state
		// toggles from the Caps Lock tap action must reach applications.
		// If a suspension cleared the HID remap while Caps was held as F19, a
		// native Caps event is its release; feed KeyUp so engine key tracking
		// cannot stay stuck and block Resume.
		if a.eng.State() == engine.StateSuspended && a.f19Down {
			a.f19Down = false
			_ = a.eng.Handle(engine.Event{
				Kind:         engine.KeyUp,
				Key:          keyCapsLock,
				PhysicalMods: a.physMods,
				DeviceID:     deviceID,
				Origin:       engine.Physical,
			})
			if notify, st := a.maybeAutoResumeLocked(); notify {
				return actionPass, true, st
			}
		}
		return actionPass, false, backend.Status{}
	}
	a.tapKeys++
	ev, handled := a.norm.normalize(raw.evType, raw.keycode, raw.flags, raw.autorepeat, deviceID)
	if !handled {
		action := actionPass
		if raw.evType == cgEventKeyDown {
			if next, changed := chordFlagsForState(a.eng.State(), raw.flags); changed {
				C.uk_event_set_flags(event, C.uint64_t(next))
				action = actionModified
			}
		}
		if notify, st := a.maybeAutoResumeLocked(); notify {
			return action, true, st
		}
		return action, false, backend.Status{}
	}

	a.physMods = ev.PhysicalMods
	beforeState := a.eng.State()
	dec := a.eng.Handle(ev)
	if beforeState == engine.StateArmed && a.eng.State() == engine.StateChorded {
		a.chordCommits++
	}

	var action int32
	var notify bool
	var st backend.Status
	switch dec.Op {
	case engine.Pass:
		action = actionPass
		if raw.evType == cgEventKeyDown {
			if next, changed := chordFlagsForState(a.eng.State(), raw.flags); changed {
				C.uk_event_set_flags(event, C.uint64_t(next))
				action = actionModified
				a.recordChordKeyDownLocked(raw.keycode, next)
			}
		}
	case engine.Consume:
		action = actionDrop
	case engine.Replace:
		action, notify, st = a.applyReplaceLocked(dec, raw, event)
	default:
		action = actionPass
	}

	// Keep the status snapshot's OwnedModifiers accurate without invoking
	// hooks on every chord transition.
	a.status.OwnedModifiers = a.eng.Owned()

	if !notify {
		if n, s := a.maybeAutoResumeLocked(); n {
			notify, st = true, s
		}
	}
	return action, notify, st
}

// handleCapsTriggerLocked consumes a CoreGraphics F19 key event produced by
// the HID Caps Lock remap. The event is always dropped. While active it feeds a
// Caps Lock edge to the shared engine; while suspended it is ignored so a
// stray F19 release can never reach an application.
// injectDebugCaps feeds one Caps trigger edge directly into the engine path for
// dev-only verification via `ultrakey debug-caps` without hardware.
func (a *adapter) injectDebugCaps(pressed bool) {
	a.mu.Lock()
	if a.closed || a.eng == nil || !a.tapEnabled {
		a.mu.Unlock()
		return
	}
	evType := cgEventKeyUp
	if pressed {
		evType = cgEventKeyDown
	}
	_, notify, st := a.handleCapsTriggerLocked(rawEvent{evType: evType})
	var hook backend.Hooks
	if notify {
		hook = a.hooks
	}
	a.mu.Unlock()
	if notify && hook.OnStatus != nil {
		hook.OnStatus(st)
	}
}

// handleCapsTriggerLocked consumes a CoreGraphics F19 key event produced by
// the HID Caps Lock remap. The event is always dropped. While active it feeds a
// Caps Lock edge to the shared engine; while suspended it only keeps the
// engine's pressed-key tracking current (so a held Caps release cannot strand
// Resume) and never lets F19 reach an application.
func (a *adapter) handleCapsTriggerLocked(raw rawEvent) (int32, bool, backend.Status) {
	a.f19Dropped++
	kind, ok := capsEdgeKind(raw.evType, raw.autorepeat)
	if !ok {
		return actionDrop, false, backend.Status{}
	}
	switch kind {
	case engine.KeyDown:
		a.f19Presses++
		a.f19Down = true
	case engine.KeyRepeat:
		a.f19Repeats++
	case engine.KeyUp:
		a.f19Releases++
		a.f19Down = false
	}
	ev := engine.Event{
		Kind:         kind,
		Key:          keyCapsLock,
		PhysicalMods: a.physMods,
		DeviceID:     deviceID,
		Origin:       engine.Physical,
	}
	if a.eng.State() == engine.StateSuspended {
		_ = a.eng.Handle(ev)
		if notify, st := a.maybeAutoResumeLocked(); notify {
			return actionDrop, true, st
		}
		return actionDrop, false, backend.Status{}
	}
	dec := a.eng.Handle(ev)
	var notify bool
	var st backend.Status
	switch dec.Op {
	case engine.Pass, engine.Consume:
	case engine.Replace:
		notify, st = a.applyCapsReplaceLocked(dec)
	}
	a.status.OwnedModifiers = a.eng.Owned()
	if !notify {
		if n, s := a.maybeAutoResumeLocked(); n {
			notify, st = true, s
		}
	}
	return actionDrop, notify, st
}

// handleHIDDevicesChanged refreshes the temporary HID remap when a keyboard is
// added or removed, so external keyboards are covered while active.
func (a *adapter) handleHIDDevicesChanged() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed || a.eng == nil || a.restored || !a.tapEnabled || a.eng.State() == engine.StateSuspended {
		return
	}
	if err := a.setCapsMappingLocked(true); err == nil {
		a.deviceRemaps++
	}
}

func (a *adapter) applyCapsReplaceLocked(dec engine.Decision) (bool, backend.Status) {
	applied := 0
	for _, out := range dec.Outputs {
		switch classifyOutput(out) {
		case outputIgnoreModifier:
			applied++
		case outputForwardOriginal:
			applied++
		case outputPostKey:
			if out.Key == keyCapsLock {
				if out.Kind == engine.KeyDown {
					if C.uk_toggle_caps_lock() != 0 {
						a.capsToggleFailures++
					} else {
						applied++
					}
				} else {
					applied++
				}
				continue
			}
			if !a.postKeyLocked(out.Key, out.Kind) {
				a.failOutputsLocked(dec, applied)
				return true, a.status
			}
			applied++
		}
	}
	return false, backend.Status{}
}

func (a *adapter) failOutputsLocked(dec engine.Decision, applied int) {
	cleanup := a.eng.OutputFailed(dec, applied, a.physMods)
	for _, c := range cleanup {
		if classifyOutput(c) == outputPostKey {
			_ = a.postKeyLocked(c.Key, c.Kind)
		}
	}
	a.autoResume = false
	st := a.status
	st.State = backend.StateError
	st.Message = msgOutputFailed
	st.OwnedModifiers = a.eng.Owned()
	a.status = st
}

func (a *adapter) maybeAutoResumeLocked() (bool, backend.Status) {
	if !a.autoResume || a.eng == nil || a.eng.State() != engine.StateSuspended {
		return false, backend.Status{}
	}
	phys, capsHeld, modDown := a.queryHIDState()
	if phys != 0 || capsHeld || len(modDown) > 0 {
		return false, backend.Status{}
	}
	if err := a.eng.Resume(); err != nil {
		return false, backend.Status{}
	}
	if err := a.setCapsMappingLocked(true); err != nil {
		_ = a.eng.Reset(phys)
		return false, backend.Status{}
	}
	a.norm.resync(modDown)
	a.physMods = phys
	a.f19Down = false
	a.autoResume = false
	st := a.status
	st.State = backend.StateRunning
	st.Message = ""
	st.OwnedModifiers = a.eng.Owned()
	a.status = st
	return true, st
}

// applyReplaceLocked translates engine outputs to flags mode. Modifier outputs
// are ignored, a Forward output returns the original event with chord flags,
// and synthetic tap outputs are posted tagged (Escape) or toggle Caps Lock
// state explicitly (Caps Lock).
func (a *adapter) applyReplaceLocked(dec engine.Decision, raw rawEvent, event unsafe.Pointer) (int32, bool, backend.Status) {
	applied := 0
	forward := false
	for _, out := range dec.Outputs {
		switch classifyOutput(out) {
		case outputForwardOriginal:
			forward = true
			applied++
		case outputIgnoreModifier:
			// Flags mode: synthetic chord modifier down/up outputs are
			// represented by event flags and are never posted or latched.
			applied++
		case outputPostKey:
			if out.Key == keyCapsLock {
				if out.Kind == engine.KeyDown {
					if C.uk_toggle_caps_lock() != 0 {
						a.capsToggleFailures++
					} else {
						applied++
					}
				} else {
					applied++
				}
				continue
			}
			if !a.postKeyLocked(out.Key, out.Kind) {
				a.failOutputsLocked(dec, applied)
				return actionDrop, true, a.status
			}
			applied++
		}
	}
	if forward {
		action := actionPass
		if raw.evType == cgEventKeyDown {
			if next, changed := chordFlagsForState(a.eng.State(), raw.flags); changed {
				C.uk_event_set_flags(event, C.uint64_t(next))
				action = actionModified
				a.recordChordKeyDownLocked(raw.keycode, next)
			}
		}
		return action, false, backend.Status{}
	}
	return actionDrop, false, backend.Status{}
}

func (a *adapter) recordChordKeyDownLocked(key uint16, flags uint64) {
	a.chordKeyDowns++
	a.lastChordKey = engine.Key(key)
	a.lastChordFlags = flags
	a.hasLastChord = true
}

func (a *adapter) postKeyLocked(key engine.Key, kind engine.EventKind) bool {
	if a.tap == nil {
		return false
	}
	down := 1
	if kind == engine.KeyUp {
		down = 0
	}
	return C.uk_tap_post_key(a.tap, C.uint16_t(uint16(key)), C.int(down)) != 0
}
