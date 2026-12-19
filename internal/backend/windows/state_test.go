package windows

import (
	"testing"

	"github.com/t128n/ultrakey/internal/engine"
)

func TestModifierForKey(t *testing.T) {
	cases := []struct {
		vk   uint32
		want engine.Modifier
	}{
		{vkLShift, engine.ModShift},
		{vkRShift, engine.ModShift},
		{vkLControl, engine.ModCtrl},
		{vkRControl, engine.ModCtrl},
		{vkLMenu, engine.ModAlt},
		{vkRMenu, engine.ModAlt},
		{vkLWin, engine.ModSuper},
		{vkRWin, engine.ModSuper},
		{vkCapital, 0},
		{vkEscape, 0},
		{0x41, 0},
		{0x10, 0}, // generic VK_SHIFT is intentionally not mapped
		{0x11, 0}, // generic VK_CONTROL is intentionally not mapped
		{0x12, 0}, // generic VK_MENU is intentionally not mapped
	}
	for _, c := range cases {
		if got := modifierForKey(c.vk); got != c.want {
			t.Errorf("modifierForKey(0x%x) = %s, want %s", c.vk, got, c.want)
		}
	}
}

func TestMakeOutputTag(t *testing.T) {
	if makeOutputTag(1234) != makeOutputTag(1234) {
		t.Fatal("makeOutputTag is not deterministic")
	}
	seen := make(map[uintptr]uint32)
	pids := []uint32{0, 1, 2, 3, 1234, 0xFFFF, 0x7FFFFFFF, 0xFFFFFFFF}
	for p := uint32(1); p <= 2000; p++ {
		pids = append(pids, p)
	}
	for _, pid := range pids {
		tag := makeOutputTag(pid)
		if tag == 0 {
			t.Errorf("makeOutputTag(%d) = 0, want non-zero tag", pid)
		}
		if other, ok := seen[tag]; ok && other != pid {
			t.Errorf("makeOutputTag collision for pids %d and %d: %#x", other, pid, tag)
		}
		seen[tag] = pid
	}
}

func TestClassifyEvent(t *testing.T) {
	tag := makeOutputTag(4242)
	otherTag := makeOutputTag(9999)
	cases := []struct {
		name      string
		flags     uint32
		extraInfo uintptr
		tag       uintptr
		want      engine.Origin
	}{
		{"physical", 0, 0, tag, engine.Physical},
		{"physical extended flag", 0x01, 0, tag, engine.Physical},
		{"physical nonzero driver info", 0, 0x1234, tag, engine.Physical},
		{"own output", llkhfInjected, tag, tag, engine.OwnOutput},
		{"own output without injected flag", 0, tag, tag, engine.OwnOutput},
		{"own output lower integrity", llkhfInjected | llkhfLowerILInjected, tag, tag, engine.OwnOutput},
		{"other injected tool", llkhfInjected, otherTag, tag, engine.Synthetic},
		{"injected no extra info", llkhfInjected, 0, tag, engine.Synthetic},
		{"lower integrity injection", llkhfLowerILInjected, otherTag, tag, engine.Synthetic},
		{"mixed injected lower", llkhfInjectedMask, otherTag, tag, engine.Synthetic},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := classifyEvent(c.flags, c.extraInfo, c.tag); got != c.want {
				t.Fatalf("classifyEvent(flags=%#x, extra=%#x, tag=%#x) = %d, want %d", c.flags, c.extraInfo, c.tag, got, c.want)
			}
		})
	}
}

func TestPhysicalTrackerRepeatAndNonModifier(t *testing.T) {
	tr := newPhysicalTracker()
	const keyA = 0x41

	if kind, phys := tr.apply(keyA, true); kind != engine.KeyDown || phys != 0 {
		t.Fatalf("first A down = (%s, %s), want (down, none)", kind, phys)
	}
	if kind, phys := tr.apply(keyA, true); kind != engine.KeyRepeat || phys != 0 {
		t.Fatalf("repeat A down = (%s, %s), want (repeat, none)", kind, phys)
	}
	if kind, phys := tr.apply(keyA, true); kind != engine.KeyRepeat || phys != 0 {
		t.Fatalf("second repeat A down = (%s, %s), want (repeat, none)", kind, phys)
	}
	if kind, phys := tr.apply(keyA, false); kind != engine.KeyUp || phys != 0 {
		t.Fatalf("A up = (%s, %s), want (up, none)", kind, phys)
	}
	if kind, phys := tr.apply(keyA, false); kind != engine.KeyUp || phys != 0 {
		t.Fatalf("duplicate A up = (%s, %s), want (up, none)", kind, phys)
	}
	if kind, _ := tr.apply(keyA, true); kind != engine.KeyDown {
		t.Fatalf("A after release = %s, want down", kind)
	}
}

func TestPhysicalTrackerLeftRightModifiers(t *testing.T) {
	tr := newPhysicalTracker()

	check := func(step string, vk uint32, down bool, wantKind engine.EventKind, wantMods engine.Modifier) {
		t.Helper()
		kind, phys := tr.apply(vk, down)
		if kind != wantKind || phys != wantMods {
			t.Fatalf("%s: apply(0x%x, %v) = (%s, %s), want (%s, %s)", step, vk, down, kind, phys, wantKind, wantMods)
		}
		if got := tr.physicalMods(); got != wantMods {
			t.Fatalf("%s: physicalMods() = %s, want %s", step, got, wantMods)
		}
	}

	check("left ctrl down", vkLControl, true, engine.KeyDown, engine.ModCtrl)
	check("left ctrl repeat", vkLControl, true, engine.KeyRepeat, engine.ModCtrl)
	check("right ctrl down", vkRControl, true, engine.KeyDown, engine.ModCtrl)
	check("left ctrl up", vkLControl, false, engine.KeyUp, engine.ModCtrl)
	check("right ctrl up", vkRControl, false, engine.KeyUp, 0)

	check("left shift down", vkLShift, true, engine.KeyDown, engine.ModShift)
	check("left alt down", vkLMenu, true, engine.KeyDown, engine.ModShift|engine.ModAlt)
	check("left win down", vkLWin, true, engine.KeyDown, engine.ModShift|engine.ModAlt|engine.ModSuper)
	check("left ctrl down again", vkLControl, true, engine.KeyDown, engine.ModCtrl|engine.ModShift|engine.ModAlt|engine.ModSuper)
	check("right win down", vkRWin, true, engine.KeyDown, engine.ModCtrl|engine.ModShift|engine.ModAlt|engine.ModSuper)
	check("left win up", vkLWin, false, engine.KeyUp, engine.ModCtrl|engine.ModShift|engine.ModAlt|engine.ModSuper)
	check("right win up", vkRWin, false, engine.KeyUp, engine.ModCtrl|engine.ModShift|engine.ModAlt)
	check("left ctrl up", vkLControl, false, engine.KeyUp, engine.ModShift|engine.ModAlt)
	check("left shift up", vkLShift, false, engine.KeyUp, engine.ModAlt)
	check("left alt up", vkLMenu, false, engine.KeyUp, 0)

	check("right shift down", vkRShift, true, engine.KeyDown, engine.ModShift)
	check("right alt down", vkRMenu, true, engine.KeyDown, engine.ModShift|engine.ModAlt)
	check("right ctrl down", vkRControl, true, engine.KeyDown, engine.ModCtrl|engine.ModShift|engine.ModAlt)
	check("right shift up", vkRShift, false, engine.KeyUp, engine.ModCtrl|engine.ModAlt)
	check("right alt up", vkRMenu, false, engine.KeyUp, engine.ModCtrl)
	check("right ctrl up", vkRControl, false, engine.KeyUp, 0)

	// Releasing a modifier that is not held is still a KeyUp and does not
	// disturb the modifier state.
	check("left shift down before stray up", vkLShift, true, engine.KeyDown, engine.ModShift)
	check("stray right ctrl up", vkRControl, false, engine.KeyUp, engine.ModShift)
	check("left shift up", vkLShift, false, engine.KeyUp, 0)
}

func TestTrackerFeedsEngineChord(t *testing.T) {
	cfg := engine.Config{
		CapsKey: vkCapital,
		Chord: []engine.ChordModifier{
			{Mod: engine.ModCtrl, Key: vkLControl},
			{Mod: engine.ModAlt, Key: vkLMenu},
			{Mod: engine.ModShift, Key: vkLShift},
		},
		TapAction: engine.TapEscape,
		TapKey:    vkEscape,
	}
	eng, err := engine.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	tr := newPhysicalTracker()
	feed := func(vk uint32, down bool) engine.Decision {
		t.Helper()
		kind, phys := tr.apply(vk, down)
		return eng.Handle(engine.Event{
			Kind:         kind,
			Key:          engine.Key(vk),
			PhysicalMods: phys,
			DeviceID:     deviceID,
			Origin:       engine.Physical,
		})
	}

	if dec := feed(vkCapital, true); dec.Op != engine.Consume {
		t.Fatalf("caps down op = %s, want consume", dec.Op)
	}
	if dec := feed(vkCapital, true); dec.Op != engine.Consume {
		t.Fatalf("caps repeat op = %s, want consume", dec.Op)
	}
	dec := feed(0x41, true)
	if dec.Op != engine.Replace {
		t.Fatalf("chord key down op = %s, want replace", dec.Op)
	}
	wantKeys := []engine.Key{vkLControl, vkLMenu, vkLShift}
	if len(dec.Outputs) != len(wantKeys)+1 {
		t.Fatalf("chord outputs = %d, want %d", len(dec.Outputs), len(wantKeys)+1)
	}
	for i, key := range wantKeys {
		out := dec.Outputs[i]
		if out.Forward || out.Kind != engine.KeyDown || out.Key != key {
			t.Fatalf("output[%d] = %+v, want synthetic down 0x%x", i, out, key)
		}
	}
	if last := dec.Outputs[len(wantKeys)]; !last.Forward || last.Key != 0x41 {
		t.Fatalf("last output = %+v, want forwarded A down", last)
	}

	// A physical press of a chord modifier while chorded must be consumed so
	// the destination sees no duplicate modifier down.
	if dec := feed(vkLControl, true); dec.Op != engine.Consume {
		t.Fatalf("physical ctrl down while chorded op = %s, want consume", dec.Op)
	}
	if eng.State() != engine.StateChorded || eng.Owned() != engine.ModCtrl|engine.ModAlt|engine.ModShift {
		t.Fatalf("engine state=%s owned=%s, want chorded owned ctrl|alt|shift", eng.State(), eng.Owned())
	}
	// Releasing that physical modifier while chorded is also consumed so the
	// destination never sees the modifier lift before Ultrakey releases it.
	if dec := feed(vkLControl, false); dec.Op != engine.Consume {
		t.Fatalf("physical ctrl up while chorded op = %s, want consume", dec.Op)
	}

	// Releasing Caps must release owned modifiers in reverse order.
	dec = feed(vkCapital, false)
	if dec.Op != engine.Replace {
		t.Fatalf("caps up op = %s, want replace", dec.Op)
	}
	wantUp := []engine.Key{vkLShift, vkLMenu, vkLControl}
	if len(dec.Outputs) != len(wantUp) {
		t.Fatalf("release outputs = %d, want %d", len(dec.Outputs), len(wantUp))
	}
	for i, key := range wantUp {
		out := dec.Outputs[i]
		if out.Forward || out.Kind != engine.KeyUp || out.Key != key {
			t.Fatalf("release output[%d] = %+v, want synthetic up 0x%x", i, out, key)
		}
	}
	if eng.State() != engine.StateIdle || eng.Owned() != 0 {
		t.Fatalf("engine after release state=%s owned=%s, want idle owned none", eng.State(), eng.Owned())
	}
}

func TestTrackerFeedsEngineTap(t *testing.T) {
	eng, err := engine.New(engine.Config{
		CapsKey: vkCapital,
		Chord: []engine.ChordModifier{
			{Mod: engine.ModCtrl, Key: vkLControl},
		},
		TapAction: engine.TapEscape,
		TapKey:    vkEscape,
	})
	if err != nil {
		t.Fatal(err)
	}
	tr := newPhysicalTracker()
	capsDown := func() engine.Decision {
		kind, phys := tr.apply(vkCapital, true)
		return eng.Handle(engine.Event{Kind: kind, Key: vkCapital, PhysicalMods: phys, DeviceID: deviceID, Origin: engine.Physical})
	}
	capsUp := func() engine.Decision {
		kind, phys := tr.apply(vkCapital, false)
		return eng.Handle(engine.Event{Kind: kind, Key: vkCapital, PhysicalMods: phys, DeviceID: deviceID, Origin: engine.Physical})
	}
	if dec := capsDown(); dec.Op != engine.Consume {
		t.Fatalf("caps down op = %s, want consume", dec.Op)
	}
	dec := capsUp()
	if dec.Op != engine.Replace || len(dec.Outputs) != 2 {
		t.Fatalf("tap decision = %+v, want replace with escape down/up", dec)
	}
	if dec.Outputs[0].Kind != engine.KeyDown || dec.Outputs[0].Key != vkEscape ||
		dec.Outputs[1].Kind != engine.KeyUp || dec.Outputs[1].Key != vkEscape {
		t.Fatalf("tap outputs = %+v, want escape down then up", dec.Outputs)
	}
}
