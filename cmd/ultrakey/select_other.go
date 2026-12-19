//go:build !((darwin && cgo) || windows || linux)

package main

import (
	"context"

	"github.com/t128n/ultrakey/internal/backend"
	"github.com/t128n/ultrakey/internal/engine"
)

type unsupportedAdapter struct{}

func newAdapter() backend.Adapter { return unsupportedAdapter{} }

func (unsupportedAdapter) Start(context.Context, backend.Options, backend.Hooks) error {
	return backend.SetupError(backend.ErrUnsupported, "Ultrakey does not support this platform or was built without cgo.")
}
func (unsupportedAdapter) Pause(context.Context) error   { return backend.ErrUnsupported }
func (unsupportedAdapter) Resume(context.Context) error  { return backend.ErrUnsupported }
func (unsupportedAdapter) Restore(context.Context) error { return backend.ErrUnsupported }
func (unsupportedAdapter) SetTapAction(context.Context, engine.TapAction) error {
	return backend.ErrUnsupported
}
func (unsupportedAdapter) Status() backend.Status { return backend.Status{} }
func (unsupportedAdapter) Close() error           { return nil }
