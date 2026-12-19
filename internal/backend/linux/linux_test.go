//go:build linux && (amd64 || arm64 || riscv64 || loong64)

package linux

import (
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/t128n/ultrakey/internal/backend"
	"github.com/t128n/ultrakey/internal/engine"
)

func TestIoctlNumbers(t *testing.T) {
	cases := []struct {
		name string
		got  uintptr
		want uintptr
	}{
		{"EVIOCGNAME(256)", eviocGNameReq(256), 0x81004506},
		{"EVIOCGID", eviocGIDReq(), 0x80084502},
		{"EVIOCGKEY(96)", eviocGKeyReq(96), 0x80604518},
		{"EVIOCGBIT(0,8)", eviocGBitReq(0, 8), 0x80084520},
		{"EVIOCGBIT(EV_KEY,96)", eviocGBitReq(evKey, 96), 0x80604521},
		{"EVIOCGRAB", eviocGrabReq(), 0x40044590},
		{"UI_DEV_CREATE", uiDevCreateReq(), 0x5501},
		{"UI_DEV_DESTROY", uiDevDestroyReq(), 0x5502},
		{"UI_DEV_SETUP", uiDevSetupReq(), 0x405c5503},
		{"UI_GET_SYSNAME(64)", uiGetSysnameReq(64), 0x8040552c},
		{"UI_SET_EVBIT", uiSetBitReq(uiNrSetEvBit), 0x40045564},
		{"UI_SET_KEYBIT", uiSetBitReq(uiNrSetKeyBit), 0x40045565},
		{"UI_SET_MSCBIT", uiSetBitReq(uiNrSetMscBit), 0x40045568},
		{"UI_SET_LEDBIT", uiSetBitReq(uiNrSetLedBit), 0x40045569},
	}
	for _, tc := range cases {
		if tc.got != tc.want {
			t.Errorf("%s = %#x, want %#x", tc.name, tc.got, tc.want)
		}
	}
}

func TestStructSizesAndEncoding(t *testing.T) {
	if inputEventSize != 24 {
		t.Fatalf("inputEventSize = %d, want 24", inputEventSize)
	}
	if uinputSetupSize != 92 {
		t.Fatalf("uinputSetupSize = %d, want 92", uinputSetupSize)
	}

	in := inputEvent{Sec: 0x0102030405060708, Usec: 0x1112131415161718, Type: evKey, Code: keyA, Value: -1}
	var buf [inputEventSize]byte
	in.marshal(buf[:])
	if buf[0] != 0x08 || buf[7] != 0x01 {
		t.Errorf("Sec did not encode native-endian at offset 0: % x", buf[:8])
	}
	if buf[16] != byte(evKey) || buf[18] != byte(keyA) || buf[23] != 0xff {
		t.Errorf("type/code/value offsets wrong: % x", buf[16:])
	}
	got := decodeInputEvent(buf[:])
	if got != in {
		t.Errorf("roundtrip = %+v, want %+v", got, in)
	}

	setup := newUinputSetup(inputID{Bustype: 0x03, Vendor: 0x1234, Product: 0x5678, Version: 0x9abc})
	if setup.ID.Bustype != 0x06 {
		t.Errorf("virtual bustype = %#x, want BUS_VIRTUAL 0x06", setup.ID.Bustype)
	}
	if setup.ID.Vendor != 0x1234 || setup.ID.Product != 0x5678 || setup.ID.Version != 0x9abc {
		t.Errorf("identity not copied: %+v", setup.ID)
	}
	if got := string(setup.Name[:len(virtualDeviceName)]); got != virtualDeviceName {
		t.Errorf("name = %q, want %q", got, virtualDeviceName)
	}
	if setup.Name[len(virtualDeviceName)] != 0 {
		t.Errorf("name is not NUL terminated")
	}
	encoded := setup.marshal()
	if len(encoded) != uinputSetupSize {
		t.Fatalf("encoded size = %d, want %d", len(encoded), uinputSetupSize)
	}
	if string(encoded[8:8+len(virtualDeviceName)]) != virtualDeviceName {
		t.Errorf("encoded name at offset 8 = %q", encoded[8:8+len(virtualDeviceName)])
	}
	if encoded[87] != 0 || encoded[88] != 0 || encoded[91] != 0 {
		t.Errorf("padding/ff_effects_max bytes not zero: % x", encoded[86:])
	}

	id := decodeInputID([]byte{0x03, 0x00, 0x34, 0x12, 0x78, 0x56, 0xbc, 0x9a})
	wantID := inputID{Bustype: 0x03, Vendor: 0x1234, Product: 0x5678, Version: 0x9abc}
	if id != wantID {
		t.Errorf("decodeInputID = %+v, want %+v", id, wantID)
	}
}

func TestEngineConfigMapping(t *testing.T) {
	cfg := engineConfig(engine.TapEscape)
	if cfg.CapsKey != engine.Key(58) {
		t.Errorf("CapsKey = %d, want 58", cfg.CapsKey)
	}
	if cfg.TapAction != engine.TapEscape || cfg.TapKey != engine.Key(1) {
		t.Errorf("tap = %v/%d, want TapEscape/1", cfg.TapAction, cfg.TapKey)
	}
	wantChord := []engine.ChordModifier{
		{Mod: engine.ModCtrl, Key: engine.Key(29)},
		{Mod: engine.ModAlt, Key: engine.Key(56)},
		{Mod: engine.ModShift, Key: engine.Key(42)},
		{Mod: engine.ModSuper, Key: engine.Key(125)},
	}
	if !reflect.DeepEqual(cfg.Chord, wantChord) {
		t.Fatalf("Chord = %+v, want %+v", cfg.Chord, wantChord)
	}

	eng, err := engine.New(cfg)
	if err != nil {
		t.Fatalf("engine.New(engineConfig(TapEscape)): %v", err)
	}
	// Caps tap emits KEY_ESC down/up without forwarding Caps.
	press := func(key engine.Key, kind engine.EventKind, mods engine.Modifier) engine.Decision {
		return eng.Handle(engine.Event{Kind: kind, Key: key, PhysicalMods: mods, DeviceID: "/dev/input/event0", Origin: engine.Physical})
	}
	if d := press(keyCapsLock, engine.KeyDown, 0); d.Op != engine.Consume {
		t.Fatalf("caps down decision = %v, want consume", d.Op)
	}
	d := press(keyCapsLock, engine.KeyUp, 0)
	if d.Op != engine.Replace || len(d.Outputs) != 2 {
		t.Fatalf("caps tap decision = %+v, want Replace with 2 outputs", d)
	}
	if d.Outputs[0].Key != engine.Key(1) || d.Outputs[0].Kind != engine.KeyDown ||
		d.Outputs[1].Key != engine.Key(1) || d.Outputs[1].Kind != engine.KeyUp {
		t.Errorf("caps tap outputs = %+v, want ESC down/up", d.Outputs)
	}

	// Caps held + A yields all four chord modifiers down in config order
	// (Ctrl, Alt, Shift, Super), then forwarded A.
	press(keyCapsLock, engine.KeyDown, 0)
	d = press(keyA, engine.KeyDown, 0)
	if d.Op != engine.Replace || len(d.Outputs) != 5 {
		t.Fatalf("chord decision = %+v, want Replace with 5 outputs", d)
	}
	wantChordKeys := []engine.Key{29, 56, 42, 125}
	for i, key := range wantChordKeys {
		if d.Outputs[i].Key != key || d.Outputs[i].Kind != engine.KeyDown {
			t.Errorf("chord output[%d] = %+v, want synthetic key %d down", i, d.Outputs[i], key)
		}
	}
	if d.Outputs[4].Key != engine.Key(keyA) || d.Outputs[4].Kind != engine.KeyDown || !d.Outputs[4].Forward {
		t.Errorf("chord final output = %+v, want forwarded A down", d.Outputs[4])
	}
	// Releasing Caps releases owned modifiers in reverse order.
	d = press(keyCapsLock, engine.KeyUp, 0)
	if d.Op != engine.Replace || len(d.Outputs) != 4 {
		t.Fatalf("chord release = %+v, want Replace with 4 outputs", d)
	}
	wantRelease := []engine.Key{125, 42, 56, 29}
	for i, key := range wantRelease {
		if d.Outputs[i].Key != key || d.Outputs[i].Kind != engine.KeyUp {
			t.Errorf("chord release[%d] = %+v, want synthetic key %d up", i, d.Outputs[i], key)
		}
	}

	if _, err := engine.New(engineConfig(engine.TapCapsLock)); err != nil {
		t.Errorf("engine.New(engineConfig(TapCapsLock)): %v", err)
	}
}

func TestModifierMapping(t *testing.T) {
	modCases := []struct {
		code uint32
		want engine.Modifier
	}{
		{keyLeftCtrl, engine.ModCtrl},
		{keyRightCtrl, engine.ModCtrl},
		{keyLeftAlt, engine.ModAlt},
		{keyRightAlt, engine.ModAlt},
		{keyLeftShift, engine.ModShift},
		{keyRightShift, engine.ModShift},
		{keyLeftMeta, engine.ModSuper},
		{keyRightMeta, engine.ModSuper},
		{keyA, 0},
		{keyCapsLock, 0},
	}
	for _, tc := range modCases {
		if got := modifierForKey(tc.code); got != tc.want {
			t.Errorf("modifierForKey(%d) = %v, want %v", tc.code, got, tc.want)
		}
	}

	// Both sides held: slots are distinct and releasing one keeps the modifier.
	slots := uint8(0)
	seen := map[uint8]bool{}
	for _, code := range []uint32{keyLeftCtrl, keyRightCtrl, keyLeftAlt, keyRightAlt, keyLeftShift, keyRightShift, keyLeftMeta, keyRightMeta} {
		slot, ok := modifierSlotForKey(code)
		if !ok || slot == 0 {
			t.Fatalf("modifierSlotForKey(%d) = %#x, %v", code, slot, ok)
		}
		if seen[slot] {
			t.Fatalf("duplicate modifier slot %#x for %d", slot, code)
		}
		seen[slot] = true
		slots |= slot
	}
	if got := modsForSlots(slots); got != engine.ModCtrl|engine.ModAlt|engine.ModShift|engine.ModSuper {
		t.Errorf("modsForSlots(all) = %v", got)
	}
	leftCtrl, _ := modifierSlotForKey(keyLeftCtrl)
	rightCtrl, _ := modifierSlotForKey(keyRightCtrl)
	both := leftCtrl | rightCtrl
	if got := modsForSlots(both); got != engine.ModCtrl {
		t.Errorf("modsForSlots(both ctrl) = %v, want ctrl", got)
	}
	if got := modsForSlots(both &^ leftCtrl); got != engine.ModCtrl {
		t.Errorf("modsForSlots(right ctrl only) = %v, want ctrl", got)
	}
	if got := modsForSlots(both &^ rightCtrl); got != engine.ModCtrl {
		t.Errorf("modsForSlots(left ctrl only) = %v, want ctrl", got)
	}

	keys := []engine.Key{engine.Key(keyLeftShift), engine.Key(keyA), engine.Key(keyRightMeta)}
	if got := modifierSlotsForKeys(keys); got != func() uint8 {
		l, _ := modifierSlotForKey(keyLeftShift)
		r, _ := modifierSlotForKey(keyRightMeta)
		return l | r
	}() {
		t.Errorf("modifierSlotsForKeys = %#x", got)
	}
}

func TestEventKindMapping(t *testing.T) {
	for _, tc := range []struct {
		value int32
		kind  engine.EventKind
		ok    bool
	}{
		{0, engine.KeyUp, true},
		{1, engine.KeyDown, true},
		{2, engine.KeyRepeat, true},
		{3, 0, false},
		{-1, 0, false},
	} {
		got, ok := eventKindForValue(tc.value)
		if ok != tc.ok || got != tc.kind {
			t.Errorf("eventKindForValue(%d) = %v, %v; want %v, %v", tc.value, got, ok, tc.kind, tc.ok)
		}
	}
	for kind, want := range map[engine.EventKind]int32{
		engine.KeyDown:   1,
		engine.KeyUp:     0,
		engine.KeyRepeat: 2,
	} {
		got, ok := valueForOutput(kind)
		if !ok || got != want {
			t.Errorf("valueForOutput(%v) = %d, %v; want %d, true", kind, got, ok, want)
		}
	}
	if _, ok := valueForOutput(engine.EventKind(9)); ok {
		t.Error("valueForOutput accepted unknown kind")
	}
}

func TestBitmapHelpers(t *testing.T) {
	bits := make([]byte, 8)
	if bitSet(bits, 5) {
		t.Fatal("bit 5 unexpectedly set")
	}
	setBit(bits, 5)
	setBit(bits, 63)
	setBit(bits, 64) // out of range ignored
	setBit(bits, -1) // out of range ignored
	if !bitSet(bits, 5) || !bitSet(bits, 63) {
		t.Error("set bits not reported")
	}
	if bitSet(bits, 64) || bitSet(bits, -1) {
		t.Error("out-of-range bit reported set")
	}
}

func fullTypingBits() []byte {
	keyBits := make([]byte, keyBitmapLen)
	for _, code := range requiredTypingKeys {
		setBit(keyBits, code)
	}
	return keyBits
}

func TestKeyboardSelectionRule(t *testing.T) {
	evBits := make([]byte, smallBitmapLen)
	setBit(evBits, evKey)
	keyBits := fullTypingBits()

	if ok, reason := isKeyboardCandidate("Example USB Keyboard", evBits, keyBits); !ok || reason != "" {
		t.Fatalf("ordinary keyboard rejected: %q", reason)
	}
	if len(requiredTypingKeys) != 26+3 {
		t.Fatalf("requiredTypingKeys has %d entries, want 29 (26 letters + space + enter + leftshift)", len(requiredTypingKeys))
	}

	if ok, reason := isKeyboardCandidate(virtualDeviceName, evBits, keyBits); ok || !strings.Contains(reason, "virtual") {
		t.Errorf("virtual device accepted or wrong reason: %v %q", ok, reason)
	}

	mouseEv := append([]byte(nil), evBits...)
	setBit(mouseEv, evRel)
	mouseKeys := make([]byte, keyBitmapLen)
	setBit(mouseKeys, 0x110) // BTN_LEFT
	if ok, reason := isKeyboardCandidate("Example Mouse", mouseEv, mouseKeys); ok || reason == "" {
		t.Errorf("pointer accepted: %v %q", ok, reason)
	}

	noKeyEv := make([]byte, smallBitmapLen)
	if ok, _ := isKeyboardCandidate("Consumer Control", noKeyEv, keyBits); ok {
		t.Error("device without EV_KEY accepted")
	}

	absEv := append([]byte(nil), evBits...)
	setBit(absEv, evAbs)
	if ok, _ := isKeyboardCandidate("Touchpad Keyboard", absEv, keyBits); ok {
		t.Error("device with EV_ABS accepted")
	}

	for _, code := range []int{keyQ, keyP, keyA, keyL, keyZ, keyM, keySpace, keyEnter, keyLeftShift} {
		missing := append([]byte(nil), keyBits...)
		missing[code/8] &^= 1 << (uint(code) % 8)
		if ok, reason := isKeyboardCandidate("Example Keyboard", evBits, missing); ok || reason == "" {
			t.Errorf("device missing key %d accepted: %v %q", code, ok, reason)
		}
	}

	if ok, _ := isKeyboardCandidate("Example Keyboard", evBits[:2], keyBits); ok {
		t.Error("short ev bitmap accepted")
	}
	if ok, _ := isKeyboardCandidate("Example Keyboard", evBits, keyBits[:10]); ok {
		t.Error("short key bitmap accepted")
	}
}

type fakeDirEntry string

func (f fakeDirEntry) Name() string               { return string(f) }
func (f fakeDirEntry) IsDir() bool                { return false }
func (f fakeDirEntry) Type() os.FileMode          { return 0 }
func (f fakeDirEntry) Info() (os.FileInfo, error) { return nil, errors.New("not implemented") }

func TestEventNodeNames(t *testing.T) {
	entries := []os.DirEntry{
		fakeDirEntry("event10"),
		fakeDirEntry("event2"),
		fakeDirEntry("event0"),
		fakeDirEntry("event"),
		fakeDirEntry("eventX"),
		fakeDirEntry("mouse0"),
		fakeDirEntry("event01"),
		fakeDirEntry("event3"),
	}
	got := eventNodeNames(entries)
	want := []string{"event0", "event01", "event2", "event3", "event10"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("eventNodeNames = %v, want %v", got, want)
	}
	for _, name := range []string{"", "event", "eventX", "mouse0", "event-1", "event 1"} {
		if isEventNodeName(name) {
			t.Errorf("isEventNodeName(%q) = true, want false", name)
		}
	}
	for _, name := range []string{"event0", "event12", "event999"} {
		if !isEventNodeName(name) {
			t.Errorf("isEventNodeName(%q) = false, want true", name)
		}
	}
	if eventNodeNumber("event12") != 12 {
		t.Errorf("eventNodeNumber(event12) = %d", eventNodeNumber("event12"))
	}
}

func TestValidateTapAction(t *testing.T) {
	if err := validateTapAction(engine.TapEscape); err != nil {
		t.Errorf("TapEscape rejected: %v", err)
	}
	if err := validateTapAction(engine.TapCapsLock); err != nil {
		t.Errorf("TapCapsLock rejected: %v", err)
	}
	if err := validateTapAction(engine.TapAction(99)); err == nil || !errors.Is(err, backend.ErrUnsupported) {
		t.Errorf("unknown tap action error = %v, want ErrUnsupported", err)
	}
}

func TestVirtualKeysToRelease(t *testing.T) {
	virtual := map[uint16]struct{}{
		uint16(keyA):         {},
		uint16(keyLeftShift): {},
		uint16(keyLeftCtrl):  {},
		uint16(keyCapsLock):  {},
		uint16(keyEsc):       {},
	}
	physical := map[uint16]struct{}{
		uint16(keyA):          {},
		uint16(keyRightShift): {},
		uint16(keyRightCtrl):  {},
	}
	mods := engine.ModShift | engine.ModCtrl

	// Left Shift/Left Ctrl stay down logically while the right-side physical
	// modifiers are held; Escape and Caps Lock were released and must be
	// explicitly released. A remains down because its physical key is held.
	got := virtualKeysToRelease(virtual, physical, mods)
	want := []uint16{uint16(keyEsc), uint16(keyCapsLock)}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("virtualKeysToRelease with right modifiers held = %v, want %v", got, want)
	}

	// Once no physical modifier remains held, the synthetic modifier keys are
	// released too, in ascending code order.
	delete(physical, uint16(keyRightShift))
	delete(physical, uint16(keyRightCtrl))
	got = virtualKeysToRelease(virtual, physical, 0)
	want = []uint16{uint16(keyEsc), uint16(keyLeftCtrl), uint16(keyLeftShift), uint16(keyCapsLock)}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("virtualKeysToRelease after modifier release = %v, want %v", got, want)
	}

	if got := virtualKeysToRelease(nil, physical, 0); len(got) != 0 {
		t.Errorf("nil virtual down produced %v", got)
	}
	set := physicalKeySet([]engine.Key{engine.Key(keyA), engine.Key(keyB), engine.Key(0xffff)})
	if _, ok := set[uint16(keyA)]; !ok {
		t.Error("physicalKeySet missing A")
	}
	if _, ok := set[uint16(keyB)]; !ok {
		t.Error("physicalKeySet missing B")
	}
	if len(set) != 2 {
		t.Errorf("physicalKeySet size = %d, want 2 (out-of-range key ignored)", len(set))
	}
}

func TestTrimCString(t *testing.T) {
	if got := trimCString([]byte{'k', 'b', 'd', 0, 'x'}); got != "kbd" {
		t.Errorf("trimCString = %q, want kbd", got)
	}
	if got := trimCString([]byte("  spaced  ")); got != "spaced" {
		t.Errorf("trimCString spaces = %q", got)
	}
	if got := trimCString(nil); got != "" {
		t.Errorf("trimCString(nil) = %q", got)
	}
}

func TestInputEventStructFieldOrder(t *testing.T) {
	// Verify the synthetic event builder uses the fields the loop expects.
	ev := inputEvent{Type: evSyn, Code: synReport, Value: 0}
	var buf [inputEventSize]byte
	ev.marshal(buf[:])
	got := decodeInputEvent(buf[:])
	if got.Type != 0 || got.Code != 0 || got.Value != 0 || got.Sec != 0 || got.Usec != 0 {
		t.Errorf("zero sync event roundtrip = %+v", got)
	}
	// Timestamps survive raw forwarding.
	raw := inputEvent{Sec: time.Now().Unix(), Usec: 123456, Type: evMsc, Code: 4, Value: 0x00070004}
	raw.marshal(buf[:])
	if got := decodeInputEvent(buf[:]); got != raw {
		t.Errorf("raw event roundtrip = %+v, want %+v", got, raw)
	}
}
