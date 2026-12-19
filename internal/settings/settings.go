// Package settings persists Ultrakey's small per-user option set atomically.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/t128n/ultrakey/internal/engine"
)

const (
	dirName  = "Ultrakey"
	fileName = "settings.json"
)

// Settings are the persisted user options. Launch at login is read from the
// OS and is deliberately not stored here.
type Settings struct {
	TapAction engine.TapAction
	Enabled   bool
}

// Default returns the shipped defaults: Escape tap, remapping enabled.
func Default() Settings {
	return Settings{TapAction: engine.TapEscape, Enabled: true}
}

// Store reads and writes settings in a per-user directory.
type Store struct {
	Dir string
}

// DefaultDir returns the per-user config directory for Ultrakey.
func DefaultDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("settings: locate user config dir: %w", err)
	}
	return filepath.Join(base, dirName), nil
}

// NewStore returns a store rooted at dir.
func NewStore(dir string) *Store { return &Store{Dir: dir} }

// Path returns the settings file path.
func (s *Store) Path() string { return filepath.Join(s.Dir, fileName) }

type wireSettings struct {
	TapAction string `json:"tap_action"`
	Enabled   bool   `json:"enabled"`
}

// Load reads settings, returning Default if the file does not exist. A
// malformed file returns an error rather than silently resetting options.
func (s *Store) Load() (Settings, error) {
	data, err := os.ReadFile(s.Path())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Default(), nil
		}
		return Settings{}, fmt.Errorf("settings: read %s: %w", s.Path(), err)
	}
	var wire wireSettings
	out := Default()
	// Pre-populate the string form so missing fields keep defaults.
	wire.TapAction = tapActionString(out.TapAction)
	wire.Enabled = out.Enabled
	if err := json.Unmarshal(data, &wire); err != nil {
		return Settings{}, fmt.Errorf("settings: parse %s: %w", s.Path(), err)
	}
	action, err := parseTapAction(wire.TapAction)
	if err != nil {
		return Settings{}, fmt.Errorf("settings: %s: %w", s.Path(), err)
	}
	out.TapAction = action
	out.Enabled = wire.Enabled
	return out, nil
}

// Save writes settings atomically: temp file in the same directory, fsync,
// rename, and cleanup on failure. Directory and files are owner-only.
func (s *Store) Save(cfg Settings) error {
	if _, err := parseTapAction(tapActionString(cfg.TapAction)); err != nil {
		return err
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return fmt.Errorf("settings: create %s: %w", s.Dir, err)
	}
	wire := wireSettings{
		TapAction: tapActionString(cfg.TapAction),
		Enabled:   cfg.Enabled,
	}
	data, err := json.MarshalIndent(wire, "", "  ")
	if err != nil {
		return fmt.Errorf("settings: encode: %w", err)
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(s.Dir, ".settings-*.tmp")
	if err != nil {
		return fmt.Errorf("settings: create temp: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil && !isWindows() {
		_ = tmp.Close()
		return fmt.Errorf("settings: chmod temp: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("settings: write temp: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("settings: sync temp: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("settings: close temp: %w", err)
	}
	if err := os.Rename(tmpName, s.Path()); err != nil {
		return fmt.Errorf("settings: replace %s: %w", s.Path(), err)
	}
	cleanup = false
	if dir, err := os.Open(s.Dir); err == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
	return nil
}

func tapActionString(action engine.TapAction) string {
	switch action {
	case engine.TapEscape:
		return "escape"
	case engine.TapCapsLock:
		return "capslock"
	default:
		return fmt.Sprintf("unknown(%d)", action)
	}
}

func parseTapAction(s string) (engine.TapAction, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "escape":
		return engine.TapEscape, nil
	case "capslock", "caps_lock", "caps-lock":
		return engine.TapCapsLock, nil
	default:
		return 0, fmt.Errorf("settings: unknown tap_action %q", s)
	}
}

// ParseTapAction parses a CLI value.
func ParseTapAction(s string) (engine.TapAction, error) { return parseTapAction(s) }

// TapActionString formats a tap action for CLI/status output.
func TapActionString(action engine.TapAction) string { return tapActionString(action) }
