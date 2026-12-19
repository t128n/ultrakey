package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/t128n/ultrakey/internal/settings"
)

// stopRunning stops a previously started dev instance so the rebuilt app can
// launch cleanly. It uses the per-user instance lock PID and only targets a
// process whose command line looks like Ultrakey.
func stopRunning() error {
	dir, err := settings.DefaultDir()
	if err != nil {
		return nil
	}
	lockPath := filepath.Join(dir, "instance.lock")
	data, err := os.ReadFile(lockPath)
	if err != nil {
		return nil
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid <= 0 || !processAlive(pid) || !isUltrakeyProcess(pid) {
		return nil
	}
	fmt.Printf("Stopping running Ultrakey (pid %d)\n", pid)
	if err := terminateProcess(pid); err != nil {
		return fmt.Errorf("stop running Ultrakey: %w", err)
	}
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if !processAlive(pid) {
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	_ = killProcess(pid)
	deadline = time.Now().Add(1 * time.Second)
	for time.Now().Before(deadline) {
		if !processAlive(pid) {
			return nil
		}
		time.Sleep(25 * time.Millisecond)
	}
	return fmt.Errorf("could not stop running Ultrakey (pid %d)", pid)
}
