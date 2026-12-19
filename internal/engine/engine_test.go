package engine_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/t128n/ultrakey/internal/backend/fake"
	"github.com/t128n/ultrakey/internal/engine"
)

// Synthetic test key identities. Never real platform key codes.
const (
	kCaps  engine.Key = 0x101
	kEsc   engine.Key = 0x102
	kJ     engine.Key = 0x103
	kK     engine.Key = 0x104
	kL     engine.Key = 0x105
	kF18   engine.Key = 0x106
	kCtrl  engine.Key = 0x110
	kAlt   engine.Key = 0x111
	kShift engine.Key = 0x112
	kSuper engine.Key = 0x113
)

const (
	allChord = engine.ModCtrl | engine.ModAlt | engine.ModShift | engine.ModSuper
	chordOut = "I:Ctrl↓ I:Alt↓ I:Shift↓ I:Super↓"
	chordUp  = "I:Super↑ I:Shift↑ I:Alt↑ I:Ctrl↑"
)

func baseConfig() engine.Config {
	return engine.Config{
		CapsKey: kCaps,
		Chord: []engine.ChordModifier{
			{Mod: engine.ModCtrl, Key: kCtrl},
			{Mod: engine.ModAlt, Key: kAlt},
			{Mod: engine.ModShift, Key: kShift},
			{Mod: engine.ModSuper, Key: kSuper},
		},
		TapAction: engine.TapEscape,
		TapKey:    kEsc,
	}
}

func testNames() map[engine.Key]string {
	return map[engine.Key]string{
		kCaps:  "Caps",
		kEsc:   "Esc",
		kJ:     "J",
		kK:     "K",
		kL:     "L",
		kF18:   "F18",
		kCtrl:  "Ctrl",
		kAlt:   "Alt",
		kShift: "Shift",
		kSuper: "Super",
	}
}

func newHarness(t *testing.T, cfg engine.Config) *fake.Harness {
	t.Helper()
	h, err := fake.New(cfg, testNames())
	if err != nil {
		t.Fatalf("fake.New: %v", err)
	}
	return h
}

func assertTrace(t *testing.T, h *fake.Harness, parts ...string) {
	t.Helper()
	want := strings.Join(parts, " ")
	got := h.TraceString()
	if got != want {
		t.Fatalf("trace mismatch\n got: %s\nwant: %s", got, want)
	}
}

func assertState(t *testing.T, h *fake.Harness, want engine.State) {
	t.Helper()
	if got := h.State(); got != want {
		t.Fatalf("state = %s, want %s", got, want)
	}
}

func assertOwned(t *testing.T, h *fake.Harness, want engine.Modifier) {
	t.Helper()
	if got := h.Owned(); got != want {
		t.Fatalf("owned = %s, want %s", got, want)
	}
}

func assertErrIs(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Fatalf("error = %v, want %v", got, want)
	}
}

func TestTapActionEscapeWithLongHoldAndRepeats(t *testing.T) {
	h := newHarness(t, baseConfig())

	h.Input(engine.KeyDown, kCaps)
	assertState(t, h, engine.StateArmed)
	assertOwned(t, h, 0)
	assertTrace(t, h, "")

	// Long solo hold: repeats are consumed, no hold timer, no synthetic mods.
	for i := 0; i < 100; i++ {
		h.Input(engine.KeyRepeat, kCaps)
	}
	assertState(t, h, engine.StateArmed)
	assertTrace(t, h, "")

	h.Input(engine.KeyUp, kCaps)
	assertState(t, h, engine.StateIdle)
	assertOwned(t, h, 0)
	assertTrace(t, h, "I:Esc↓ I:Esc↑")

	// A second tap works and has no state left over.
	h.Input(engine.KeyDown, kCaps)
	h.Input(engine.KeyUp, kCaps)
	assertState(t, h, engine.StateIdle)
	assertTrace(t, h, "I:Esc↓ I:Esc↑ I:Esc↓ I:Esc↑")
}

func TestTapActionCapsLock(t *testing.T) {
	cfg := baseConfig()
	cfg.TapAction = engine.TapCapsLock
	cfg.TapKey = 0
	h := newHarness(t, cfg)

	h.Input(engine.KeyDown, kCaps)
	h.Input(engine.KeyRepeat, kCaps)
	assertState(t, h, engine.StateArmed)
	assertTrace(t, h, "")

	h.Input(engine.KeyUp, kCaps)
	assertState(t, h, engine.StateIdle)
	assertOwned(t, h, 0)
	assertTrace(t, h, "I:Caps↓ I:Caps↑")
}

func TestChordReleaseKeyFirst(t *testing.T) {
	h := newHarness(t, baseConfig())

	h.Input(engine.KeyDown, kCaps)
	assertState(t, h, engine.StateArmed)
	assertOwned(t, h, 0)
	assertTrace(t, h, "")

	h.Input(engine.KeyDown, kJ)
	assertState(t, h, engine.StateChorded)
	assertOwned(t, h, allChord)

	// Caps repeats while chorded are still consumed.
	h.Input(engine.KeyRepeat, kCaps)
	h.Input(engine.KeyRepeat, kCaps)
	h.Input(engine.KeyUp, kJ)
	assertState(t, h, engine.StateChorded)
	assertOwned(t, h, allChord)

	h.Input(engine.KeyUp, kCaps)
	assertState(t, h, engine.StateIdle)
	assertOwned(t, h, 0)

	// Modifiers are applied before the original key-down, key-up is passed
	// exactly once, and releases are emitted in reverse order.
	assertTrace(t, h, chordOut+" F:J↓ F:J↑ "+chordUp)
}

func TestChordReleaseCapsFirstFastRoll(t *testing.T) {
	h := newHarness(t, baseConfig())

	h.Input(engine.KeyDown, kCaps)
	h.Input(engine.KeyDown, kJ)
	assertState(t, h, engine.StateChorded)
	assertOwned(t, h, allChord)

	// Caps goes up while J is still held: only owned modifiers are released,
	// no tap is emitted, and J's later release is forwarded.
	h.Input(engine.KeyUp, kCaps)
	assertState(t, h, engine.StateIdle)
	assertOwned(t, h, 0)

	h.Input(engine.KeyUp, kJ)
	assertState(t, h, engine.StateIdle)
	assertState(t, h, engine.StateIdle)

	assertTrace(t, h, chordOut+" F:J↓ "+chordUp+" F:J↑")
}

func TestTwoSuccessiveShortcutsInOneHold(t *testing.T) {
	h := newHarness(t, baseConfig())

	h.Input(engine.KeyDown, kCaps)
	h.Input(engine.KeyDown, kJ)
	assertOwned(t, h, allChord)
	h.Input(engine.KeyRepeat, kJ)
	h.Input(engine.KeyUp, kJ)
	assertState(t, h, engine.StateChorded)
	assertOwned(t, h, allChord)

	h.Input(engine.KeyDown, kK)
	h.Input(engine.KeyRepeat, kK)
	h.Input(engine.KeyUp, kK)
	assertState(t, h, engine.StateChorded)
	assertOwned(t, h, allChord)

	h.Input(engine.KeyUp, kCaps)
	assertState(t, h, engine.StateIdle)
	assertOwned(t, h, 0)

	assertTrace(t, h, chordOut+" F:J↓ F:J↻ F:J↑ F:K↓ F:K↻ F:K↑ "+chordUp)
}

func TestPreHeldKeyRepeatDoesNotStartChord(t *testing.T) {
	h := newHarness(t, baseConfig())

	h.Input(engine.KeyDown, kK) // held before Caps
	h.Input(engine.KeyDown, kCaps)
	assertState(t, h, engine.StateArmed)
	h.Input(engine.KeyRepeat, kK) // pre-held repeat must not commit
	h.Input(engine.KeyRepeat, kK)
	assertState(t, h, engine.StateArmed)
	assertOwned(t, h, 0)

	h.Input(engine.KeyUp, kCaps)
	assertState(t, h, engine.StateIdle)
	h.Input(engine.KeyUp, kK)

	assertTrace(t, h, "F:K↓ F:K↻ F:K↻ I:Esc↓ I:Esc↑ F:K↑")
}

func TestPreHeldKeyPassesWhileChorded(t *testing.T) {
	h := newHarness(t, baseConfig())

	h.Input(engine.KeyDown, kK)
	h.Input(engine.KeyDown, kCaps)
	h.Input(engine.KeyRepeat, kK)
	assertState(t, h, engine.StateArmed)

	// A fresh key commits the chord while the pre-held key is still down.
	h.Input(engine.KeyDown, kL)
	assertState(t, h, engine.StateChorded)
	assertOwned(t, h, allChord)

	h.Input(engine.KeyRepeat, kK)
	h.Input(engine.KeyUp, kK)
	h.Input(engine.KeyUp, kCaps)
	assertState(t, h, engine.StateIdle)
	h.Input(engine.KeyUp, kL)

	assertTrace(t, h,
		"F:K↓ F:K↻",
		chordOut, "F:L↓ F:K↻ F:K↑", chordUp, "F:L↑",
	)
}

func TestPhysicalModifierReleasedWhileChordedBecomesOwned(t *testing.T) {
	h := newHarness(t, baseConfig())

	h.ModDown(engine.ModCtrl)
	assertTrace(t, h, "F:Ctrl↓")

	h.Input(engine.KeyDown, kCaps)
	h.Input(engine.KeyDown, kJ)
	// Ctrl was physically held at commit, so it is not synthesized.
	assertOwned(t, h, engine.ModAlt|engine.ModShift|engine.ModSuper)
	h.Input(engine.KeyUp, kJ)

	// Releasing physical Ctrl must not release Ctrl at the destination.
	h.ModUp(engine.ModCtrl)
	assertOwned(t, h, allChord)
	assertState(t, h, engine.StateChorded)

	h.Input(engine.KeyUp, kCaps)
	assertOwned(t, h, 0)
	assertState(t, h, engine.StateIdle)

	assertTrace(t, h,
		"F:Ctrl↓",
		"I:Alt↓ I:Shift↓ I:Super↓ F:J↓ F:J↑",
		"I:Super↑ I:Shift↑ I:Alt↑ I:Ctrl↑",
	)
}

func TestPhysicalModifierOverlapNeverCancelsHeldModifier(t *testing.T) {
	h := newHarness(t, baseConfig())

	// Shift is physically held at commit: no synthetic Shift down.
	h.ModDown(engine.ModShift)
	h.Input(engine.KeyDown, kCaps)
	h.Input(engine.KeyDown, kJ)
	assertOwned(t, h, engine.ModCtrl|engine.ModAlt|engine.ModSuper)
	h.Input(engine.KeyUp, kJ)

	// Releasing physical Shift while chorded is swallowed and Shift becomes
	// owned; a physical Ctrl press is swallowed because Ctrl is owned.
	h.ModUp(engine.ModShift)
	assertOwned(t, h, allChord)
	h.ModDown(engine.ModCtrl)
	assertOwned(t, h, allChord)

	// Caps goes up while physical Ctrl is still held: do not cancel Ctrl.
	h.Input(engine.KeyUp, kCaps)
	assertOwned(t, h, 0)
	assertState(t, h, engine.StateIdle)

	// The later physical Ctrl release passes through in idle.
	h.ModUp(engine.ModCtrl)

	assertTrace(t, h,
		"F:Shift↓",
		"I:Ctrl↓ I:Alt↓ I:Super↓ F:J↓ F:J↑",
		"I:Super↑ I:Shift↑ I:Alt↑ F:Ctrl↑",
	)
}

func TestSyntheticEventBypass(t *testing.T) {
	h := newHarness(t, baseConfig())

	// Both foreign synthetic events and our own tagged output pass unchanged
	// without arming.
	h.Synthetic(engine.KeyDown, kCaps, engine.Synthetic)
	h.Synthetic(engine.KeyDown, kCaps, engine.OwnOutput)
	h.Synthetic(engine.KeyUp, kCaps, engine.OwnOutput)
	assertState(t, h, engine.StateIdle)
	assertOwned(t, h, 0)

	h.Input(engine.KeyDown, kCaps)
	assertState(t, h, engine.StateArmed)
	h.Synthetic(engine.KeyDown, kJ, engine.OwnOutput)
	h.Synthetic(engine.KeyDown, kCtrl, engine.Synthetic)
	assertState(t, h, engine.StateArmed)
	assertOwned(t, h, 0)

	h.Input(engine.KeyUp, kCaps)
	assertState(t, h, engine.StateIdle)

	assertTrace(t, h,
		"S:Caps↓ S:Caps↓ S:Caps↑ S:J↓ S:Ctrl↓ I:Esc↓ I:Esc↑",
	)
}

func TestPartialCommitOutputFailure(t *testing.T) {
	h := newHarness(t, baseConfig())
	h.FailNextReplaceAt(2) // Shift down fails after Ctrl and Alt applied

	h.Input(engine.KeyDown, kCaps)
	h.Input(engine.KeyDown, kJ)

	assertState(t, h, engine.StateSuspended)
	assertOwned(t, h, 0)
	assertTrace(t, h, "I:Ctrl↓ I:Alt↓ fail:Shift↓ I:Alt↑ I:Ctrl↑")

	// Physical keys are still held, so resume must refuse until neutral.
	assertErrIs(t, h.Resume(), engine.ErrNotNeutral)
	h.Input(engine.KeyUp, kJ)
	assertErrIs(t, h.Resume(), engine.ErrNotNeutral)
	h.Input(engine.KeyUp, kCaps)
	if err := h.Resume(); err != nil {
		t.Fatalf("Resume after neutral: %v", err)
	}
	assertState(t, h, engine.StateIdle)

	// Remapping works again from the neutral state.
	h.Input(engine.KeyDown, kCaps)
	h.Input(engine.KeyUp, kCaps)
	assertState(t, h, engine.StateIdle)

	assertTrace(t, h,
		"I:Ctrl↓ I:Alt↓ fail:Shift↓ I:Alt↑ I:Ctrl↑ F:J↑ F:Caps↑ I:Esc↓ I:Esc↑",
	)
}

func TestPartialCommitFailureOnFirstOutput(t *testing.T) {
	h := newHarness(t, baseConfig())
	h.FailNextReplaceAt(0)

	h.Input(engine.KeyDown, kCaps)
	h.Input(engine.KeyDown, kJ)

	assertState(t, h, engine.StateSuspended)
	assertOwned(t, h, 0)
	assertTrace(t, h, "fail:Ctrl↓")
}

func TestPartialReleaseOutputFailure(t *testing.T) {
	h := newHarness(t, baseConfig())

	h.Input(engine.KeyDown, kCaps)
	h.Input(engine.KeyDown, kJ)
	h.Input(engine.KeyUp, kJ)

	h.FailNextReplaceAt(2) // Alt up fails after Super up and Shift up
	h.Input(engine.KeyUp, kCaps)

	assertState(t, h, engine.StateSuspended)
	assertOwned(t, h, 0)
	// Super and Shift were released, then Alt and Ctrl still need releases.
	assertTrace(t, h,
		chordOut, "F:J↓ F:J↑ I:Super↑ I:Shift↑ fail:Alt↑ I:Alt↑ I:Ctrl↑",
	)

	// Caps and J are already released, so neutral resume is possible.
	if err := h.Resume(); err != nil {
		t.Fatalf("Resume after neutral: %v", err)
	}
	assertState(t, h, engine.StateIdle)
}

func TestPartialTapOutputFailureReleasesTapDown(t *testing.T) {
	h := newHarness(t, baseConfig())

	h.Input(engine.KeyDown, kCaps)
	h.FailNextReplaceAt(1) // Esc up fails after Esc down applied
	h.Input(engine.KeyUp, kCaps)

	assertState(t, h, engine.StateSuspended)
	assertOwned(t, h, 0)
	assertTrace(t, h, "I:Esc↓ fail:Esc↑ I:Esc↑")

	if err := h.Resume(); err != nil {
		t.Fatalf("Resume after neutral: %v", err)
	}
	assertState(t, h, engine.StateIdle)
}

func TestResetWhileArmedDropsTapAndRequiresNeutral(t *testing.T) {
	h := newHarness(t, baseConfig())

	h.Input(engine.KeyDown, kCaps)
	assertState(t, h, engine.StateArmed)

	h.Reset()
	assertState(t, h, engine.StateSuspended)
	assertOwned(t, h, 0)
	assertTrace(t, h, "")

	// Caps is still held across the reset.
	assertErrIs(t, h.Resume(), engine.ErrNotNeutral)

	// Releasing Caps while suspended restores ordinary pass-through and emits
	// no deferred tap.
	h.Input(engine.KeyUp, kCaps)
	assertTrace(t, h, "F:Caps↑")

	if err := h.Resume(); err != nil {
		t.Fatalf("Resume after neutral: %v", err)
	}
	assertState(t, h, engine.StateIdle)

	// A fresh tap still works and there was no tap for the reset gesture.
	h.Input(engine.KeyDown, kCaps)
	h.Input(engine.KeyUp, kCaps)
	assertTrace(t, h, "F:Caps↑ I:Esc↓ I:Esc↑")
}

func TestResetWhileChordedReleasesOwnedModifiersAndRequiresNeutral(t *testing.T) {
	h := newHarness(t, baseConfig())

	h.Input(engine.KeyDown, kCaps)
	h.Input(engine.KeyDown, kJ)
	assertState(t, h, engine.StateChorded)

	h.Reset()
	assertState(t, h, engine.StateSuspended)
	assertOwned(t, h, 0)

	assertErrIs(t, h.Resume(), engine.ErrNotNeutral)

	// Caps releases first; J is still held across the reset.
	h.Input(engine.KeyUp, kCaps)
	assertErrIs(t, h.Resume(), engine.ErrNotNeutral)

	// A repeat of the held key while suspended must be forwarded and must not
	// start a chord or be reinterpreted.
	h.Input(engine.KeyRepeat, kJ)
	assertState(t, h, engine.StateSuspended)
	assertErrIs(t, h.Resume(), engine.ErrNotNeutral)

	h.Input(engine.KeyUp, kJ)
	if err := h.Resume(); err != nil {
		t.Fatalf("Resume after neutral: %v", err)
	}
	assertState(t, h, engine.StateIdle)

	// Remapping works normally after resuming from neutral.
	h.Input(engine.KeyDown, kCaps)
	h.Input(engine.KeyDown, kK)
	h.Input(engine.KeyUp, kK)
	h.Input(engine.KeyUp, kCaps)
	assertState(t, h, engine.StateIdle)

	assertTrace(t, h,
		chordOut, "F:J↓", chordUp,
		"F:Caps↑ F:J↻ F:J↑",
		chordOut, "F:K↓ F:K↑", chordUp,
	)
}

func TestResetWhileChordedDoesNotCancelPhysicalModifier(t *testing.T) {
	h := newHarness(t, baseConfig())

	h.ModDown(engine.ModCtrl)
	h.Input(engine.KeyDown, kCaps)
	h.Input(engine.KeyDown, kJ)

	// Ctrl was physical at commit (not owned), then released and re-pressed
	// while chorded: it is now both owned and physically held.
	h.ModUp(engine.ModCtrl)
	h.ModDown(engine.ModCtrl)
	assertOwned(t, h, allChord)

	h.Reset()
	assertState(t, h, engine.StateSuspended)
	assertOwned(t, h, 0)

	// The physical Ctrl release after reset is passed, not cancelled.
	h.ModUp(engine.ModCtrl)
	h.Input(engine.KeyUp, kCaps)
	h.Input(engine.KeyUp, kJ)
	if err := h.Resume(); err != nil {
		t.Fatalf("Resume after neutral: %v", err)
	}

	assertTrace(t, h,
		"F:Ctrl↓",
		"I:Alt↓ I:Shift↓ I:Super↓ F:J↓",
		"I:Super↑ I:Shift↑ I:Alt↑",
		"F:Ctrl↑ F:Caps↑ F:J↑",
	)
}

func TestDeviceLostDuringChordResets(t *testing.T) {
	h := newHarness(t, baseConfig())

	h.Input(engine.KeyDown, kCaps)
	h.Input(engine.KeyDown, kJ)
	assertState(t, h, engine.StateChorded)

	// The fake device is the only keyboard; losing it resets and suspends.
	h.DeviceLost("fake-keyboard")
	assertState(t, h, engine.StateSuspended)
	assertOwned(t, h, 0)
	assertTrace(t, h, strings.Join([]string{chordOut, "F:J↓", chordUp}, " "))
}

func TestConfigValidation(t *testing.T) {
	valid := func() engine.Config { return baseConfig() }

	cases := []struct {
		name   string
		mutate func(*engine.Config)
		wantOK bool
	}{
		{"base", func(c *engine.Config) {}, true},
		{"caps lock tap without tap key", func(c *engine.Config) {
			c.TapAction = engine.TapCapsLock
			c.TapKey = 0
		}, true},
		{"missing caps key", func(c *engine.Config) { c.CapsKey = 0 }, false},
		{"empty chord", func(c *engine.Config) { c.Chord = nil }, false},
		{"zero modifier", func(c *engine.Config) { c.Chord[0].Mod = 0 }, false},
		{"unknown modifier bit", func(c *engine.Config) { c.Chord[0].Mod = engine.Modifier(1 << 7) }, false},
		{"multiple modifiers in one entry", func(c *engine.Config) {
			c.Chord[0].Mod = engine.ModCtrl | engine.ModAlt
		}, false},
		{"duplicate modifier", func(c *engine.Config) { c.Chord[1].Mod = engine.ModCtrl }, false},
		{"duplicate chord key", func(c *engine.Config) { c.Chord[1].Key = kCtrl }, false},
		{"chord key equals caps", func(c *engine.Config) { c.Chord[0].Key = kCaps }, false},
		{"zero chord key", func(c *engine.Config) { c.Chord[0].Key = 0 }, false},
		{"escape tap missing tap key", func(c *engine.Config) { c.TapKey = 0 }, false},
		{"tap key equals chord key", func(c *engine.Config) { c.TapKey = kCtrl }, false},
		{"tap key equals caps", func(c *engine.Config) { c.TapKey = kCaps }, false},
		{"unknown tap action", func(c *engine.Config) { c.TapAction = engine.TapAction(99) }, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := valid()
			tc.mutate(&cfg)
			_, err := engine.New(cfg)
			if tc.wantOK && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !tc.wantOK && !errors.Is(err, engine.ErrInvalidConfig) {
				t.Fatalf("error = %v, want ErrInvalidConfig", err)
			}
		})
	}
}

func TestTraceHasNoDuplicateOrStrayEvents(t *testing.T) {
	// Guard the trace helper itself: entries must be deterministic and copies.
	h := newHarness(t, baseConfig())
	h.Input(engine.KeyDown, kCaps)
	h.Input(engine.KeyUp, kCaps)

	first := h.Trace()
	first[0] = "mutated"
	second := h.Trace()
	if !slices.Equal(second, []string{"I:Esc↓", "I:Esc↑"}) {
		t.Fatalf("Trace returned mutable or wrong data: %v", second)
	}
}
