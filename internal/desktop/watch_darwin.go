//go:build darwin

package desktop

import (
	"context"
	"errors"

	"golang.org/x/sys/unix"
)

type dirWatcherDarwin struct {
	kq     int
	dirfd  int
	wake   *wakePipe
	closed bool
}

func newDirWatcher(dir string) (dirWatcher, error) {
	kq, err := unix.Kqueue()
	if err != nil {
		return nil, err
	}
	dirfd, err := unix.Open(dir, unix.O_EVTONLY|unix.O_CLOEXEC, 0)
	if err != nil {
		_ = unix.Close(kq)
		return nil, err
	}
	change := unix.Kevent_t{
		Ident:  uint64(dirfd),
		Filter: unix.EVFILT_VNODE,
		Flags:  unix.EV_ADD | unix.EV_CLEAR,
		Fflags: unix.NOTE_WRITE | unix.NOTE_EXTEND | unix.NOTE_ATTRIB |
			unix.NOTE_LINK | unix.NOTE_RENAME | unix.NOTE_DELETE,
	}
	if _, err := unix.Kevent(kq, []unix.Kevent_t{change}, nil, nil); err != nil {
		_ = unix.Close(dirfd)
		_ = unix.Close(kq)
		return nil, err
	}
	wake, err := newWakePipe()
	if err != nil {
		_ = unix.Close(dirfd)
		_ = unix.Close(kq)
		return nil, err
	}
	return &dirWatcherDarwin{kq: kq, dirfd: dirfd, wake: wake}, nil
}

func (w *dirWatcherDarwin) Wait(ctx context.Context) error {
	if w.closed {
		return errWatcherClosed
	}
	stop := context.AfterFunc(ctx, w.wake.wake)
	defer stop()

	fds := []unix.PollFd{
		{Fd: int32(w.kq), Events: unix.POLLIN},
		{Fd: int32(w.wake.fd()), Events: unix.POLLIN},
	}
	for {
		fds[0].Revents = 0
		fds[1].Revents = 0
		n, err := unix.Poll(fds, -1)
		if err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}
			return err
		}
		if n == 0 {
			continue
		}
		if fds[1].Revents != 0 {
			w.wake.drain()
			if ctx.Err() != nil {
				return ctx.Err()
			}
			continue
		}
		if fds[0].Revents != 0 {
			if fds[0].Revents&(unix.POLLERR|unix.POLLHUP|unix.POLLNVAL) != 0 && fds[0].Revents&unix.POLLIN == 0 {
				return errors.New("desktop: kqueue watcher failed")
			}
			events := make([]unix.Kevent_t, 8)
			for {
				n, err := unix.Kevent(w.kq, nil, events, &unix.Timespec{})
				if err != nil {
					if errors.Is(err, unix.EINTR) {
						continue
					}
					return err
				}
				if n == 0 {
					break
				}
				for i := 0; i < n; i++ {
					if events[i].Flags&unix.EV_ERROR != 0 {
						return errors.New("desktop: kqueue watcher reported an error event")
					}
				}
				if n < len(events) {
					break
				}
			}
			return nil
		}
	}
}

func (w *dirWatcherDarwin) Close() error {
	if w.closed {
		return nil
	}
	w.closed = true
	w.wake.close()
	_ = unix.Close(w.dirfd)
	_ = unix.Close(w.kq)
	return nil
}
