package windows

import "github.com/t128n/ultrakey/internal/engine"

// Virtual-key identities used by the Windows adapter.
const (
	vkCapital  = 0x14
	vkEscape   = 0x1B
	vkLShift   = 0xA0
	vkRShift   = 0xA1
	vkLControl = 0xA2
	vkRControl = 0xA3
	vkLMenu    = 0xA4
	vkRMenu    = 0xA5
	vkLWin     = 0x5B
	vkRWin     = 0x5C
)

const (
	deviceID    = "windows-lowlevel-hook"
	deviceLabel = "Windows keyboard"
)

// Low-level keyboard hook flags that mark injected input.
const (
	llkhfInjected        = 0x00000010
	llkhfLowerILInjected = 0x00000002
	llkhfInjectedMask    = llkhfInjected | llkhfLowerILInjected
)

// modifierForKey maps the left and right physical modifier virtual keys to
// engine modifier bits. Generic VK_SHIFT/VK_CONTROL/VK_MENU are deliberately
// omitted: physical low-level hook edges report the left/right-specific codes,
// and mapping both forms would double-count one key press.
func modifierForKey(vk uint32) engine.Modifier {
	switch vk {
	case vkLShift, vkRShift:
		return engine.ModShift
	case vkLControl, vkRControl:
		return engine.ModCtrl
	case vkLMenu, vkRMenu:
		return engine.ModAlt
	case vkLWin, vkRWin:
		return engine.ModSuper
	default:
		return 0
	}
}

// makeOutputTag builds a process-specific non-zero dwExtraInfo marker. The odd
// multiplier keeps different process IDs distinct for both 32-bit and 64-bit
// uintptr widths.
func makeOutputTag(pid uint32) uintptr {
	tag := uintptr(pid)*0x9E3779B1 + 0x554B4B55
	if tag == 0 {
		tag = 1
	}
	return tag
}

// classifyEvent identifies where a low-level keyboard edge came from. Our own
// tagged injection is recognized before the generic injected flag so Ultrakey
// output is never confused with input injected by other tools.
func classifyEvent(flags uint32, extraInfo, outputTag uintptr) engine.Origin {
	if extraInfo == outputTag {
		return engine.OwnOutput
	}
	if flags&llkhfInjectedMask != 0 {
		return engine.Synthetic
	}
	return engine.Physical
}

// physicalTracker derives physical modifier state and press/repeat/release
// edges from physical low-level hook events only. It tracks held keys by
// virtual-key identity so left and right modifiers can be held independently
// and auto-repeat downs never increment a count twice.
type physicalTracker struct {
	held map[engine.Key]bool
	mods map[engine.Key]engine.Modifier
	phys engine.Modifier
}

func newPhysicalTracker() physicalTracker {
	return physicalTracker{
		held: make(map[engine.Key]bool),
		mods: make(map[engine.Key]engine.Modifier),
	}
}

// apply records one physical key edge and returns the normalized edge kind and
// the physical modifier state at that edge. Presses add a held key before the
// state is reported; releases remove it before the state is reported.
func (t *physicalTracker) apply(vk uint32, down bool) (engine.EventKind, engine.Modifier) {
	if t.held == nil {
		t.held = make(map[engine.Key]bool)
	}
	if t.mods == nil {
		t.mods = make(map[engine.Key]engine.Modifier)
	}
	key := engine.Key(vk)
	if down {
		if t.held[key] {
			return engine.KeyRepeat, t.phys
		}
		t.held[key] = true
		if mod := modifierForKey(vk); mod != 0 {
			t.mods[key] = mod
			t.phys |= mod
		}
		return engine.KeyDown, t.phys
	}

	delete(t.held, key)
	if _, ok := t.mods[key]; ok {
		delete(t.mods, key)
		t.recomputeMods()
	}
	return engine.KeyUp, t.phys
}

func (t *physicalTracker) recomputeMods() {
	var phys engine.Modifier
	for _, mod := range t.mods {
		phys |= mod
	}
	t.phys = phys
}

// physicalMods returns the currently held physical modifier bits.
func (t *physicalTracker) physicalMods() engine.Modifier { return t.phys }
