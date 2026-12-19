package engine

import (
	"fmt"
	"sort"
)

// Engine is the deterministic remapping state machine. It is not safe for
// concurrent use; adapters serialize access on their input loop.
type Engine struct {
	cfg       Config
	capsKey   Key
	chord     []ChordModifier
	chordMask Modifier
	escapeKey Key
	tapKey    Key
	state     State
	physMods  Modifier
	owned     Modifier
	down      map[pressID]struct{}
	downCount map[Key]int
}

type pressID struct {
	device string
	key    Key
}

// New validates cfg and returns an idle engine.
func New(cfg Config) (*Engine, error) {
	if cfg.CapsKey == 0 {
		return nil, fmt.Errorf("%w: CapsKey is required", ErrInvalidConfig)
	}
	if len(cfg.Chord) == 0 {
		return nil, fmt.Errorf("%w: Chord must not be empty", ErrInvalidConfig)
	}
	seenMods := Modifier(0)
	seenKeys := map[Key]bool{cfg.CapsKey: true}
	chord := make([]ChordModifier, len(cfg.Chord))
	for i, cm := range cfg.Chord {
		if cm.Mod == 0 || cm.Mod&^allModifiers != 0 || cm.Mod&(cm.Mod-1) != 0 {
			return nil, fmt.Errorf("%w: Chord[%d] has invalid modifier %d", ErrInvalidConfig, i, cm.Mod)
		}
		if seenMods&cm.Mod != 0 {
			return nil, fmt.Errorf("%w: duplicate Chord modifier %s", ErrInvalidConfig, cm.Mod)
		}
		if cm.Key == 0 {
			return nil, fmt.Errorf("%w: Chord[%d] key is required", ErrInvalidConfig, i)
		}
		if seenKeys[cm.Key] {
			return nil, fmt.Errorf("%w: duplicate output key in Chord[%d]", ErrInvalidConfig, i)
		}
		seenMods |= cm.Mod
		seenKeys[cm.Key] = true
		chord[i] = cm
	}

	tapKey := cfg.TapKey
	switch cfg.TapAction {
	case TapEscape:
		if tapKey == 0 {
			return nil, fmt.Errorf("%w: TapKey is required for TapEscape", ErrInvalidConfig)
		}
		if tapKey == cfg.CapsKey || seenKeys[tapKey] {
			return nil, fmt.Errorf("%w: TapKey collides with CapsKey or a Chord key", ErrInvalidConfig)
		}
	case TapCapsLock:
		tapKey = cfg.CapsKey
	default:
		return nil, fmt.Errorf("%w: unknown TapAction %d", ErrInvalidConfig, cfg.TapAction)
	}

	cfg.Chord = chord
	return &Engine{
		cfg:       cfg,
		capsKey:   cfg.CapsKey,
		chord:     chord,
		chordMask: seenMods,
		escapeKey: cfg.TapKey,
		tapKey:    tapKey,
		state:     StateIdle,
		down:      make(map[pressID]struct{}),
		downCount: make(map[Key]int),
	}, nil
}

// SetTapAction changes the tap action for future taps without disturbing the
// current gesture state. It is intended to be called serialized on the input
// loop.
func (e *Engine) SetTapAction(action TapAction) error {
	switch action {
	case TapEscape:
		if e.escapeKey == 0 {
			return fmt.Errorf("%w: no Escape tap key configured", ErrInvalidConfig)
		}
		e.cfg.TapAction = action
		e.tapKey = e.escapeKey
	case TapCapsLock:
		e.cfg.TapAction = action
		e.tapKey = e.capsKey
	default:
		return fmt.Errorf("%w: unknown TapAction %d", ErrInvalidConfig, action)
	}
	return nil
}

// TapAction returns the active tap action.
func (e *Engine) TapAction() TapAction { return e.cfg.TapAction }

// SyncDevice replaces the engine's pressed-key bookkeeping for one device.
// Adapters call it after querying actual physical state on SYN_DROPPED, wake,
// or resume so neutral checks reflect reality. It does not release owned
// modifiers; call Reset for that.
func (e *Engine) SyncDevice(device string, keys []Key) {
	for id := range e.down {
		if id.device != device {
			continue
		}
		delete(e.down, id)
		if n := e.downCount[id.key] - 1; n > 0 {
			e.downCount[id.key] = n
		} else {
			delete(e.downCount, id.key)
		}
	}
	for _, key := range keys {
		id := pressID{device: device, key: key}
		if _, ok := e.down[id]; ok {
			continue
		}
		e.down[id] = struct{}{}
		e.downCount[key]++
	}
}

// State returns the current lifecycle state.
func (e *Engine) State() State { return e.state }

// Owned returns the modifiers Ultrakey currently holds logically.
func (e *Engine) Owned() Modifier { return e.owned }

// PhysicalMods returns the last observed physical modifier state.
func (e *Engine) PhysicalMods() Modifier { return e.physMods }

// PressedKeys returns the currently tracked pressed key codes in sorted order.
// It is intended for debug snapshots and diagnostics.
func (e *Engine) PressedKeys() []Key {
	seen := make(map[Key]bool, len(e.down))
	for id := range e.down {
		seen[id.key] = true
	}
	keys := make([]Key, 0, len(seen))
	for key := range seen {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	return keys
}

// Handle consumes one normalized edge and returns the ordered decision.
func (e *Engine) Handle(ev Event) Decision {
	if ev.Origin != Physical {
		return Decision{Op: Pass}
	}

	oldPhys := e.physMods
	newPhys := ev.PhysicalMods
	wasDown := e.downCount[ev.Key] > 0
	e.trackPressed(ev)

	if e.state == StateSuspended {
		e.physMods = newPhys
		return Decision{Op: Pass}
	}

	switch e.state {
	case StateIdle:
		e.physMods = newPhys
		if ev.Kind == KeyDown && ev.Key == e.capsKey {
			e.state = StateArmed
			return Decision{Op: Consume}
		}
		return Decision{Op: Pass}

	case StateArmed:
		e.physMods = newPhys
		if ev.Key == e.capsKey {
			switch ev.Kind {
			case KeyDown, KeyRepeat:
				return Decision{Op: Consume}
			case KeyUp:
				e.state = StateIdle
				return e.tapDecision()
			}
		}
		if ev.Kind == KeyDown {
			if wasDown {
				// A key already held before Caps (or a duplicate down edge) never
				// starts a chord merely because it repeats.
				return Decision{Op: Pass}
			}
			return e.commitChord(ev)
		}
		return Decision{Op: Pass}

	case StateChorded:
		e.physMods = newPhys
		if ev.Key == e.capsKey {
			switch ev.Kind {
			case KeyDown, KeyRepeat:
				return Decision{Op: Consume}
			case KeyUp:
				return e.releaseChord(newPhys)
			}
		}

		added := newPhys &^ oldPhys
		removed := oldPhys &^ newPhys
		chordAdded := added & e.chordMask
		chordRemoved := removed & e.chordMask

		// A physical release of a chord modifier must not reach the
		// destination while chorded; Ultrakey now owns that modifier.
		e.owned |= chordRemoved
		if chordRemoved != 0 && ev.Kind == KeyUp {
			return Decision{Op: Consume}
		}

		// A physical press for a chord modifier Ultrakey already holds
		// logically is swallowed so the destination sees no duplicate down.
		if chordAdded != 0 && chordAdded&^e.owned == 0 && ev.Kind == KeyDown {
			return Decision{Op: Consume}
		}
		return Decision{Op: Pass}
	}

	// Unreachable; keep ordinary pass-through if a new state is added.
	return Decision{Op: Pass}
}

func (e *Engine) commitChord(ev Event) Decision {
	e.state = StateChorded
	e.owned = e.chordMask &^ e.physMods

	if e.owned == 0 {
		return Decision{Op: Pass}
	}

	outputs := make([]OutputEvent, 0, len(e.chord)+1)
	for _, cm := range e.chord {
		if e.owned&cm.Mod != 0 {
			outputs = append(outputs, OutputEvent{
				Kind:     KeyDown,
				Key:      cm.Key,
				Modifier: cm.Mod,
			})
		}
	}
	// Forward the original event unchanged after the modifiers are active.
	outputs = append(outputs, OutputEvent{Kind: ev.Kind, Key: ev.Key, Forward: true})
	return Decision{Op: Replace, Outputs: outputs}
}

func (e *Engine) releaseChord(physMods Modifier) Decision {
	ownedBefore := e.owned
	var outputs []OutputEvent
	for i := len(e.chord) - 1; i >= 0; i-- {
		cm := e.chord[i]
		if ownedBefore&cm.Mod == 0 {
			continue
		}
		// Never send an up that cancels a physically held modifier.
		if physMods&cm.Mod != 0 {
			continue
		}
		outputs = append(outputs, OutputEvent{
			Kind:     KeyUp,
			Key:      cm.Key,
			Modifier: cm.Mod,
		})
	}
	e.owned = 0
	e.state = StateIdle
	if len(outputs) == 0 {
		return Decision{Op: Consume, ownedBefore: ownedBefore}
	}
	return Decision{Op: Replace, Outputs: outputs, ownedBefore: ownedBefore}
}

func (e *Engine) tapDecision() Decision {
	return Decision{
		Op: Replace,
		Outputs: []OutputEvent{
			{Kind: KeyDown, Key: e.tapKey},
			{Kind: KeyUp, Key: e.tapKey},
		},
	}
}

func (e *Engine) trackPressed(ev Event) {
	id := pressID{device: ev.DeviceID, key: ev.Key}
	switch ev.Kind {
	case KeyDown:
		if _, ok := e.down[id]; ok {
			return
		}
		e.down[id] = struct{}{}
		e.downCount[ev.Key]++
	case KeyUp:
		if _, ok := e.down[id]; !ok {
			return
		}
		delete(e.down, id)
		if n := e.downCount[ev.Key] - 1; n > 0 {
			e.downCount[ev.Key] = n
		} else {
			delete(e.downCount, ev.Key)
		}
	}
}

// Reset clears ownership, drops any pending tap, and suspends remapping while
// keeping physical key tracking. Call it for Pause, stop, session loss, device
// removal, failed output, or input desync. The returned outputs release only
// modifiers Ultrakey added that are not physically held; inject them tagged.
// Resume only accepts a neutral keyboard.
func (e *Engine) Reset(physicalMods Modifier) []OutputEvent {
	e.physMods = physicalMods
	if e.state == StateSuspended {
		return nil
	}
	var outputs []OutputEvent
	if e.state == StateChorded {
		for i := len(e.chord) - 1; i >= 0; i-- {
			cm := e.chord[i]
			if e.owned&cm.Mod == 0 {
				continue
			}
			if physicalMods&cm.Mod != 0 {
				continue
			}
			outputs = append(outputs, OutputEvent{
				Kind:     KeyUp,
				Key:      cm.Key,
				Modifier: cm.Mod,
			})
		}
	}
	e.owned = 0
	e.state = StateSuspended
	return outputs
}

// Resume re-enables remapping only when no physical key or modifier is held.
func (e *Engine) Resume() error {
	if e.state != StateSuspended {
		return ErrNotSuspended
	}
	if len(e.down) != 0 || e.physMods != 0 {
		return ErrNotNeutral
	}
	e.state = StateIdle
	e.owned = 0
	return nil
}

// DeviceLost forgets keys tracked for a removed device. If a gesture is in
// progress it resets ownership and suspends, returning cleanup outputs.
func (e *Engine) DeviceLost(device string, physicalMods Modifier) []OutputEvent {
	for id := range e.down {
		if id.device != device {
			continue
		}
		delete(e.down, id)
		if n := e.downCount[id.key] - 1; n > 0 {
			e.downCount[id.key] = n
		} else {
			delete(e.downCount, id.key)
		}
	}
	e.physMods = physicalMods
	if e.state == StateArmed || e.state == StateChorded {
		return e.Reset(physicalMods)
	}
	return nil
}

// OutputFailed reconciles a Replace decision whose outputs partially applied.
// applied is the number of outputs from the front of d.Outputs that were
// delivered; the next output failed. It returns ordered synthetic key-up
// outputs to release keys/owned modifiers that remain logically down. The
// engine becomes suspended and requires a neutral keyboard before Resume.
func (e *Engine) OutputFailed(d Decision, applied int, physicalMods Modifier) []OutputEvent {
	if applied < 0 {
		applied = 0
	}
	if applied > len(d.Outputs) {
		applied = len(d.Outputs)
	}

	var outstanding []OutputEvent
	for i := 0; i < applied; i++ {
		out := d.Outputs[i]
		if out.Forward {
			continue
		}
		switch out.Kind {
		case KeyDown:
			outstanding = append(outstanding, out)
		case KeyUp:
			for j := len(outstanding) - 1; j >= 0; j-- {
				if outstanding[j].Key == out.Key {
					outstanding = append(outstanding[:j], outstanding[j+1:]...)
					break
				}
			}
		}
	}

	var cleanup []OutputEvent
	for i := len(outstanding) - 1; i >= 0; i-- {
		out := outstanding[i]
		if out.Modifier != 0 && physicalMods&out.Modifier != 0 {
			continue
		}
		cleanup = append(cleanup, OutputEvent{
			Kind:     KeyUp,
			Key:      out.Key,
			Modifier: out.Modifier,
		})
	}

	// Retry owned-modifier releases from the decision that never applied.
	for i := applied; i < len(d.Outputs); i++ {
		out := d.Outputs[i]
		if out.Forward || out.Kind != KeyUp || out.Modifier == 0 {
			continue
		}
		if d.ownedBefore&out.Modifier == 0 {
			continue
		}
		if physicalMods&out.Modifier != 0 {
			continue
		}
		cleanup = append(cleanup, out)
	}

	e.owned = 0
	e.state = StateSuspended
	e.physMods = physicalMods
	return cleanup
}
