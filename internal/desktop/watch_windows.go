//go:build windows

package desktop

import (
	"context"
	"errors"

	"golang.org/x/sys/windows"
)

type dirWatcherWindows struct {
	handle     windows.Handle
	event      windows.Handle
	wakeEvent  windows.Handle
	overlapped windows.Overlapped
	buf        [4096]byte
	closed     bool
}

func newDirWatcher(dir string) (dirWatcher, error) {
	path, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return nil, err
	}
	handle, err := windows.CreateFile(
		path,
		windows.FILE_LIST_DIRECTORY,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OVERLAPPED,
		0,
	)
	if err != nil {
		return nil, err
	}
	event, err := windows.CreateEvent(nil, 0, 0, nil)
	if err != nil {
		_ = windows.CloseHandle(handle)
		return nil, err
	}
	wakeEvent, err := windows.CreateEvent(nil, 0, 0, nil)
	if err != nil {
		_ = windows.CloseHandle(event)
		_ = windows.CloseHandle(handle)
		return nil, err
	}
	return &dirWatcherWindows{handle: handle, event: event, wakeEvent: wakeEvent}, nil
}

func (w *dirWatcherWindows) Wait(ctx context.Context) error {
	if w.closed {
		return errWatcherClosed
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	w.overlapped = windows.Overlapped{HEvent: w.event}
	const mask = windows.FILE_NOTIFY_CHANGE_FILE_NAME |
		windows.FILE_NOTIFY_CHANGE_DIR_NAME |
		windows.FILE_NOTIFY_CHANGE_ATTRIBUTES |
		windows.FILE_NOTIFY_CHANGE_SIZE |
		windows.FILE_NOTIFY_CHANGE_LAST_WRITE |
		windows.FILE_NOTIFY_CHANGE_CREATION
	err := windows.ReadDirectoryChanges(
		w.handle,
		&w.buf[0],
		uint32(len(w.buf)),
		false,
		mask,
		nil,
		&w.overlapped,
		0,
	)
	if err != nil && !errors.Is(err, windows.ERROR_IO_PENDING) {
		return err
	}

	stop := context.AfterFunc(ctx, func() { _ = windows.SetEvent(w.wakeEvent) })
	defer stop()

	handles := []windows.Handle{w.event, w.wakeEvent}
	for {
		event, err := windows.WaitForMultipleObjects(handles, false, windows.INFINITE)
		if err != nil {
			_ = windows.CancelIoEx(w.handle, &w.overlapped)
			return err
		}
		switch event {
		case windows.WAIT_OBJECT_0:
			var n uint32
			if err := windows.GetOverlappedResult(w.handle, &w.overlapped, &n, false); err != nil {
				return err
			}
			return nil
		case windows.WAIT_OBJECT_0 + 1:
			if ctx.Err() != nil {
				_ = windows.CancelIoEx(w.handle, &w.overlapped)
				var n uint32
				_ = windows.GetOverlappedResult(w.handle, &w.overlapped, &n, true)
				return ctx.Err()
			}
			// Spurious wake: keep waiting on the outstanding request.
		default:
			_ = windows.CancelIoEx(w.handle, &w.overlapped)
			return errors.New("desktop: unexpected Windows wait result")
		}
	}
}

func (w *dirWatcherWindows) Close() error {
	if w.closed {
		return nil
	}
	w.closed = true
	_ = windows.CloseHandle(w.wakeEvent)
	_ = windows.CloseHandle(w.event)
	_ = windows.CloseHandle(w.handle)
	return nil
}
