// Package backend defines the boundary between Ultrakey's shared core and
// native input adapters. Platform implementations live in subpackages selected
// by cmd/ultrakey build tags.
package backend

import (
	"context"
	"errors"
	"fmt"

	"github.com/t128n/ultrakey/internal/engine"
)

// Sentinel error kinds for setup and control failures.
var (
	ErrUnsupported = errors.New("unsupported")
	ErrPermission  = errors.New("permission required")
	ErrNotRunning  = errors.New("not running")
	ErrNotNeutral  = engine.ErrNotNeutral
)

// Error carries an actionable message and a sentinel kind. Callers display
// Error() directly in status, so messages should say what to do next.
type Error struct {
	Kind    error
	Message string
	Err     error
}

func (e *Error) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	if e.Kind != nil {
		return e.Kind.Error()
	}
	return "backend error"
}

func (e *Error) Unwrap() error {
	if e.Err != nil {
		return e.Err
	}
	return e.Kind
}

func (e *Error) Is(target error) bool {
	return target == e.Kind || (e.Err != nil && errors.Is(e.Err, target))
}

// SetupError builds an Error wrapping kind with a user-facing message.
func SetupError(kind error, format string, args ...any) error {
	return &Error{Kind: kind, Message: fmt.Sprintf(format, args...)}
}

// State is the externally visible adapter state.
type State string

const (
	StateRunning State = "running"
	StatePaused  State = "paused"
	StateError   State = "error"
	StateStopped State = "stopped"
)

// Status is a snapshot for the tray and local control path.
type Status struct {
	State          State
	Message        string
	Device         string
	TapAction      engine.TapAction
	OwnedModifiers engine.Modifier
}

// Options configures an adapter start.
type Options struct {
	// TapAction is the initial tap behavior (Escape or Caps Lock).
	TapAction engine.TapAction

	// Enabled starts remapping immediately. False starts suspended while
	// still forwarding ordinary input and accepting Resume.
	Enabled bool

	// Device selects a specific input device on backends that need it
	// (Linux evdev path). Empty lets the adapter auto-select one keyboard.
	Device string
}

// Hooks are callbacks an adapter may invoke from its input loop. They must be
// fast and non-blocking: no UI, disk, network, or blocking logging.
type Hooks struct {
	OnStatus func(Status)
}

// Adapter is the shared lifecycle and control contract implemented by each
// platform backend. Start returns once setup has either succeeded (loop is
// running in the background) or failed with an actionable error. Control
// methods are safe to call from other goroutines and serialize on the input
// loop. Close stops the loop and releases hooks, grabs, and synthetic output.
type Adapter interface {
	Start(ctx context.Context, opts Options, hooks Hooks) error
	Pause(ctx context.Context) error
	Resume(ctx context.Context) error
	Restore(ctx context.Context) error
	SetTapAction(ctx context.Context, action engine.TapAction) error
	Status() Status
	Close() error
}

// DebugInfoProvider is an optional interface adapters can implement to expose
// safe internal state to the developer debug menu and `ultrakey debug`.
type DebugInfoProvider interface {
	DebugDetails() map[string]string
}

// DebugInputInjector is an optional dev-only interface for driving adapter
// input edges without physical hardware (used by automated verification).
type DebugInputInjector interface {
	DebugInjectCaps(pressed bool) error
}
