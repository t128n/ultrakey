//go:build darwin && cgo

package darwin

/*
#include "bridge.h"
*/
import "C"

import (
	"fmt"

	"github.com/t128n/ultrakey/internal/engine"
)

// DebugDetails exposes internal adapter state for the developer debug menu
// and `ultrakey debug --json`.
func (a *adapter) DebugDetails() map[string]string {
	a.mu.Lock()
	defer a.mu.Unlock()
	details := map[string]string{
		"backend":              "darwin-cgeventtap-hid-remap-flags",
		"started":              fmt.Sprintf("%t", a.started),
		"closed":               fmt.Sprintf("%t", a.closed),
		"event_tap_created":    fmt.Sprintf("%t", a.tap != nil),
		"event_tap_active":     fmt.Sprintf("%t", a.tapEnabled),
		"restored":             fmt.Sprintf("%t", a.restored),
		"auto_resume":          fmt.Sprintf("%t", a.autoResume),
		"physical_modifiers":   a.physMods.String(),
		"hooks_installed":      fmt.Sprintf("%t", a.hooks.OnStatus != nil),
		"hid_mapping_active":   fmt.Sprintf("%t", a.mappingActive),
		"hid_created":          fmt.Sprintf("%t", a.hid != nil),
		"hid_devices":          fmt.Sprintf("%d", int(C.uk_hid_device_count(a.hid))),
		"hid_device_remaps":    fmt.Sprintf("%d", a.deviceRemaps),
		"caps_down":            fmt.Sprintf("%t", a.f19Down),
		"caps_presses":         fmt.Sprintf("%d", a.f19Presses),
		"caps_releases":        fmt.Sprintf("%d", a.f19Releases),
		"caps_repeats":         fmt.Sprintf("%d", a.f19Repeats),
		"caps_events_dropped":  fmt.Sprintf("%d", a.f19Dropped),
		"caps_toggle_failures": fmt.Sprintf("%d", a.capsToggleFailures),
		"tap_key_events":       fmt.Sprintf("%d", a.tapKeys),
	}
	details["chords_committed"] = fmt.Sprintf("%d", a.chordCommits)
	details["chord_keydowns"] = fmt.Sprintf("%d", a.chordKeyDowns)
	if a.hasLastChord {
		details["last_chord_key"] = fmt.Sprintf("%d", a.lastChordKey)
		details["last_chord_flags"] = fmt.Sprintf("0x%x", a.lastChordFlags)
	}
	if a.eng != nil {
		details["engine_state"] = a.eng.State().String()
		details["engine_owned"] = a.eng.Owned().String()
		details["engine_physical_modifiers"] = a.eng.PhysicalMods().String()
		details["engine_pressed_keys"] = fmt.Sprintf("%v", a.eng.PressedKeys())
		tapAction := "escape"
		if a.eng.TapAction() == engine.TapCapsLock {
			tapAction = "capslock"
		}
		details["engine_tap_action"] = tapAction
	}
	return details
}
