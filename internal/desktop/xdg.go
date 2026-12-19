package desktop

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func xdgAutostartEnabled(path string) (bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("autostart: read %s: %w", path, err)
	}
	hidden := false
	gnomeEnabled := true
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch strings.TrimSpace(key) {
		case "Hidden":
			hidden = strings.EqualFold(strings.TrimSpace(value), "true")
		case "X-GNOME-Autostart-enabled":
			gnomeEnabled = !strings.EqualFold(strings.TrimSpace(value), "false")
		}
	}
	return !hidden && gnomeEnabled, nil
}

func xdgSetAutostart(path, exe string, enabled bool) error {
	if !enabled {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("autostart: remove %s: %w", path, err)
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("autostart: create dir: %w", err)
	}
	content := fmt.Sprintf("[Desktop Entry]\nType=Application\nName=Ultrakey\nComment=Hold Caps Lock for a shortcut modifier chord\nExec=%s\nHidden=false\nX-GNOME-Autostart-enabled=true\n", xdgExecQuote(exe))
	tmp, err := os.CreateTemp(filepath.Dir(path), ".ultrakey-*.tmp")
	if err != nil {
		return fmt.Errorf("autostart: create temp: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.WriteString(content); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("autostart: write temp: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("autostart: close temp: %w", err)
	}
	_ = os.Chmod(tmpName, 0o644)
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("autostart: replace %s: %w", path, err)
	}
	cleanup = false
	return nil
}

// xdgExecQuote quotes one Exec argument per the Desktop Entry specification.
func xdgExecQuote(arg string) string {
	var b strings.Builder
	for _, r := range arg {
		switch r {
		case '"', '`', '$', '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '%':
			b.WriteString("%%")
		default:
			b.WriteRune(r)
		}
	}
	return `"` + b.String() + `"`
}
