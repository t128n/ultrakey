// Package engine implements Ultrakey's deterministic Caps Lock remapping
// logic. It consumes already-normalized physical key edges and returns ordered
// output decisions. It performs no I/O and never touches live input devices.
package engine

import (
	"errors"
	"fmt"
	"strings"
)

// Key is an opaque adapter key identity. Adapters use stable native key codes
// so forwarded events preserve the original key identity.
type Key uint32

// Modifier is a set of keyboard modifiers.
type Modifier uint8

const (
	ModCtrl Modifier = 1 << iota
	ModAlt
	ModShift
	ModSuper
)

const allModifiers = ModCtrl | ModAlt | ModShift | ModSuper

// Has reports whether all bits in other are set in m.
func (m Modifier) Has(other Modifier) bool { return m&other == other }

func (m Modifier) String() string {
	if m == 0 {
		return "none"
	}
	var names []string
	for _, entry := range []struct {
		bit  Modifier
		name string
	}{
		{ModCtrl, "ctrl"},
		{ModAlt, "alt"},
		{ModShift, "shift"},
		{ModSuper, "super"},
	} {
		if m&entry.bit != 0 {
			names = append(names, entry.name)
		}
	}
	return strings.Join(names, "|")
}

// EventKind is a normalized key edge.
type EventKind uint8

const (
	KeyDown EventKind = iota
	KeyUp
	KeyRepeat
)

func (k EventKind) String() string {
	switch k {
	case KeyDown:
		return "down"
	case KeyUp:
		return "up"
	case KeyRepeat:
		return "repeat"
	default:
		return fmt.Sprintf("kind(%d)", uint8(k))
	}
}

// Origin identifies where a normalized event came from.
type Origin uint8

const (
	// Physical is a real user edge from a keyboard.
	Physical Origin = iota
	// Synthetic is an edge injected by another tool or the OS.
	Synthetic
	// OwnOutput is an edge injected by Ultrakey itself, identified by the
	// adapter's process-specific output tag.
	OwnOutput
)

// Event is a normalized input edge delivered to the engine.
type Event struct {
	Kind EventKind
	Key  Key

	// PhysicalMods is the physical modifier state at the moment of the edge,
	// excluding any modifiers Ultrakey synthesized. Adapters populate it from
	// OS state when available, otherwise from their own physical edge tracking.
	PhysicalMods Modifier

	// DeviceID identifies the source device when the OS exposes it.
	DeviceID string

	Origin Origin
}

// TapAction is what a Caps Lock tap emits on release.
type TapAction uint8

const (
	TapEscape TapAction = iota
	TapCapsLock
)

// ChordModifier binds a logical modifier to the output key emitted when
// Ultrakey synthesizes that modifier.
type ChordModifier struct {
	Mod Modifier
	Key Key
}

// Config is the immutable engine configuration.
type Config struct {
	// CapsKey is the key identity that arms the engine.
	CapsKey Key

	// Chord lists the modifiers Ultrakey adds, in the order their presses are
	// emitted. Releases are emitted in reverse order.
	Chord []ChordModifier

	TapAction TapAction

	// TapKey is emitted for TapEscape. It is unused for TapCapsLock, which
	// emits CapsKey instead.
	TapKey Key
}

// Op is the high-level action an adapter takes for one input edge.
type Op uint8

const (
	// Pass forwards the original input event untouched.
	Pass Op = iota
	// Consume drops the input event.
	Consume
	// Replace drops the input event and delivers Outputs in order instead.
	Replace
)

func (o Op) String() string {
	switch o {
	case Pass:
		return "pass"
	case Consume:
		return "consume"
	case Replace:
		return "replace"
	default:
		return fmt.Sprintf("op(%d)", uint8(o))
	}
}

// OutputEvent is one ordered output produced by a Replace decision.
type OutputEvent struct {
	Kind EventKind
	Key  Key

	// Forward marks the input event itself, forwarded unchanged so the adapter
	// keeps its native identity, scan codes, and flags. Key and Kind mirror the
	// input for trace readability.
	Forward bool

	// Modifier is the logical modifier role when this output synthesizes a
	// chord modifier. It lets failure reconciliation avoid releasing a
	// modifier that is physically held.
	Modifier Modifier
}

// Decision is the engine's ordered response to one Event.
type Decision struct {
	Op      Op
	Outputs []OutputEvent

	// ownedBefore records which modifiers Ultrakey already held logically
	// before this decision. OutputFailed uses it to retry unapplied releases.
	ownedBefore Modifier
}

// State is the engine lifecycle state.
type State uint8

const (
	StateIdle State = iota
	StateArmed
	StateChorded
	StateSuspended
)

func (s State) String() string {
	switch s {
	case StateIdle:
		return "idle"
	case StateArmed:
		return "armed"
	case StateChorded:
		return "chorded"
	case StateSuspended:
		return "suspended"
	default:
		return fmt.Sprintf("state(%d)", uint8(s))
	}
}

var (
	// ErrInvalidConfig reports a rejected engine.Config.
	ErrInvalidConfig = errors.New("engine: invalid config")
	// ErrNotSuspended reports Resume called while not suspended.
	ErrNotSuspended = errors.New("engine: not suspended")
	// ErrNotNeutral reports Resume while any key or physical modifier is held.
	ErrNotNeutral = errors.New("engine: keyboard state is not neutral")
)
