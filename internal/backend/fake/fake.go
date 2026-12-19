// Package fake provides an in-memory input adapter harness for deterministic
// engine trace tests. It models a single synthetic keyboard and never touches
// live input devices.
package fake

import (
	"fmt"
	"strings"

	"github.com/t128n/ultrakey/internal/engine"
)

// Harness feeds synthetic physical events into an engine and records the
// ordered stream delivered to a destination: forwarded physical events,
// injected synthetic events, bypassed synthetic inputs, and failures.
type Harness struct {
	eng      *engine.Engine
	names    map[engine.Key]string
	device   string
	phys     engine.Modifier
	trace    []string
	failAt   int
	failNext bool
}

// New creates a harness for cfg. names optionally labels keys in traces.
func New(cfg engine.Config, names map[engine.Key]string) (*Harness, error) {
	eng, err := engine.New(cfg)
	if err != nil {
		return nil, err
	}
	copied := make(map[engine.Key]string, len(names))
	for k, v := range names {
		copied[k] = v
	}
	return &Harness{
		eng:    eng,
		names:  copied,
		device: "fake-keyboard",
		failAt: -1,
	}, nil
}

// Input sends one physical key edge with the current physical modifier state.
func (h *Harness) Input(kind engine.EventKind, key engine.Key) {
	h.feed(engine.Event{
		Kind:         kind,
		Key:          key,
		PhysicalMods: h.phys,
		DeviceID:     h.device,
		Origin:       engine.Physical,
	})
}

// ModDown marks a physical modifier held and sends its key-down edge.
func (h *Harness) ModDown(mod engine.Modifier) {
	h.phys |= mod
	h.Input(engine.KeyDown, modifierKey(mod))
}

// ModUp clears a physical modifier and sends its key-up edge. The event's
// physical modifier state excludes the released modifier.
func (h *Harness) ModUp(mod engine.Modifier) {
	h.phys &^= mod
	h.Input(engine.KeyUp, modifierKey(mod))
}

// Synthetic feeds a non-physical edge through the engine. It should pass
// unchanged without touching engine state. It is recorded with an S: prefix.
func (h *Harness) Synthetic(kind engine.EventKind, key engine.Key, origin engine.Origin) engine.Decision {
	dec := h.eng.Handle(engine.Event{
		Kind:         kind,
		Key:          key,
		PhysicalMods: h.phys,
		DeviceID:     h.device,
		Origin:       origin,
	})
	if dec.Op == engine.Pass {
		h.trace = append(h.trace, "S:"+h.edge(kind, key))
	} else {
		h.trace = append(h.trace, fmt.Sprintf("BUG:synthetic-%s:%s", dec.Op, h.edge(kind, key)))
	}
	return dec
}

// FailNextReplaceAt configures the next Replace decision to fail while
// injecting its 0-based output index, after applying all prior outputs.
func (h *Harness) FailNextReplaceAt(index int) {
	h.failAt = index
	h.failNext = true
}

// Reset suspends the engine and injects any cleanup outputs it returns.
func (h *Harness) Reset() {
	h.injectCleanup(h.eng.Reset(h.phys))
}

// DeviceLost removes a device's tracked keys, resets an active gesture, and
// injects any cleanup outputs.
func (h *Harness) DeviceLost(device string) []engine.OutputEvent {
	cleanup := h.eng.DeviceLost(device, h.phys)
	h.injectCleanup(cleanup)
	return cleanup
}

// Resume attempts to resume from suspension.
func (h *Harness) Resume() error { return h.eng.Resume() }

// State reports the engine state.
func (h *Harness) State() engine.State { return h.eng.State() }

// Owned reports the modifiers Ultrakey currently holds logically.
func (h *Harness) Owned() engine.Modifier { return h.eng.Owned() }

// PhysicalMods reports the engine's last observed physical modifier state.
func (h *Harness) PhysicalMods() engine.Modifier { return h.eng.PhysicalMods() }

// Trace returns a copy of the ordered trace entries.
func (h *Harness) Trace() []string {
	return append([]string(nil), h.trace...)
}

// TraceString joins the trace entries with single spaces.
func (h *Harness) TraceString() string { return strings.Join(h.trace, " ") }

func (h *Harness) feed(ev engine.Event) {
	dec := h.eng.Handle(ev)
	switch dec.Op {
	case engine.Pass:
		h.trace = append(h.trace, "F:"+h.edge(ev.Kind, ev.Key))
	case engine.Consume:
		// Dropped at the adapter; nothing reaches the destination.
	case engine.Replace:
		h.apply(dec)
	}
}

func (h *Harness) apply(dec engine.Decision) {
	for i, out := range dec.Outputs {
		if out.Forward {
			// Forwarding the original native event cannot fail as an injection.
			h.trace = append(h.trace, "F:"+h.edge(out.Kind, out.Key))
			continue
		}
		if h.failNext && i == h.failAt {
			h.failNext = false
			h.failAt = -1
			h.trace = append(h.trace, "fail:"+h.edge(out.Kind, out.Key))
			h.injectCleanup(h.eng.OutputFailed(dec, i, h.phys))
			return
		}
		h.inject(out)
	}
	if h.failNext {
		// The configured index was not reached by this Replace decision.
		h.failNext = false
		h.failAt = -1
	}
}

func (h *Harness) injectAll(outputs []engine.OutputEvent) {
	for _, out := range outputs {
		h.inject(out)
	}
}

func (h *Harness) injectCleanup(outputs []engine.OutputEvent) {
	h.injectAll(outputs)
}

func (h *Harness) inject(out engine.OutputEvent) {
	h.trace = append(h.trace, "I:"+h.edge(out.Kind, out.Key))
}

func (h *Harness) edge(kind engine.EventKind, key engine.Key) string {
	return h.name(key) + arrow(kind)
}

func (h *Harness) name(key engine.Key) string {
	if name, ok := h.names[key]; ok {
		return name
	}
	for _, entry := range []struct {
		mod  engine.Modifier
		name string
	}{
		{engine.ModCtrl, "Ctrl"},
		{engine.ModAlt, "Alt"},
		{engine.ModShift, "Shift"},
		{engine.ModSuper, "Super"},
	} {
		if key == modifierKey(entry.mod) {
			return entry.name
		}
	}
	return fmt.Sprintf("0x%x", uint32(key))
}

func modifierKey(mod engine.Modifier) engine.Key {
	return engine.Key(0xffff0000 | uint32(mod))
}

func arrow(kind engine.EventKind) string {
	switch kind {
	case engine.KeyDown:
		return "↓"
	case engine.KeyUp:
		return "↑"
	case engine.KeyRepeat:
		return "↻"
	default:
		return fmt.Sprintf("?%d", uint8(kind))
	}
}
