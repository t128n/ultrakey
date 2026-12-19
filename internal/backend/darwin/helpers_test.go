package darwin

import (
	"testing"

	"github.com/t128n/ultrakey/internal/engine"
)

func TestKeycodeMappingAndEngineConfig(t *testing.T) {
	if keyCapsLock != 57 || keyF19 != 80 || keyEscape != 53 ||
		keyControl != 59 || keyOption != 58 || keyShift != 56 || keyCommand != 55 {
		t.Fatalf("unexpected keycodes: caps=%d f19=%d esc=%d ctrl=%d alt=%d shift=%d cmd=%d",
			keyCapsLock, keyF19, keyEscape, keyControl, keyOption, keyShift, keyCommand)
	}

	cfg := engineConfig(engine.TapEscape)
	if cfg.CapsKey != keyCapsLock || cfg.TapKey != keyEscape || cfg.TapAction != engine.TapEscape {
		t.Fatalf("unexpected engine config identity: %+v", cfg)
	}
	wantChord := []engine.ChordModifier{
		{Mod: engine.ModCtrl, Key: keyControl},
		{Mod: engine.ModAlt, Key: keyOption},
		{Mod: engine.ModShift, Key: keyShift},
		{Mod: engine.ModSuper, Key: keyCommand},
	}
	if len(cfg.Chord) != len(wantChord) {
		t.Fatalf("chord length = %d, want %d", len(cfg.Chord), len(wantChord))
	}
	for i := range wantChord {
		if cfg.Chord[i] != wantChord[i] {
			t.Fatalf("chord[%d] = %+v, want %+v", i, cfg.Chord[i], wantChord[i])
		}
	}
	if _, err := engine.New(cfg); err != nil {
		t.Fatalf("engine.New(TapEscape): %v", err)
	}
	if _, err := engine.New(engineConfig(engine.TapCapsLock)); err != nil {
		t.Fatalf("engine.New(TapCapsLock): %v", err)
	}

	roles := []struct {
		key  engine.Key
		role engine.Modifier
		ok   bool
	}{
		{keyRightCommand, engine.ModSuper, true},
		{keyCommand, engine.ModSuper, true},
		{keyRightShift, engine.ModShift, true},
		{keyShift, engine.ModShift, true},
		{keyRightOption, engine.ModAlt, true},
		{keyOption, engine.ModAlt, true},
		{keyRightControl, engine.ModCtrl, true},
		{keyControl, engine.ModCtrl, true},
		{keyCapsLock, 0, false},
		{keyEscape, 0, false},
		{63, 0, false}, // kVK_Function
		{0, 0, false},
	}
	for _, tc := range roles {
		role, ok := modifierKeyRole(tc.key)
		if ok != tc.ok || role != tc.role {
			t.Errorf("modifierKeyRole(%d) = (%v, %v), want (%v, %v)", tc.key, role, ok, tc.role, tc.ok)
		}
	}
}

func TestMapCGFlags(t *testing.T) {
	cases := []struct {
		name  string
		flags uint64
		want  engine.Modifier
	}{
		{"none", 0, 0},
		{"control", cgFlagMaskControl, engine.ModCtrl},
		{"alternate", cgFlagMaskAlternate, engine.ModAlt},
		{"shift", cgFlagMaskShift, engine.ModShift},
		{"command", cgFlagMaskCommand, engine.ModSuper},
		{"all", cgChordFlags, engine.ModCtrl | engine.ModAlt | engine.ModShift | engine.ModSuper},
		{"unrelated", cgFlagMaskAlphaShift | 0x00800000 | 0x00200000 | 0x00400000, 0},
		{"mixed", cgFlagMaskAlphaShift | cgFlagMaskShift | cgFlagMaskCommand, engine.ModShift | engine.ModSuper},
	}
	for _, tc := range cases {
		if got := mapCGFlags(tc.flags); got != tc.want {
			t.Errorf("%s: mapCGFlags(%#x) = %s, want %s", tc.name, tc.flags, got, tc.want)
		}
	}

	if want := cgFlagMaskControl | cgFlagMaskAlternate | cgFlagMaskShift | cgFlagMaskCommand; cgChordFlags != want {
		t.Fatalf("cgChordFlags = %#x, want %#x", cgChordFlags, want)
	}
	for _, tc := range []struct {
		role engine.Modifier
		want uint64
	}{
		{engine.ModCtrl, cgFlagMaskControl},
		{engine.ModAlt, cgFlagMaskAlternate},
		{engine.ModShift, cgFlagMaskShift},
		{engine.ModSuper, cgFlagMaskCommand},
		{0, 0},
		{engine.ModCtrl | engine.ModAlt, 0},
	} {
		if got := roleFlag(tc.role); got != tc.want {
			t.Errorf("roleFlag(%s) = %#x, want %#x", tc.role, got, tc.want)
		}
	}
}

func TestChordFlagsForState(t *testing.T) {
	base := cgFlagMaskAlphaShift | cgFlagMaskShift | cgFlagMaskSecondaryFn | 0x20000000
	for _, state := range []engine.State{engine.StateIdle, engine.StateArmed, engine.StateSuspended} {
		flags, changed := chordFlagsForState(state, base)
		if flags != base || changed {
			t.Errorf("state %s: flags=%#x changed=%v, want unchanged", state, flags, changed)
		}
	}

	flags, changed := chordFlagsForState(engine.StateChorded, base)
	want := cgChordFlags
	if flags != want || !changed {
		t.Errorf("chorded: flags=%#x changed=%v, want %#x changed=true", flags, changed, want)
	}

	// Non-stripped bits (for example NumericPad) are preserved while chorded.
	withNumeric := cgFlagMaskNumericPad | cgFlagMaskAlphaShift
	flags, changed = chordFlagsForState(engine.StateChorded, withNumeric)
	want = cgFlagMaskNumericPad | cgChordFlags
	if flags != want || !changed {
		t.Errorf("chorded numeric pad: flags=%#x changed=%v, want %#x changed=true", flags, changed, want)
	}

	already := cgChordFlags
	flags, changed = chordFlagsForState(engine.StateChorded, already)
	if flags != already || changed {
		t.Errorf("chorded already set: flags=%#x changed=%v, want %#x changed=false", flags, changed, already)
	}
}

func TestOutputTagPacking(t *testing.T) {
	const pid = 1234
	tag := outputTag(pid)
	want := int64(outputTagMagic ^ uint64(pid))
	if tag != want {
		t.Fatalf("outputTag(%d) = %#x, want %#x", pid, uint64(tag), uint64(want))
	}
	if tag < 0 {
		t.Fatalf("outputTag(%d) has sign bit set: %#x", pid, uint64(tag))
	}
	if got := uint64(tag) >> 32; got != 0x554C4B59 {
		t.Fatalf("tag high bits = %#x, want magic 0x554C4B59", got)
	}
	if outputTag(0) == 0 {
		t.Fatalf("outputTag(0) must not be the untagged value 0")
	}

	seen := make(map[int64]int)
	for _, p := range []int{0, 1, 2, 100, 999, 65534, 1 << 20, 1<<31 - 1} {
		got := outputTag(p)
		if prev, dup := seen[got]; dup {
			t.Fatalf("outputTag collision between pids %d and %d: %#x", prev, p, uint64(got))
		}
		seen[got] = p
	}
	if outputTag(1234) == outputTag(1235) {
		t.Fatalf("adjacent pids produced the same tag")
	}
}

func TestRawEventClassification(t *testing.T) {
	tag := outputTag(42)
	raw := rawEvent{userData: tag, sourceState: cgEventSourceStateHIDSystem}
	if !raw.isOwnOutput(tag) {
		t.Fatalf("own tag not recognized")
	}
	if raw.isOwnOutput(outputTag(43)) || raw.isOwnOutput(0) {
		t.Fatalf("foreign or zero tag recognized as own output")
	}
	if raw.isForeignSynthetic() {
		t.Fatalf("HID-source event classified as foreign synthetic")
	}
	for _, state := range []int32{0, -1, 2} {
		raw := rawEvent{sourceState: state}
		if !raw.isForeignSynthetic() {
			t.Errorf("sourceState %d not classified as foreign synthetic", state)
		}
	}
}

func TestClassifyOutput(t *testing.T) {
	for _, tc := range []struct {
		name string
		out  engine.OutputEvent
		want outputClass
	}{
		{"forward", engine.OutputEvent{Kind: engine.KeyDown, Key: 38, Forward: true}, outputForwardOriginal},
		{"forward with modifier marker", engine.OutputEvent{Kind: engine.KeyDown, Key: keyShift, Forward: true, Modifier: engine.ModShift}, outputForwardOriginal},
		{"chord ctrl down", engine.OutputEvent{Kind: engine.KeyDown, Key: keyControl, Modifier: engine.ModCtrl}, outputIgnoreModifier},
		{"chord alt down", engine.OutputEvent{Kind: engine.KeyDown, Key: keyOption, Modifier: engine.ModAlt}, outputIgnoreModifier},
		{"chord shift down", engine.OutputEvent{Kind: engine.KeyDown, Key: keyShift, Modifier: engine.ModShift}, outputIgnoreModifier},
		{"chord super down", engine.OutputEvent{Kind: engine.KeyDown, Key: keyCommand, Modifier: engine.ModSuper}, outputIgnoreModifier},
		{"chord super up", engine.OutputEvent{Kind: engine.KeyUp, Key: keyCommand, Modifier: engine.ModSuper}, outputIgnoreModifier},
		{"escape down", engine.OutputEvent{Kind: engine.KeyDown, Key: keyEscape}, outputPostKey},
		{"escape up", engine.OutputEvent{Kind: engine.KeyUp, Key: keyEscape}, outputPostKey},
		{"caps down", engine.OutputEvent{Kind: engine.KeyDown, Key: keyCapsLock}, outputPostKey},
		{"caps up", engine.OutputEvent{Kind: engine.KeyUp, Key: keyCapsLock}, outputPostKey},
	} {
		if got := classifyOutput(tc.out); got != tc.want {
			t.Errorf("%s: classifyOutput = %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestNormalizerIgnoresCapsAndHIDTrigger(t *testing.T) {
	n := newEventNormalizer()
	const dev = "test-device"

	for _, key := range []engine.Key{keyCapsLock, keyF19} {
		for _, evType := range []uint32{cgEventKeyDown, cgEventKeyUp, cgEventFlagsChanged} {
			if ev, ok := n.normalize(evType, uint16(key), cgFlagMaskAlphaShift, false, dev); ok {
				t.Fatalf("normalize(type=%d, key=%d) = %+v, want ignored", evType, key, ev)
			}
		}
	}
}

func TestCapsTriggerEdgeMapping(t *testing.T) {
	if keyF19 != 80 || keyF19 == keyCapsLock || keyF19 == keyEscape {
		t.Fatalf("unexpected F19 keycode %d", keyF19)
	}
	cases := []struct {
		name       string
		evType     uint32
		autorepeat bool
		wantKind   engine.EventKind
		wantOK     bool
	}{
		{"down", cgEventKeyDown, false, engine.KeyDown, true},
		{"repeat", cgEventKeyDown, true, engine.KeyRepeat, true},
		{"up", cgEventKeyUp, false, engine.KeyUp, true},
		{"repeat flag on up ignored", cgEventKeyUp, true, engine.KeyUp, true},
		{"flagsChanged", cgEventFlagsChanged, false, 0, false},
		{"unknown", 99, false, 0, false},
	}
	for _, tc := range cases {
		got, ok := capsEdgeKind(tc.evType, tc.autorepeat)
		if ok != tc.wantOK || got != tc.wantKind {
			t.Errorf("%s: capsEdgeKind = (%v, %v), want (%v, %v)",
				tc.name, got, ok, tc.wantKind, tc.wantOK)
		}
	}
}

func TestNormalizerModifierFlagsChanged(t *testing.T) {
	cases := []struct {
		key  engine.Key
		role engine.Modifier
	}{
		{keyRightCommand, engine.ModSuper},
		{keyCommand, engine.ModSuper},
		{keyRightShift, engine.ModShift},
		{keyShift, engine.ModShift},
		{keyRightOption, engine.ModAlt},
		{keyOption, engine.ModAlt},
		{keyRightControl, engine.ModCtrl},
		{keyControl, engine.ModCtrl},
	}
	for _, tc := range cases {
		n := newEventNormalizer()
		ev, ok := n.normalize(cgEventFlagsChanged, uint16(tc.key), roleFlag(tc.role), false, "dev")
		if !ok || ev.Kind != engine.KeyDown || ev.Key != tc.key || ev.PhysicalMods != tc.role {
			t.Errorf("key %d press = %+v ok=%v, want KeyDown mods %s", tc.key, ev, ok, tc.role)
		}
		if ev.Origin != engine.Physical {
			t.Errorf("key %d Origin = %d, want Physical", tc.key, ev.Origin)
		}
		ev, ok = n.normalize(cgEventFlagsChanged, uint16(tc.key), 0, false, "dev")
		if !ok || ev.Kind != engine.KeyUp || ev.Key != tc.key || ev.PhysicalMods != 0 {
			t.Errorf("key %d release = %+v ok=%v, want KeyUp mods none", tc.key, ev, ok)
		}
	}

	// A release for a key never observed pressed yields KeyUp, not a phantom
	// KeyDown.
	n := newEventNormalizer()
	ev, ok := n.normalize(cgEventFlagsChanged, uint16(keyShift), 0, false, "dev")
	if !ok || ev.Kind != engine.KeyUp || ev.PhysicalMods != 0 {
		t.Fatalf("untracked release = %+v ok=%v, want KeyUp", ev, ok)
	}

	// Non-chord flagsChanged keys such as Fn are ignored.
	ev, ok = n.normalize(cgEventFlagsChanged, 63, 0x00800000, false, "dev")
	if ok {
		t.Fatalf("Fn flagsChanged unexpectedly handled: %+v", ev)
	}
}

func TestNormalizerModifierOverlap(t *testing.T) {
	n := newEventNormalizer()
	const dev = "test-device"

	ev, ok := n.normalize(cgEventFlagsChanged, uint16(keyShift), cgFlagMaskShift, false, dev)
	if !ok || ev.Kind != engine.KeyDown || ev.PhysicalMods != engine.ModShift {
		t.Fatalf("left shift press = %+v ok=%v", ev, ok)
	}
	ev, ok = n.normalize(cgEventFlagsChanged, uint16(keyRightShift), cgFlagMaskShift, false, dev)
	if !ok || ev.Kind != engine.KeyDown || ev.PhysicalMods != engine.ModShift {
		t.Fatalf("right shift press = %+v ok=%v", ev, ok)
	}
	// Releasing left shift while right shift remains held must produce a
	// single KeyUp with Shift still physical.
	ev, ok = n.normalize(cgEventFlagsChanged, uint16(keyShift), cgFlagMaskShift, false, dev)
	if !ok || ev.Kind != engine.KeyUp || ev.Key != keyShift || ev.PhysicalMods != engine.ModShift {
		t.Fatalf("left shift release = %+v ok=%v, want KeyUp with shift held", ev, ok)
	}
	// Crossing roles: press control while shift is still held.
	ev, ok = n.normalize(cgEventFlagsChanged, uint16(keyControl), cgFlagMaskShift|cgFlagMaskControl, false, dev)
	if !ok || ev.Kind != engine.KeyDown || ev.PhysicalMods != (engine.ModShift|engine.ModCtrl) {
		t.Fatalf("control press = %+v ok=%v", ev, ok)
	}
	ev, ok = n.normalize(cgEventFlagsChanged, uint16(keyRightShift), cgFlagMaskControl, false, dev)
	if !ok || ev.Kind != engine.KeyUp || ev.PhysicalMods != engine.ModCtrl {
		t.Fatalf("right shift release = %+v ok=%v, want KeyUp mods ctrl", ev, ok)
	}
	ev, ok = n.normalize(cgEventFlagsChanged, uint16(keyControl), 0, false, dev)
	if !ok || ev.Kind != engine.KeyUp || ev.PhysicalMods != 0 {
		t.Fatalf("control release = %+v ok=%v, want KeyUp mods none", ev, ok)
	}
}

func TestNormalizerModifierKeyFallback(t *testing.T) {
	n := newEventNormalizer()
	const dev = "test-device"

	ev, ok := n.normalize(cgEventKeyDown, uint16(keyShift), cgFlagMaskShift, false, dev)
	if !ok || ev.Kind != engine.KeyDown || ev.PhysicalMods != engine.ModShift {
		t.Fatalf("modifier keyDown = %+v ok=%v", ev, ok)
	}
	ev, ok = n.normalize(cgEventKeyUp, uint16(keyShift), 0, false, dev)
	if !ok || ev.Kind != engine.KeyUp || ev.PhysicalMods != 0 {
		t.Fatalf("modifier keyUp = %+v ok=%v", ev, ok)
	}
}

func TestNormalizerNormalKeys(t *testing.T) {
	n := newEventNormalizer()
	const dev = "test-device"
	const j engine.Key = 38

	ev, ok := n.normalize(cgEventKeyDown, uint16(j), 0, false, dev)
	if !ok || ev.Kind != engine.KeyDown || ev.Key != j {
		t.Fatalf("keyDown = %+v ok=%v", ev, ok)
	}
	assertPhysicalEvent(t, ev, dev, 0)

	ev, ok = n.normalize(cgEventKeyDown, uint16(j), 0, true, dev)
	if !ok || ev.Kind != engine.KeyRepeat || ev.Key != j {
		t.Fatalf("autorepeat = %+v ok=%v, want KeyRepeat", ev, ok)
	}

	ev, ok = n.normalize(cgEventKeyUp, uint16(j), cgFlagMaskAlphaShift|cgFlagMaskCommand|cgFlagMaskAlternate, true, dev)
	if !ok || ev.Kind != engine.KeyUp || ev.Key != j {
		t.Fatalf("keyUp = %+v ok=%v", ev, ok)
	}
	if ev.PhysicalMods != (engine.ModAlt | engine.ModSuper) {
		t.Fatalf("keyUp PhysicalMods = %s, want alt|super", ev.PhysicalMods)
	}

	if _, ok := n.normalize(99, uint16(j), 0, false, dev); ok {
		t.Fatalf("unknown event type must not be handled")
	}
}

func TestNormalizerResync(t *testing.T) {
	n := newEventNormalizer()
	n.resync(map[engine.Key]bool{
		keyShift:       true,
		keyRightOption: false,
	})

	ev, ok := n.normalize(cgEventFlagsChanged, uint16(keyShift), 0, false, "dev")
	if !ok || ev.Kind != engine.KeyUp || ev.PhysicalMods != 0 {
		t.Fatalf("shift release after resync = %+v ok=%v, want KeyUp mods none", ev, ok)
	}
	ev, ok = n.normalize(cgEventFlagsChanged, uint16(keyRightOption), cgFlagMaskAlternate, false, "dev")
	if !ok || ev.Kind != engine.KeyDown || ev.PhysicalMods != engine.ModAlt {
		t.Fatalf("right option press after resync = %+v ok=%v, want KeyDown mods alt", ev, ok)
	}
}

func TestFlagsModeDecisionTranslation(t *testing.T) {
	eng, err := engine.New(engineConfig(engine.TapEscape))
	if err != nil {
		t.Fatalf("engine.New: %v", err)
	}
	n := newEventNormalizer()
	const dev = "test-device"
	const j engine.Key = 38

	feed := func(evType uint32, keycode uint16, flags uint64, autorepeat bool) engine.Decision {
		t.Helper()
		if engine.Key(keycode) == keyCapsLock {
			kind, ok := capsEdgeKind(evType, autorepeat)
			if !ok {
				t.Fatalf("caps edge (%d, repeat=%v) not handled", evType, autorepeat)
			}
			return eng.Handle(engine.Event{
				Kind:         kind,
				Key:          keyCapsLock,
				PhysicalMods: mapCGFlags(flags),
				DeviceID:     dev,
				Origin:       engine.Physical,
			})
		}
		ev, ok := n.normalize(evType, keycode, flags, autorepeat, dev)
		if !ok {
			t.Fatalf("normalize(%d, %d) not handled", evType, keycode)
		}
		return eng.Handle(ev)
	}

	if dec := feed(cgEventKeyDown, uint16(keyCapsLock), 0, false); dec.Op != engine.Consume || eng.State() != engine.StateArmed {
		t.Fatalf("caps press: op=%s state=%s, want consume/armed", dec.Op, eng.State())
	}

	// Pressing a key while armed commits the chord: modifier outputs are
	// ignored in flags mode and the Forward output receives chord flags.
	dec := feed(cgEventKeyDown, uint16(j), 0, false)
	if dec.Op != engine.Replace || eng.State() != engine.StateChorded {
		t.Fatalf("chord commit: op=%s state=%s, want replace/chorded", dec.Op, eng.State())
	}
	if len(dec.Outputs) != 5 {
		t.Fatalf("chord commit outputs = %d, want 4 modifiers + forward", len(dec.Outputs))
	}
	for i, mod := range []engine.Modifier{engine.ModCtrl, engine.ModAlt, engine.ModShift, engine.ModSuper} {
		out := dec.Outputs[i]
		if classifyOutput(out) != outputIgnoreModifier || out.Modifier != mod || out.Kind != engine.KeyDown {
			t.Fatalf("chord output[%d] = %+v, want ignored modifier %s down", i, out, mod)
		}
	}
	if classifyOutput(dec.Outputs[4]) != outputForwardOriginal || !dec.Outputs[4].Forward || dec.Outputs[4].Key != j {
		t.Fatalf("chord forward output = %+v", dec.Outputs[4])
	}
	if flags, changed := chordFlagsForState(eng.State(), 0); !changed || flags != cgChordFlags {
		t.Fatalf("chord flags = %#x changed=%v, want %#x", flags, changed, cgChordFlags)
	}

	// Releasing the key while chorded passes with chord flags added.
	dec = feed(cgEventKeyUp, uint16(j), 0, false)
	if dec.Op != engine.Pass || eng.State() != engine.StateChorded {
		t.Fatalf("key up in chord: op=%s state=%s", dec.Op, eng.State())
	}
	if flags, changed := chordFlagsForState(eng.State(), 0); !changed || flags != cgChordFlags {
		t.Fatalf("chord pass flags = %#x changed=%v", flags, changed)
	}

	// Releasing Caps emits only ignored modifier KeyUps; the original Caps
	// event is dropped and no chord flags remain for later events.
	dec = feed(cgEventKeyUp, uint16(keyCapsLock), 0, false)
	if dec.Op != engine.Replace || eng.State() != engine.StateIdle || eng.Owned() != 0 {
		t.Fatalf("caps release: op=%s state=%s owned=%s", dec.Op, eng.State(), eng.Owned())
	}
	if len(dec.Outputs) != 4 {
		t.Fatalf("caps release outputs = %d, want 4 modifier ups", len(dec.Outputs))
	}
	for i, mod := range []engine.Modifier{engine.ModSuper, engine.ModShift, engine.ModAlt, engine.ModCtrl} {
		out := dec.Outputs[i]
		if classifyOutput(out) != outputIgnoreModifier || out.Modifier != mod || out.Kind != engine.KeyUp {
			t.Fatalf("release output[%d] = %+v, want ignored %s up", i, out, mod)
		}
	}
	if flags, changed := chordFlagsForState(eng.State(), 0); changed || flags != 0 {
		t.Fatalf("post-release flags = %#x changed=%v, want unchanged", flags, changed)
	}

	// Solo Caps tap emits Escape down/up as synthetic posted keys.
	if dec := feed(cgEventKeyDown, uint16(keyCapsLock), 0, false); dec.Op != engine.Consume {
		t.Fatalf("caps press for tap: op=%s, want consume", dec.Op)
	}
	dec = feed(cgEventKeyUp, uint16(keyCapsLock), 0, false)
	if dec.Op != engine.Replace || len(dec.Outputs) != 2 {
		t.Fatalf("caps tap: op=%s outputs=%d, want replace/2", dec.Op, len(dec.Outputs))
	}
	if dec.Outputs[0] != (engine.OutputEvent{Kind: engine.KeyDown, Key: keyEscape}) ||
		dec.Outputs[1] != (engine.OutputEvent{Kind: engine.KeyUp, Key: keyEscape}) {
		t.Fatalf("caps tap outputs = %+v, want Escape down/up", dec.Outputs)
	}
	for _, out := range dec.Outputs {
		if classifyOutput(out) != outputPostKey {
			t.Fatalf("caps tap output %+v not posted", out)
		}
	}
}

func TestFlagsModePhysicalModifierOverlapTransition(t *testing.T) {
	eng, err := engine.New(engineConfig(engine.TapEscape))
	if err != nil {
		t.Fatalf("engine.New: %v", err)
	}
	n := newEventNormalizer()
	const dev = "test-device"
	const j engine.Key = 38

	feed := func(evType uint32, keycode uint16, flags uint64) engine.Decision {
		t.Helper()
		if engine.Key(keycode) == keyCapsLock {
			kind, ok := capsEdgeKind(evType, false)
			if !ok {
				t.Fatalf("caps edge %d not handled", evType)
			}
			return eng.Handle(engine.Event{
				Kind:         kind,
				Key:          keyCapsLock,
				PhysicalMods: mapCGFlags(flags),
				DeviceID:     dev,
				Origin:       engine.Physical,
			})
		}
		ev, ok := n.normalize(evType, keycode, flags, false, dev)
		if !ok {
			t.Fatalf("normalize(%d, %d) not handled", evType, keycode)
		}
		return eng.Handle(ev)
	}

	// Hold physical Shift before arming; it is passed in Idle.
	if dec := feed(cgEventFlagsChanged, uint16(keyShift), cgFlagMaskShift); dec.Op != engine.Pass || eng.State() != engine.StateIdle {
		t.Fatalf("shift down: op=%s state=%s", dec.Op, eng.State())
	}
	if dec := feed(cgEventKeyDown, uint16(keyCapsLock), cgFlagMaskShift); dec.Op != engine.Consume || eng.State() != engine.StateArmed {
		t.Fatalf("caps down with shift: op=%s state=%s", dec.Op, eng.State())
	}
	dec := feed(cgEventKeyDown, uint16(j), cgFlagMaskShift)
	if dec.Op != engine.Replace || eng.State() != engine.StateChorded {
		t.Fatalf("commit with physical shift: op=%s state=%s", dec.Op, eng.State())
	}
	if eng.Owned() != (engine.ModCtrl | engine.ModAlt | engine.ModSuper) {
		t.Fatalf("owned = %s, want ctrl|alt|super (shift physically held)", eng.Owned())
	}

	// Releasing physical Shift while chorded is consumed; Ultrakey takes over
	// the Shift flag on subsequent events via cgChordFlags.
	if dec := feed(cgEventFlagsChanged, uint16(keyShift), 0); dec.Op != engine.Consume || eng.State() != engine.StateChorded {
		t.Fatalf("shift up in chord: op=%s state=%s", dec.Op, eng.State())
	}
	if eng.Owned() != (engine.ModCtrl | engine.ModAlt | engine.ModShift | engine.ModSuper) {
		t.Fatalf("owned after shift release = %s, want all chord modifiers", eng.Owned())
	}
	if flags, changed := chordFlagsForState(eng.State(), 0); !changed || flags != cgChordFlags {
		t.Fatalf("chord flags after shift release = %#x changed=%v", flags, changed)
	}

	// Caps release ends the chord with ignored modifier ups.
	dec = feed(cgEventKeyUp, uint16(keyCapsLock), 0)
	if dec.Op != engine.Replace || eng.State() != engine.StateIdle {
		t.Fatalf("caps release: op=%s state=%s", dec.Op, eng.State())
	}
}

func assertPhysicalEvent(t *testing.T, ev engine.Event, device string, mods engine.Modifier) {
	t.Helper()
	if ev.Origin != engine.Physical {
		t.Errorf("Origin = %d, want Physical", ev.Origin)
	}
	if ev.DeviceID != device {
		t.Errorf("DeviceID = %q, want %q", ev.DeviceID, device)
	}
	if ev.PhysicalMods != mods {
		t.Errorf("PhysicalMods = %s, want %s", ev.PhysicalMods, mods)
	}
}
