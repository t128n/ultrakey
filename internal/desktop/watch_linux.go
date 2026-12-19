//go:build linux

package desktop

import (
	"context"
	"errors"

	"golang.org/x/sys/unix"
)

type dirWatcherLinux struct {
	fd     int
	wake   *wakePipe
	closed bool
}

func newDirWatcher(dir string) (dirWatcher, error) {
	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	if err != nil {
		return nil, err
	}
	const mask = unix.IN_CREATE | unix.IN_MOVED_TO | unix.IN_MOVED_FROM |
		unix.IN_DELETE | unix.IN_ATTRIB | unix.IN_CLOSE_WRITE |
		unix.IN_DELETE_SELF | unix.IN_MOVE_SELF | unix.IN_ONLYDIR
	if _, err := unix.InotifyAddWatch(fd, dir, mask); err != nil {
		_ = unix.Close(fd)
		return nil, err
	}
	wake, err := newWakePipe()
	if err != nil {
		_ = unix.Close(fd)
		return nil, err
	}
	return &dirWatcherLinux{fd: fd, wake: wake}, nil
}

func (w *dirWatcherLinux) Wait(ctx context.Context) error {
	if w.closed {
		return errWatcherClosed
	}
	stop := context.AfterFunc(ctx, w.wake.wake)
	defer stop()

	fds := []unix.PollFd{
		{Fd: int32(w.fd), Events: unix.POLLIN},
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
				return errors.New("desktop: inotify watcher failed")
			}
			var buf [4096]byte
			for {
				n, err := unix.Read(w.fd, buf[:])
				if err != nil {
					if errors.Is(err, unix.EINTR) {
						continue
					}
					if errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EWOULDBLOCK) {
						break
					}
					return err
				}
				if n == 0 {
					break
				}
			}
			return nil
		}
	}
}

func (w *dirWatcherLinux) Close() error {
	if w.closed {
		return nil
	}
	w.closed = true
	w.wake.close()
	_ = unix.Close(w.fd)
	return nil
}
