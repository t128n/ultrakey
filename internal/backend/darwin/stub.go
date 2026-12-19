//go:build !darwin || !cgo

package darwin

import (
	"context"

	"github.com/t128n/ultrakey/internal/backend"
	"github.com/t128n/ultrakey/internal/engine"
)

// New returns an adapter that reports the macOS cgo backend unavailable on
// other platforms or when cgo is disabled.
func New() backend.Adapter { return unsupportedAdapter{} }

type unsupportedAdapter struct{}

func (unsupportedAdapter) unavailable() error {
	return &backend.Error{
		Kind:    backend.ErrUnsupported,
		Message: "The macOS event-tap backend requires macOS with cgo enabled.",
	}
}

func (u unsupportedAdapter) Start(context.Context, backend.Options, backend.Hooks) error {
	return u.unavailable()
}

func (unsupportedAdapter) Pause(context.Context) error { return errUnsupportedNotRunning() }

func (unsupportedAdapter) Resume(context.Context) error { return errUnsupportedNotRunning() }

func (unsupportedAdapter) Restore(context.Context) error { return errUnsupportedNotRunning() }

func (unsupportedAdapter) SetTapAction(context.Context, engine.TapAction) error {
	return errUnsupportedNotRunning()
}

func (unsupportedAdapter) Status() backend.Status {
	return backend.Status{State: backend.StateStopped}
}

func (unsupportedAdapter) Close() error { return nil }

func errUnsupportedNotRunning() error {
	return &backend.Error{Kind: backend.ErrNotRunning, Message: "Ultrakey macOS input backend is not available on this platform or build."}
}
