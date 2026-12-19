package engine_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/t128n/ultrakey/internal/engine"
)

func TestPressedKeysTracksDevicesAndOverflow(t *testing.T) {
	eng, err := engine.New(baseConfig())
	if err != nil {
		t.Fatal(err)
	}
	big := engine.Key(0x10000)
	for _, ev := range []engine.Event{
		{Kind: engine.KeyDown, Key: kK, DeviceID: "dev1", Origin: engine.Physical},
		{Kind: engine.KeyDown, Key: kK, DeviceID: "dev2", Origin: engine.Physical},
		{Kind: engine.KeyDown, Key: big, DeviceID: "dev1", Origin: engine.Physical},
	} {
		eng.Handle(ev)
	}
	want := fmt.Sprintf("[%d %d]", kK, big)
	if got := fmt.Sprintf("%v", eng.PressedKeys()); got != want {
		t.Fatalf("PressedKeys = %s, want %s", got, want)
	}
	eng.Reset(0)
	eng.DeviceLost("dev1", 0)
	if err := eng.Resume(); !errors.Is(err, engine.ErrNotNeutral) {
		t.Fatalf("Resume with dev2 key held = %v, want ErrNotNeutral", err)
	}
	eng.DeviceLost("dev2", 0)
	if err := eng.Resume(); err != nil {
		t.Fatalf("Resume after both devices lost: %v", err)
	}
	if got := eng.PressedKeys(); len(got) != 0 {
		t.Fatalf("PressedKeys after clear = %v, want empty", got)
	}
}

func TestSyncDeviceDeduplicatesKeys(t *testing.T) {
	eng, err := engine.New(baseConfig())
	if err != nil {
		t.Fatal(err)
	}
	eng.Reset(0)
	eng.SyncDevice("dev", []engine.Key{kK, kK, kK})
	if got := len(eng.PressedKeys()); got != 1 {
		t.Fatalf("pressed count = %d, want 1", got)
	}
	if err := eng.Resume(); !errors.Is(err, engine.ErrNotNeutral) {
		t.Fatalf("Resume with synced key held = %v, want ErrNotNeutral", err)
	}
	eng.SyncDevice("dev", nil)
	if err := eng.Resume(); err != nil {
		t.Fatalf("Resume after Synced empty device: %v", err)
	}
}
