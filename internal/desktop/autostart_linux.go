//go:build linux

package desktop

import (
	"fmt"
	"os"
	"path/filepath"
)

const autostartFileName = "ultrakey.desktop"

// LoginItemEnabled reads the XDG autostart entry state from disk.
func LoginItemEnabled() (bool, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return false, fmt.Errorf("autostart: locate config dir: %w", err)
	}
	return xdgAutostartEnabled(filepath.Join(dir, "autostart", autostartFileName))
}

// SetLoginItem creates or removes the XDG autostart entry.
func SetLoginItem(enabled bool) error {
	dir, err := os.UserConfigDir()
	if err != nil {
		return fmt.Errorf("autostart: locate config dir: %w", err)
	}
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("autostart: locate executable: %w", err)
	}
	path := filepath.Join(dir, "autostart", autostartFileName)
	return xdgSetAutostart(path, exe, enabled)
}
