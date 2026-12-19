package desktop

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestInstanceLockExcludesSecondInstance(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config", "instance.lock")
	first, err := AcquireInstanceLock(path)
	if err != nil {
		t.Fatalf("first AcquireInstanceLock: %v", err)
	}
	if second, err := AcquireInstanceLock(path); !errors.Is(err, ErrAlreadyRunning) {
		if second != nil {
			_ = second.Release()
		}
		t.Fatalf("second AcquireInstanceLock = %v, want ErrAlreadyRunning", err)
	}
	if err := first.Release(); err != nil {
		t.Fatalf("Release: %v", err)
	}
	third, err := AcquireInstanceLock(path)
	if err != nil {
		t.Fatalf("Acquire after release: %v", err)
	}
	_ = third.Release()
}
