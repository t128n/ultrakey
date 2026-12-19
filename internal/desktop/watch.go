package desktop

import (
	"context"
	"errors"
	"time"
)

const (
	// Fallback polling intervals used only when native directory watching is
	// unavailable or fails.
	controlPollFallback       = 25 * time.Millisecond
	controlClientPollFallback = 15 * time.Millisecond
)

var (
	errWatchUnsupported = errors.New("desktop: directory watching is not supported on this platform")
	errWatcherClosed    = errors.New("desktop: directory watcher is closed")
)

// dirWatcher blocks until a directory entry changes or ctx is done. It is not
// safe for concurrent Wait calls; Close must only be called after Wait returns.
type dirWatcher interface {
	Wait(ctx context.Context) error
	Close() error
}
