package engine_test

import (
	"errors"
	"testing"

	"github.com/t128n/ultrakey/internal/engine"
)

func TestSetTapActionRuntime(t *testing.T) {
	cfg := baseConfig()

	// SetTapAction is exercised on the engine directly so tests can change
	// and inspect tap behavior across gestures.
	eng, err := engine.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := eng.SetTapAction(engine.TapCapsLock); err != nil {
		t.Fatalf("SetTapAction(caps): %v", err)
	}
	if eng.TapAction() != engine.TapCapsLock {
		t.Fatalf("TapAction = %v, want CapsLock", eng.TapAction())
	}
	dec := eng.Handle(engine.Event{Kind: engine.KeyDown, Key: kCaps, Origin: engine.Physical})
	if dec.Op != engine.Consume {
		t.Fatalf("Caps down = %v, want consume", dec.Op)
	}
	dec = eng.Handle(engine.Event{Kind: engine.KeyUp, Key: kCaps, Origin: engine.Physical})
	if dec.Op != engine.Replace || len(dec.Outputs) != 2 || dec.Outputs[0].Key != kCaps || dec.Outputs[1].Key != kCaps {
		t.Fatalf("Caps up tap = %+v, want synthetic Caps down/up", dec)
	}
	if err := eng.SetTapAction(engine.TapEscape); err != nil {
		t.Fatalf("SetTapAction(escape): %v", err)
	}
	if err := eng.SetTapAction(engine.TapAction(99)); !errors.Is(err, engine.ErrInvalidConfig) {
		t.Fatalf("SetTapAction(99) error = %v, want ErrInvalidConfig", err)
	}

	// A CapsLock-only config has no Escape key to switch back to.
	capsOnly := baseConfig()
	capsOnly.TapAction = engine.TapCapsLock
	capsOnly.TapKey = 0
	eng2, err := engine.New(capsOnly)
	if err != nil {
		t.Fatal(err)
	}
	if err := eng2.SetTapAction(engine.TapEscape); !errors.Is(err, engine.ErrInvalidConfig) {
		t.Fatalf("SetTapAction(escape) without key = %v, want ErrInvalidConfig", err)
	}
}

func TestSyncDeviceControlsNeutrality(t *testing.T) {
	eng, err := engine.New(baseConfig())
	if err != nil {
		t.Fatal(err)
	}
	const dev = "dev0"
	eng.Handle(engine.Event{Kind: engine.KeyDown, Key: kCaps, DeviceID: dev, Origin: engine.Physical})
	if got := eng.State(); got != engine.StateArmed {
		t.Fatalf("state = %v, want Armed", got)
	}
	eng.Reset(0)
	if err := eng.Resume(); !errors.Is(err, engine.ErrNotNeutral) {
		t.Fatalf("Resume with held Caps = %v, want ErrNotNeutral", err)
	}
	// Releasing Caps while suspended normally clears tracking.
	eng.Handle(engine.Event{Kind: engine.KeyUp, Key: kCaps, DeviceID: dev, Origin: engine.Physical})
	if err := eng.Resume(); err != nil {
		t.Fatalf("Resume after release: %v", err)
	}
	// Simulate desync: reset and reconcile a held key for the device.
	eng.Handle(engine.Event{Kind: engine.KeyDown, Key: kK, DeviceID: dev, Origin: engine.Physical})
	eng.Reset(0)
	eng.SyncDevice(dev, []engine.Key{kK})
	if err := eng.Resume(); !errors.Is(err, engine.ErrNotNeutral) {
		t.Fatalf("Resume after SyncDevice held K = %v, want ErrNotNeutral", err)
	}
	eng.SyncDevice(dev, nil)
	if err := eng.Resume(); err != nil {
		t.Fatalf("Resume after SyncDevice neutral: %v", err)
	}
}
