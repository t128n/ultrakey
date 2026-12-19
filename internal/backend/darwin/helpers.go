package darwin

import "github.com/t128n/ultrakey/internal/engine"

// macOS virtual key codes from Carbon HIToolbox Events.h (kVK_*).
const (
	keyCapsLock engine.Key = 57 // kVK_CapsLock
	keyF19      engine.Key = 80 // kVK_F19: HID-remapped Caps Lock trigger
	keyEscape   engine.Key = 53 // kVK_Escape

	keyCommand engine.Key = 55 // kVK_Command
	keyShift   engine.Key = 56 // kVK_Shift
	keyOption  engine.Key = 58 // kVK_Option
	keyControl engine.Key = 59 // kVK_Control

	keyRightCommand engine.Key = 54 // kVK_RightCommand
	keyRightShift   engine.Key = 60 // kVK_RightShift
	keyRightOption  engine.Key = 61 // kVK_RightOption
	keyRightControl engine.Key = 62 // kVK_RightControl
)

// physicalModifierKeys lists the modifier keycodes whose held state is tracked
// individually so left/right siblings can be told apart.
var physicalModifierKeys = []engine.Key{
	keyRightCommand, keyCommand,
	keyRightShift, keyShift,
	keyRightOption, keyOption,
	keyRightControl, keyControl,
}

// CoreGraphics event constants mirrored from CGEventTypes.h / CGEventSource.h.
// bridge.c has compile-time assertions that the SDK values match these.
const (
	cgEventKeyDown                uint32 = 10         // kCGEventKeyDown
	cgEventKeyUp                  uint32 = 11         // kCGEventKeyUp
	cgEventFlagsChanged           uint32 = 12         // kCGEventFlagsChanged
	cgEventTapDisabledByTimeout   uint32 = 0xFFFFFFFE // kCGEventTapDisabledByTimeout
	cgEventTapDisabledByUserInput uint32 = 0xFFFFFFFF // kCGEventTapDisabledByUserInput
	cgEventSourceStateHIDSystem   int32  = 1          // kCGEventSourceStateHIDSystemState
)

// CoreGraphics event flag masks from IOKit NX_* masks used by CGEventTypes.h.
const (
	cgFlagMaskAlphaShift uint64 = 0x00010000 // NX_ALPHASHIFTMASK
	cgFlagMaskShift      uint64 = 0x00020000 // NX_SHIFTMASK
	cgFlagMaskControl    uint64 = 0x00040000 // NX_CONTROLMASK
	cgFlagMaskAlternate  uint64 = 0x00080000 // NX_ALTERNATEMASK
	cgFlagMaskCommand    uint64 = 0x00100000 // NX_COMMANDMASK
	cgFlagMaskNumericPad uint64 = 0x00200000 // NX_NUMERICPADMASK

	cgFlagMaskSecondaryFn uint64 = 0x00800000 // NX_SECONDARYFNMASK
	// Hyperkey-compatible flags stripped while chorded so a latched Caps Lock
	// or synthetic transport bit cannot leak into chorded key events.
	cgFlagMaskStripChorded uint64 = cgFlagMaskAlphaShift | cgFlagMaskSecondaryFn | 0x20000000

	cgChordFlags = cgFlagMaskControl | cgFlagMaskAlternate | cgFlagMaskShift | cgFlagMaskCommand
)

// Callback action codes shared with bridge.c. Only actionDrop is tested in C;
// modified events have already had their flags set through uk_event_set_flags
// before the callback returns the original event.
const (
	actionDrop     int32 = 0
	actionPass     int32 = 1
	actionModified int32 = 2
)

// engineConfig returns the engine configuration for the macOS backend. Key
// identities are virtual keycodes. The Chord output keys are used only for
// trace readability and engine ownership bookkeeping in flags mode; synthetic
// modifier key events are never posted.
func engineConfig(action engine.TapAction) engine.Config {
	return engine.Config{
		CapsKey: keyCapsLock,
		Chord: []engine.ChordModifier{
			{Mod: engine.ModCtrl, Key: keyControl},
			{Mod: engine.ModAlt, Key: keyOption},
			{Mod: engine.ModShift, Key: keyShift},
			{Mod: engine.ModSuper, Key: keyCommand},
		},
		TapAction: action,
		TapKey:    keyEscape,
	}
}

// mapCGFlags converts CoreGraphics event flags to engine modifiers. Only the
// four chord-capable modifiers are mapped; AlphaShift, Fn, NumericPad, Help,
// and device-dependent bits are ignored.
func mapCGFlags(flags uint64) engine.Modifier {
	var mods engine.Modifier
	if flags&cgFlagMaskControl != 0 {
		mods |= engine.ModCtrl
	}
	if flags&cgFlagMaskAlternate != 0 {
		mods |= engine.ModAlt
	}
	if flags&cgFlagMaskShift != 0 {
		mods |= engine.ModShift
	}
	if flags&cgFlagMaskCommand != 0 {
		mods |= engine.ModSuper
	}
	return mods
}

// roleFlag returns the CoreGraphics flag mask for one modifier role.
func roleFlag(role engine.Modifier) uint64 {
	switch role {
	case engine.ModCtrl:
		return cgFlagMaskControl
	case engine.ModAlt:
		return cgFlagMaskAlternate
	case engine.ModShift:
		return cgFlagMaskShift
	case engine.ModSuper:
		return cgFlagMaskCommand
	default:
		return 0
	}
}

// modifierKeyRole maps a macOS modifier virtual keycode to its logical role.
// Caps Lock (57) and Fn (63) are not chord modifiers and return false.
func modifierKeyRole(key engine.Key) (engine.Modifier, bool) {
	switch key {
	case keyCommand, keyRightCommand:
		return engine.ModSuper, true
	case keyShift, keyRightShift:
		return engine.ModShift, true
	case keyOption, keyRightOption:
		return engine.ModAlt, true
	case keyControl, keyRightControl:
		return engine.ModCtrl, true
	default:
		return 0, false
	}
}

// chordFlagsForState returns the event flags to deliver for state. In
// StateChorded Hyperkey-style normalization strips AlphaShift, SecondaryFn,
// and the synthetic transport bit, then adds the chord modifier flags to the
// event's remaining flags; other states leave the flags untouched. changed is
// true only when the flags value differs, meaning the event must be returned
// as modified.
func chordFlagsForState(state engine.State, flags uint64) (uint64, bool) {
	if state != engine.StateChorded {
		return flags, false
	}
	next := (flags &^ cgFlagMaskStripChorded) | cgChordFlags
	return next, next != flags
}

// outputTagMagic marks events posted by this backend. Its top 32 bits are the
// ASCII string "ULKY" so ordinary user-data values do not collide.
const outputTagMagic uint64 = 0x554C4B5900000000

// outputTag packs the process-specific kCGEventSourceUserData tag as
// magic XOR pid. The value fits in int64 without setting the sign bit.
func outputTag(pid int) int64 {
	return int64(outputTagMagic ^ uint64(uint32(pid)))
}

// rawEvent is the subset of CoreGraphics event metadata used by the pure
// normalization helpers.
type rawEvent struct {
	evType      uint32
	keycode     uint16
	flags       uint64
	autorepeat  bool
	userData    int64
	sourceState int32
}

// isOwnOutput reports whether the event carries this backend's output tag.
func (r rawEvent) isOwnOutput(tag int64) bool {
	return r.userData == tag
}

// isForeignSynthetic reports whether the event's source state indicates it was
// injected rather than produced by the HID system. Events created with the HID
// system state table are indistinguishable from hardware and are not detected
// by this check.
func (r rawEvent) isForeignSynthetic() bool {
	return r.sourceState != cgEventSourceStateHIDSystem
}

// outputClass is how a Replace output is translated to flags mode.
type outputClass uint8

const (
	// outputIgnoreModifier is a synthetic chord modifier Down/Up. Flags mode
	// expresses these through CGEventFlags and never posts or latches them.
	outputIgnoreModifier outputClass = iota
	// outputForwardOriginal delivers the original physical event, modified
	// with chord flags when the engine is chorded.
	outputForwardOriginal
	// outputPostKey posts a tagged synthetic keyboard event (Escape or
	// Caps Lock tap outputs).
	outputPostKey
)

// classifyOutput maps one engine output to its flags-mode handling.
func classifyOutput(out engine.OutputEvent) outputClass {
	if out.Forward {
		return outputForwardOriginal
	}
	if out.Modifier != 0 {
		return outputIgnoreModifier
	}
	return outputPostKey
}

func newPhysicalEvent(kind engine.EventKind, key engine.Key, mods engine.Modifier, device string) engine.Event {
	return engine.Event{
		Kind:         kind,
		Key:          key,
		PhysicalMods: mods,
		DeviceID:     device,
		Origin:       engine.Physical,
	}
}

// capsEdgeKind maps a CoreGraphics key event for the HID-remapped Caps Lock
// trigger (F19) to the engine's Caps key edge. The adapter deliberately never
// forwards the F19 event itself.
func capsEdgeKind(evType uint32, autorepeat bool) (engine.EventKind, bool) {
	switch evType {
	case cgEventKeyDown:
		if autorepeat {
			return engine.KeyRepeat, true
		}
		return engine.KeyDown, true
	case cgEventKeyUp:
		return engine.KeyUp, true
	default:
		return 0, false
	}
}

// eventNormalizer derives normalized physical edges from CoreGraphics events.
// It is not safe for concurrent use; the adapter serializes access.
type eventNormalizer struct {
	modDown map[engine.Key]bool
}

func newEventNormalizer() *eventNormalizer {
	return &eventNormalizer{modDown: make(map[engine.Key]bool)}
}

// resync replaces tracked pressed state from an authoritative snapshot, such
// as CGEventSourceKeyState queries at start, after a tap disable, or on Resume
// after Restore.
func (n *eventNormalizer) resync(modDown map[engine.Key]bool) {
	n.modDown = make(map[engine.Key]bool, len(modDown))
	for key, down := range modDown {
		if down {
			n.modDown[key] = true
		}
	}
}

func (n *eventNormalizer) anyModifierDown(role engine.Modifier) bool {
	for key, down := range n.modDown {
		if !down {
			continue
		}
		if r, ok := modifierKeyRole(key); ok && r == role {
			return true
		}
	}
	return false
}

// normalize turns one physical CoreGraphics keyboard event into a normalized
// engine edge. handled is false when no fresh edge should reach the engine:
// Caps Lock/F19 trigger events (handled by the adapter or passed natively),
// non-modifier flagsChanged keys such as Fn, or non-key events.
func (n *eventNormalizer) normalize(evType uint32, keycode uint16, flags uint64, autorepeat bool, device string) (engine.Event, bool) {
	key := engine.Key(keycode)
	mods := mapCGFlags(flags)
	if key == keyCapsLock || key == keyF19 {
		return engine.Event{}, false
	}

	switch evType {
	case cgEventKeyDown, cgEventKeyUp:
		kind := engine.KeyDown
		switch {
		case evType == cgEventKeyUp:
			kind = engine.KeyUp
		case autorepeat:
			kind = engine.KeyRepeat
		}

		if role, ok := modifierKeyRole(key); ok {
			mods = n.trackModifierKeyEvent(key, role, kind, mods)
		}
		return newPhysicalEvent(kind, key, mods, device), true

	case cgEventFlagsChanged:
		role, ok := modifierKeyRole(key)
		if !ok {
			// Fn and other non-chord flagsChanged keys are passed through by
			// the caller without touching engine state.
			return engine.Event{}, false
		}

		var kind engine.EventKind
		if n.modDown[key] {
			// The second edge for this keycode is a release, even when the
			// aggregate role flag remains set because the left/right sibling
			// of the same role is still held.
			delete(n.modDown, key)
			kind = engine.KeyUp
		} else if flags&roleFlag(role) != 0 {
			n.modDown[key] = true
			kind = engine.KeyDown
		} else {
			// A release for a key whose press was not observed (for example
			// held before the tap started and not caught by seeding). Emitting
			// KeyUp lets the engine track the release without inventing a hold.
			kind = engine.KeyUp
		}

		// Post-change physical flags: derive the role bit from our per-key
		// state so left/right overlaps and stale event flags cannot leave the
		// engine's physical overlap transitions wrong.
		if n.anyModifierDown(role) {
			mods |= role
		} else {
			mods &^= role
		}
		return newPhysicalEvent(kind, key, mods, device), true
	}

	return engine.Event{}, false
}

func (n *eventNormalizer) trackModifierKeyEvent(key engine.Key, role engine.Modifier, kind engine.EventKind, mods engine.Modifier) engine.Modifier {
	switch kind {
	case engine.KeyDown:
		n.modDown[key] = true
	case engine.KeyUp:
		delete(n.modDown, key)
	}
	if kind == engine.KeyRepeat {
		if n.anyModifierDown(role) {
			return mods | role
		}
		return mods
	}
	if n.anyModifierDown(role) {
		return mods | role
	}
	return mods &^ role
}
