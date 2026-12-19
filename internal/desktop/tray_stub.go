//go:build !((darwin && cgo) || windows || linux)

package desktop

import (
	"context"
	"errors"
)

// ErrTrayUnsupported is returned on platforms/builds without a tray backend.
var ErrTrayUnsupported = errors.New("tray: unsupported on this platform or without cgo")

// RunTray does nothing when no native tray is compiled in.
func RunTray(context.Context, *Controller, bool) {}

// CanTray reports whether a native tray implementation is compiled in.
func CanTray() bool { return false }
