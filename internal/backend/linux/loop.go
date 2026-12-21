//go:build linux && (amd64 || arm64 || riscv64 || loong64)

package linux

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"golang.org/x/sys/unix"

	"github.com/t128n/ultrakey/internal/backend"
	"github.com/t128n/ultrakey/internal/engine"
)

// inputLoop owns all device fds, the engine, and physical modifier tracking
// after Start. Every field is accessed only by the loop goroutine (except
// during initial setup in Start before the goroutine is launched).
type inputLoop struct {
	a               *adapter
	eng             *engine.Engine
	requestedDevice string

	physFd   int
	uinputFd int
	devPath  string
	devInfo  *physicalDevice

	physMods engine.Modifier
	modSlots uint8

	// virtualDown mirrors EV_KEY down state delivered to the virtual
	// keyboard, and physicalDown mirrors physically held keys. SYN_DROPPED
	// recovery uses both so releases lost in the dropped window are
	// re-emitted without releasing keys that are still physically held.
	virtualDown  map[uint16]struct{}
	physicalDown map[uint16]struct{}

	pending    []byte
	dropping   bool // discarding events after SYN_DROPPED until SYN_REPORT
	autoResume bool // suspended by SYN_DROPPED and watching for neutrality
	userPaused bool // Pause/initial-disabled/restored suspension; suppresses auto-resume
	restored   bool // native keyboard restored; resources are closed
	failed     bool // forwarding stopped due to error; resources are closed
	fatalErr   error
}

func (l *inputLoop) forwardNonKeyType(typ uint16) bool {
	if l.devInfo == nil {
		return false
	}
	switch typ {
	case evMsc:
		return l.devInfo.hasEventType(evMsc)
	case evLed:
		return l.devInfo.hasEventType(evLed)
	default:
		return false
	}
}

func (l *inputLoop) writeUinputRaw(ev inputEvent) error {
	if l.uinputFd < 0 {
		return unix.ENODEV
	}
	var buf [inputEventSize]byte
	ev.marshal(buf[:])
	for {
		n, err := unix.Write(l.uinputFd, buf[:])
		if err != nil {
			if errors.Is(err, unix.EINTR) && n == 0 {
				continue
			}
			if n != 0 && n != len(buf) {
				return fmt.Errorf("short write (%d of %d bytes): %w", n, len(buf), err)
			}
			return err
		}
		if n != len(buf) {
			return fmt.Errorf("short write (%d of %d bytes)", n, len(buf))
		}
		if ev.Type == evKey {
			switch ev.Value {
			case 1:
				if l.virtualDown != nil {
					l.virtualDown[ev.Code] = struct{}{}
				}
			case 0:
				delete(l.virtualDown, ev.Code)
			}
		}
		return nil
	}
}

// virtualKeysToRelease returns, in ascending order, keys that are down on
// the virtual keyboard but no longer have a physical counterpart held.
// Modifier keys are matched by logical modifier so a synthetic left Control
// stays down while the physical right Control is held, and is released once
// no physical side remains held.
func virtualKeysToRelease(virtualDown, physicalDown map[uint16]struct{}, physMods engine.Modifier) []uint16 {
	var release []uint16
	for code := range virtualDown {
		if _, held := physicalDown[code]; held {
			continue
		}
		if mod := modifierForKey(uint32(code)); mod != 0 && physMods&mod != 0 {
			continue
		}
		release = append(release, code)
	}
	sort.Slice(release, func(i, j int) bool { return release[i] < release[j] })
	return release
}

func physicalKeySet(keys []engine.Key) map[uint16]struct{} {
	set := make(map[uint16]struct{}, len(keys))
	for _, key := range keys {
		if uint32(key) <= keyMax {
			set[uint16(key)] = struct{}{}
		}
	}
	return set
}

// writeOutputs writes synthetic EV_KEY events for cleanup outputs without a
// trailing SYN_REPORT. injectOutputs wraps it with a SYN_REPORT.
func (l *inputLoop) writeOutputs(outputs []engine.OutputEvent) error {
	if len(outputs) == 0 {
		return nil
	}
	if l.uinputFd < 0 {
		return unix.ENODEV
	}
	for _, out := range outputs {
		value, ok := valueForOutput(out.Kind)
		if !ok {
			return fmt.Errorf("unknown output event kind %d", uint8(out.Kind))
		}
		ev := inputEvent{Type: evKey, Code: uint16(out.Key), Value: value}
		if err := l.writeUinputRaw(ev); err != nil {
			return err
		}
	}
	return nil
}

func (l *inputLoop) injectOutputs(outputs []engine.OutputEvent) error {
	if len(outputs) == 0 {
		return nil
	}
	if err := l.writeOutputs(outputs); err != nil {
		return err
	}
	return l.writeUinputRaw(inputEvent{Type: evSyn, Code: synReport})
}

// flushPacket writes one SYN_REPORT to uinput at every physical SYN_REPORT
// boundary so packet grouping is preserved even when all key edges in the
// packet were consumed.
func (l *inputLoop) flushPacket() error {
	return l.writeUinputRaw(inputEvent{Type: evSyn, Code: synReport})
}

func (l *inputLoop) handleUinputWriteFailure(dec *engine.Decision, applied int) error {
	var cleanup []engine.OutputEvent
	if dec != nil && dec.Op == engine.Replace {
		// OutputFailed uses the number of decision outputs already delivered
		// to derive releases for outstanding synthetic downs and unapplied
		// owned-modifier releases.
		cleanup = l.eng.OutputFailed(*dec, applied, l.physMods)
	} else {
		cleanup = l.eng.Reset(l.physMods)
	}
	if l.uinputFd >= 0 && len(cleanup) > 0 {
		_ = l.injectOutputs(cleanup) // best effort before teardown
	}
	err := &backend.Error{
		Message: "Virtual keyboard write failed; native keyboard restored. Check /dev/uinput access and kernel uinput support, " +
			"then restart Ultrakey or choose Restore and Resume. See docs/platform/linux.md.",
	}
	l.failStop(err)
	return err
}

// failStop tears down an unusable capture and records an actionable error
// status. The engine must already be suspended via Reset or OutputFailed.
func (l *inputLoop) failStop(err error) {
	l.autoResume = false
	l.dropping = false
	l.pending = l.pending[:0]
	l.eng.SyncDevice(l.devPath, nil)
	// Ungrab before destroying uinput so the physical keyboard returns to the
	// desktop as quickly as possible.
	l.ungrabPhysical()
	l.destroyUinput()
	l.closePhysical()
	l.physMods = 0
	l.modSlots = 0
	l.virtualDown = nil
	l.physicalDown = nil
	l.failed = true
	l.userPaused = true
	l.fatalErr = err
	l.restored = false
	l.publish(backend.StateError, err.Error())
}

func (l *inputLoop) deviceLost() {
	path := l.devPath
	// The device is gone, so no physical modifier is still held on it; pass 0
	// so every engine-owned synthetic modifier is released in cleanup.
	cleanup := l.eng.Reset(0)
	if l.uinputFd >= 0 && len(cleanup) > 0 {
		_ = l.injectOutputs(cleanup) // best effort
	}
	l.eng.SyncDevice(path, nil)
	msg := fmt.Sprintf("Keyboard disconnected: %s; reconnect and choose Resume/Restart", path)
	l.failStop(&backend.Error{Message: msg})
}

func (l *inputLoop) virtualReadFailed(err error) {
	cleanup := l.eng.Reset(l.physMods)
	if l.uinputFd >= 0 && len(cleanup) > 0 {
		_ = l.injectOutputs(cleanup) // best effort
	}
	msg := fmt.Sprintf("Virtual keyboard input failed; native keyboard restored. Check /dev/uinput access and kernel uinput support, "+
		"then restart Ultrakey. (%v)", err)
	l.failStop(&backend.Error{Message: msg, Err: err})
}

func (l *inputLoop) finishDroppedSync() bool {
	keys, mods, err := queryPressedKeys(l.physFd)
	if err != nil {
		l.deviceLost()
		return false
	}
	l.physMods = mods
	l.modSlots = modifierSlotsForKeys(keys)
	l.physicalDown = physicalKeySet(keys)
	cleanup := l.eng.Reset(mods)
	l.eng.SyncDevice(l.devPath, keys)
	if err := l.writeOutputs(cleanup); err != nil {
		l.handleUinputWriteFailure(nil, 0)
		return false
	}
	// Never silently lose a release swallowed by the dropped window: any
	// key still down on the virtual keyboard that is no longer physically
	// down is explicitly released after the engine cleanup was emitted.
	for _, code := range virtualKeysToRelease(l.virtualDown, l.physicalDown, l.physMods) {
		if err := l.writeUinputRaw(inputEvent{Type: evKey, Code: code, Value: 0}); err != nil {
			l.handleUinputWriteFailure(nil, 0)
			return false
		}
	}
	if err := l.writeUinputRaw(inputEvent{Type: evSyn, Code: synReport}); err != nil {
		l.handleUinputWriteFailure(nil, 0)
		return false
	}
	if l.userPaused {
		l.autoResume = false
		l.publish(backend.StatePaused, "")
	} else if err := l.eng.Resume(); err == nil {
		l.autoResume = false
		l.publish(backend.StateRunning, "")
	} else {
		l.autoResume = true
		l.publish(backend.StatePaused, "Input desynchronized; release all keys to resume.")
	}
	return true
}

func (l *inputLoop) reconcileVirtualKeys() error {
	for _, code := range virtualKeysToRelease(l.virtualDown, l.physicalDown, l.physMods) {
		if err := l.writeUinputRaw(inputEvent{Type: evKey, Code: code, Value: 0}); err != nil {
			return err
		}
	}
	return nil
}

func (l *inputLoop) tryAutoResume() {
	if !l.autoResume || l.eng.State() != engine.StateSuspended {
		return
	}
	if err := l.eng.Resume(); err == nil {
		l.autoResume = false
		l.publish(backend.StateRunning, "")
	}
}

func (l *inputLoop) processKeyEvent(ev inputEvent) bool {
	kind, ok := eventKindForValue(ev.Value)
	if !ok {
		return true
	}
	if slot, isMod := modifierSlotForKey(uint32(ev.Code)); isMod {
		switch ev.Value {
		case 1: // KeyDown
			l.modSlots |= slot
		case 0: // KeyUp
			l.modSlots &^= slot
		}
		l.physMods = modsForSlots(l.modSlots)
	}
	if l.physicalDown != nil {
		switch ev.Value {
		case 1:
			l.physicalDown[ev.Code] = struct{}{}
		case 0:
			delete(l.physicalDown, ev.Code)
		}
	}

	engineEv := engine.Event{
		Kind:         kind,
		Key:          engine.Key(ev.Code),
		PhysicalMods: l.physMods,
		DeviceID:     l.devPath,
		Origin:       engine.Physical,
	}
	dec := l.eng.Handle(engineEv)
	switch dec.Op {
	case engine.Pass:
		if err := l.writeUinputRaw(ev); err != nil {
			l.handleUinputWriteFailure(nil, 0)
			return false
		}
	case engine.Consume:
		// Dropped without output. The physical SYN_REPORT still writes a
		// SYN_REPORT to uinput to preserve packet boundaries.
	case engine.Replace:
		for i, out := range dec.Outputs {
			var outEv inputEvent
			if out.Forward {
				outEv = ev
			} else {
				value, ok := valueForOutput(out.Kind)
				if !ok {
					l.handleUinputWriteFailure(&dec, i)
					return false
				}
				outEv = inputEvent{Type: evKey, Code: uint16(out.Key), Value: value}
			}
			if err := l.writeUinputRaw(outEv); err != nil {
				// i outputs from the front of dec.Outputs were delivered.
				l.handleUinputWriteFailure(&dec, i)
				return false
			}
		}
	}
	if l.autoResume && l.eng.State() == engine.StateSuspended {
		if err := l.reconcileVirtualKeys(); err != nil {
			l.handleUinputWriteFailure(nil, 0)
			return false
		}
	}
	l.tryAutoResume()
	return true
}

func (l *inputLoop) processEvent(ev inputEvent) bool {
	if l.dropping {
		// Discard everything through the next SYN_REPORT, then resynchronize.
		if ev.Type == evSyn && ev.Code == synReport {
			l.dropping = false
			return l.finishDroppedSync()
		}
		return true
	}
	if ev.Type == evSyn {
		switch ev.Code {
		case synReport:
			if err := l.flushPacket(); err != nil {
				l.handleUinputWriteFailure(nil, 0)
				return false
			}
			return true
		case synDropped:
			l.dropping = true
			return true
		default:
			if err := l.writeUinputRaw(ev); err != nil {
				l.handleUinputWriteFailure(nil, 0)
				return false
			}
			return true
		}
	}
	if ev.Type == evKey {
		return l.processKeyEvent(ev)
	}
	if l.forwardNonKeyType(ev.Type) {
		if err := l.writeUinputRaw(ev); err != nil {
			l.handleUinputWriteFailure(nil, 0)
			return false
		}
	}
	return true
}

func (l *inputLoop) readPhysical() {
	var buf [4096]byte
	for l.physFd >= 0 {
		n, err := unix.Read(l.physFd, buf[:])
		if err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}
			if errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EWOULDBLOCK) {
				return
			}
			l.deviceLost()
			return
		}
		if n == 0 {
			l.deviceLost()
			return
		}
		l.pending = append(l.pending, buf[:n]...)
		consumed := 0
		for len(l.pending)-consumed >= inputEventSize {
			ev := decodeInputEvent(l.pending[consumed : consumed+inputEventSize])
			consumed += inputEventSize
			if !l.processEvent(ev) || l.physFd < 0 {
				l.pending = l.pending[:0]
				return
			}
		}
		if consumed > 0 {
			remaining := copy(l.pending, l.pending[consumed:])
			l.pending = l.pending[:remaining]
		}
	}
}

// readUinputLEDs drains EV_LED output events from the uinput fd (sent by the
// desktop through the virtual keyboard) and relays them best-effort to the
// physical device so its Caps Lock LED tracks the lock state.
func (l *inputLoop) readUinputLEDs() {
	var buf [inputEventSize * 16]byte
	for l.uinputFd >= 0 {
		n, err := unix.Read(l.uinputFd, buf[:])
		if err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}
			if errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EWOULDBLOCK) {
				return
			}
			l.virtualReadFailed(err)
			return
		}
		if n == 0 {
			return
		}
		for off := 0; off+inputEventSize <= n; off += inputEventSize {
			ev := decodeInputEvent(buf[off : off+inputEventSize])
			if ev.Type != evLed {
				// EV_MSC/EV_REP can loop back from our own injections; ignore.
				continue
			}
			if l.physFd < 0 {
				return
			}
			var out [inputEventSize]byte
			ev.marshal(out[:])
			_, _ = unix.Write(l.physFd, out[:]) // best effort LED sync
		}
	}
}

func (l *inputLoop) statusFor(state backend.State, message string) backend.Status {
	return backend.Status{
		State:          state,
		Message:        message,
		Device:         l.devPath,
		TapAction:      l.eng.TapAction(),
		OwnedModifiers: l.eng.Owned(),
	}
}

func (l *inputLoop) publish(state backend.State, message string) {
	l.a.publishStatus(l.statusFor(state, message))
}

func (l *inputLoop) ungrabPhysical() {
	if l.physFd >= 0 {
		_ = grabDevice(l.physFd, false)
	}
}

func (l *inputLoop) destroyUinput() {
	if l.uinputFd >= 0 {
		destroyUinputDevice(l.uinputFd)
		l.uinputFd = -1
	}
}

func (l *inputLoop) closePhysical() {
	if l.physFd >= 0 {
		_ = unix.Close(l.physFd)
		l.physFd = -1
	}
}

func (l *inputLoop) forceCloseResources() {
	l.ungrabPhysical()
	l.destroyUinput()
	l.closePhysical()
}

// initialSetup selects the keyboard, creates uinput first, then grabs the
// physical device and seeds pressed-key state from EVIOCGKEY.
func (l *inputLoop) initialSetup(ctx context.Context, enabled bool) error {
	phys, err := openSelectedDevice(l.requestedDevice, false)
	if err != nil {
		return err
	}
	ui, err := createUinput(ctx, phys)
	if err != nil {
		_ = unix.Close(phys.fd)
		return err
	}
	if err := grabDevice(phys.fd, true); err != nil {
		destroyUinputDevice(ui.fd)
		_ = unix.Close(phys.fd)
		return grabError(phys.path, err)
	}
	keys, mods, err := queryPressedKeys(phys.fd)
	if err != nil {
		_ = grabDevice(phys.fd, false)
		destroyUinputDevice(ui.fd)
		_ = unix.Close(phys.fd)
		return &backend.Error{
			Message: fmt.Sprintf("Cannot read keyboard state from %s after grabbing it (%v); the keyboard was released, retry Start. See docs/platform/linux.md.", phys.path, err),
			Err:     err,
		}
	}

	l.physFd = phys.fd
	l.uinputFd = ui.fd
	l.devPath = phys.path
	l.devInfo = phys
	l.physMods = mods
	l.modSlots = modifierSlotsForKeys(keys)
	l.virtualDown = make(map[uint16]struct{})
	l.physicalDown = physicalKeySet(keys)
	l.pending = nil
	l.dropping = false
	l.autoResume = false
	l.userPaused = !enabled
	l.restored = false
	l.failed = false
	l.fatalErr = nil
	if enabled {
		l.eng.SyncDevice(l.devPath, keys)
	} else {
		_ = l.eng.Reset(0)
		l.eng.SyncDevice(l.devPath, keys)
	}
	return nil
}

// setupForResume reopens/recreates/grabs the keyboard after Restore, allowing
// auto-selection if the originally requested path has disappeared.
func (l *inputLoop) setupForResume(ctx context.Context) error {
	l.forceCloseResources()
	phys, err := openSelectedDevice(l.requestedDevice, true)
	if err != nil {
		return err
	}
	ui, err := createUinput(ctx, phys)
	if err != nil {
		_ = unix.Close(phys.fd)
		return err
	}
	if err := grabDevice(phys.fd, true); err != nil {
		destroyUinputDevice(ui.fd)
		_ = unix.Close(phys.fd)
		return grabError(phys.path, err)
	}
	keys, mods, err := queryPressedKeys(phys.fd)
	if err != nil {
		_ = grabDevice(phys.fd, false)
		destroyUinputDevice(ui.fd)
		_ = unix.Close(phys.fd)
		return &backend.Error{
			Message: fmt.Sprintf("Cannot read keyboard state from %s after grabbing it (%v); the keyboard was released, retry Resume. See docs/platform/linux.md.", phys.path, err),
			Err:     err,
		}
	}
	l.physFd = phys.fd
	l.uinputFd = ui.fd
	l.devPath = phys.path
	l.devInfo = phys
	l.physMods = mods
	l.modSlots = modifierSlotsForKeys(keys)
	l.virtualDown = make(map[uint16]struct{})
	l.physicalDown = physicalKeySet(keys)
	l.pending = nil
	l.dropping = false
	l.autoResume = false
	l.userPaused = true
	l.eng.Reset(mods)
	l.eng.SyncDevice(l.devPath, keys)
	return nil
}

func (l *inputLoop) pauseCommand() error {
	if l.restored {
		// Native keyboard is already restored; remain paused.
		return nil
	}
	if l.failed {
		if l.fatalErr != nil {
			return l.fatalErr
		}
		return &backend.Error{Kind: backend.ErrNotRunning, Message: "Linux keyboard is in an error state; reconnect and choose Restore, then Resume."}
	}
	if l.eng.State() != engine.StateSuspended {
		cleanup := l.eng.Reset(l.physMods)
		if err := l.injectOutputs(cleanup); err != nil {
			return l.handleUinputWriteFailure(nil, 0)
		}
		l.autoResume = false
		l.userPaused = true
		l.publish(backend.StatePaused, "")
		return nil
	}
	if l.autoResume || !l.userPaused {
		l.autoResume = false
		l.userPaused = true
		l.publish(backend.StatePaused, "")
	}
	return nil
}

const restoredMessage = "Restored to native keyboard"

func (l *inputLoop) restoreCommand() error {
	if l.restored {
		l.publish(backend.StatePaused, restoredMessage)
		return nil
	}
	if l.failed {
		l.failed = false
		l.fatalErr = nil
		_ = l.eng.Reset(0)
		l.eng.SyncDevice(l.devPath, nil)
		l.physMods = 0
		l.modSlots = 0
		l.virtualDown = nil
		l.physicalDown = nil
		l.userPaused = true
		l.restored = true
		l.publish(backend.StatePaused, restoredMessage)
		return nil
	}

	cleanup := l.eng.Reset(l.physMods)
	l.autoResume = false
	if l.uinputFd >= 0 && len(cleanup) > 0 {
		_ = l.injectOutputs(cleanup) // best effort cleanup before teardown
	}
	l.eng.SyncDevice(l.devPath, nil)
	l.ungrabPhysical()
	l.destroyUinput()
	l.closePhysical()
	l.physMods = 0
	l.modSlots = 0
	l.virtualDown = nil
	l.physicalDown = nil
	l.dropping = false
	l.pending = l.pending[:0]
	l.failed = false
	l.fatalErr = nil
	l.userPaused = true
	l.restored = true
	l.publish(backend.StatePaused, restoredMessage)
	return nil
}

func (l *inputLoop) resumeCommand(ctx context.Context) error {
	if l.restored {
		if l.physFd < 0 || l.uinputFd < 0 {
			if err := l.setupForResume(ctx); err != nil {
				l.publish(backend.StateError, err.Error())
				return err
			}
		}
		l.restored = false
		l.failed = false
		l.fatalErr = nil
		if err := l.eng.Resume(); err != nil {
			if errors.Is(err, engine.ErrNotNeutral) {
				msg := "Keyboard is not neutral; release all keys and modifiers, then choose Resume."
				l.publish(backend.StatePaused, msg)
				return &backend.Error{Kind: backend.ErrNotNeutral, Message: msg}
			}
			werr := &backend.Error{
				Message: fmt.Sprintf("Cannot resume remapping (%v); release all keys and choose Resume again.", err),
				Err:     err,
			}
			l.publish(backend.StatePaused, werr.Message)
			return werr
		}
		l.autoResume = false
		l.userPaused = false
		l.publish(backend.StateRunning, "")
		return nil
	}
	if l.failed {
		if l.fatalErr != nil {
			return l.fatalErr
		}
		return &backend.Error{
			Kind:    backend.ErrNotRunning,
			Message: "Linux keyboard is stopped in an error state; reconnect it, choose Restore, then Resume, or restart Ultrakey.",
		}
	}
	if l.eng.State() == engine.StateSuspended {
		if err := l.eng.Resume(); err != nil {
			if errors.Is(err, engine.ErrNotNeutral) {
				return &backend.Error{
					Kind:    backend.ErrNotNeutral,
					Message: "Keyboard is not neutral; release all keys and modifiers, then choose Resume.",
				}
			}
			return &backend.Error{
				Message: fmt.Sprintf("Cannot resume remapping (%v); release all keys and choose Resume again.", err),
				Err:     err,
			}
		}
		l.autoResume = false
		l.userPaused = false
		l.publish(backend.StateRunning, "")
		return nil
	}
	return nil
}

func (l *inputLoop) setTapCommand(action engine.TapAction) error {
	if err := l.eng.SetTapAction(action); err != nil {
		return backend.SetupError(backend.ErrUnsupported, "Cannot set tap action: %v", err)
	}
	st := l.a.snapshotStatus()
	st.TapAction = l.eng.TapAction()
	st.OwnedModifiers = l.eng.Owned()
	l.a.publishStatus(st)
	return nil
}

func (l *inputLoop) closeCommand() {
	if l.physFd >= 0 || l.uinputFd >= 0 {
		cleanup := l.eng.Reset(l.physMods)
		if l.uinputFd >= 0 && len(cleanup) > 0 {
			_ = l.injectOutputs(cleanup) // best effort cleanup
		}
		l.eng.SyncDevice(l.devPath, nil)
		l.ungrabPhysical()
		l.destroyUinput()
		l.closePhysical()
	}
	l.autoResume = false
	l.dropping = false
	l.pending = l.pending[:0]
	l.physMods = 0
	l.modSlots = 0
	l.virtualDown = nil
	l.physicalDown = nil
	l.restored = false
	l.failed = false
	l.fatalErr = nil
	st := l.statusFor(backend.StateStopped, "Stopped")
	l.a.setStoppedAndClearHooks(st)
}

func (l *inputLoop) execute(cmd *controlCommand) bool {
	var err error
	switch cmd.kind {
	case cmdPause:
		err = l.pauseCommand()
	case cmdResume:
		ctx := cmd.ctx
		if ctx == nil {
			ctx = context.Background()
		}
		err = l.resumeCommand(ctx)
	case cmdRestore:
		err = l.restoreCommand()
	case cmdSetTap:
		err = l.setTapCommand(cmd.action)
	case cmdClose:
		l.closeCommand()
		if cmd.resp != nil {
			cmd.resp <- nil
		}
		return false
	default:
		err = &backend.Error{Kind: backend.ErrUnsupported, Message: "Unknown control command."}
	}
	if cmd.resp != nil {
		cmd.resp <- err
	}
	return true
}

func (l *inputLoop) processCommands() bool {
	for {
		select {
		case cmd := <-l.a.cmdCh:
			if !l.execute(cmd) {
				return true
			}
		default:
			return false
		}
	}
}

func (l *inputLoop) run() {
	defer close(l.a.loopDone)
	l.a.fireCurrentStatus()
	for {
		if l.processCommands() {
			return
		}
		if l.physFd < 0 {
			// Error or restored state: no device is polled; wait solely for
			// control commands (Restore/Resume/Close).
			cmd, ok := <-l.a.cmdCh
			if !ok {
				l.closeCommand()
				return
			}
			if !l.execute(cmd) {
				return
			}
			continue
		}

		fds := []unix.PollFd{
			{Fd: int32(l.physFd), Events: unix.POLLIN},
			{Fd: int32(l.uinputFd), Events: unix.POLLIN},
		}
		n, err := unix.Poll(fds, pollTimeoutMs)
		if err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}
			l.deviceLost()
			continue
		}
		if n <= 0 {
			continue
		}
		physRev := fds[0].Revents
		if l.physFd >= 0 && physRev&unix.POLLIN != 0 {
			l.readPhysical()
		}
		if l.physFd >= 0 && physRev&(unix.POLLHUP|unix.POLLERR|unix.POLLNVAL) != 0 {
			l.deviceLost()
		}
		if l.physFd >= 0 {
			uiRev := fds[1].Revents
			if uiRev&unix.POLLIN != 0 {
				l.readUinputLEDs()
			}
			if l.physFd >= 0 && uiRev&(unix.POLLHUP|unix.POLLERR|unix.POLLNVAL) != 0 {
				l.virtualReadFailed(fmt.Errorf("uinput poll reported hangup or error"))
			}
		}
	}
}
