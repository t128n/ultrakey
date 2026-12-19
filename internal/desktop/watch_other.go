//go:build !darwin && !linux && !windows

package desktop

func newDirWatcher(string) (dirWatcher, error) {
	return nil, errWatchUnsupported
}
