//go:build darwin || linux

package desktop

import (
	"sync"

	"golang.org/x/sys/unix"
)

// wakePipe is a non-blocking self-pipe used to interrupt a blocking poll when
// a context is cancelled.
type wakePipe struct {
	mu     sync.Mutex
	r, w   int
	closed bool
}

func newWakePipe() (*wakePipe, error) {
	var fds [2]int
	if err := unix.Pipe(fds[:]); err != nil {
		return nil, err
	}
	if err := unix.SetNonblock(fds[0], true); err != nil {
		unix.Close(fds[0])
		unix.Close(fds[1])
		return nil, err
	}
	if err := unix.SetNonblock(fds[1], true); err != nil {
		unix.Close(fds[0])
		unix.Close(fds[1])
		return nil, err
	}
	return &wakePipe{r: fds[0], w: fds[1]}, nil
}

func (p *wakePipe) fd() int { return p.r }

func (p *wakePipe) wake() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return
	}
	_, _ = unix.Write(p.w, []byte{1})
}

func (p *wakePipe) drain() {
	var buf [64]byte
	for {
		n, err := unix.Read(p.r, buf[:])
		if n <= 0 || err != nil {
			return
		}
	}
}

func (p *wakePipe) close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return
	}
	p.closed = true
	_ = unix.Close(p.r)
	_ = unix.Close(p.w)
}
