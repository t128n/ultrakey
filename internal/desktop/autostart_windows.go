//go:build windows

package desktop

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows/registry"
)

const (
	runKeyPath   = `Software\Microsoft\Windows\CurrentVersion\Run`
	runValueName = "Ultrakey"
)

// LoginItemEnabled reads the per-user Run entry from the registry.
func LoginItemEnabled() (bool, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.QUERY_VALUE)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("autostart: open Run key: %w", err)
	}
	defer key.Close()
	_, _, err = key.GetStringValue(runValueName)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("autostart: read Run value: %w", err)
	}
	return true, nil
}

// SetLoginItem writes or removes the per-user Run entry.
func SetLoginItem(enabled bool) error {
	key, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		if !enabled {
			if errors.Is(err, registry.ErrNotExist) {
				return nil
			}
		}
		return fmt.Errorf("autostart: open Run key: %w", err)
	}
	defer key.Close()
	if !enabled {
		if err := key.DeleteValue(runValueName); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return fmt.Errorf("autostart: remove Run value: %w", err)
		}
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("autostart: locate executable: %w", err)
	}
	if err := key.SetStringValue(runValueName, quoteWindowsRun(exe)); err != nil {
		return fmt.Errorf("autostart: set Run value: %w", err)
	}
	return nil
}
