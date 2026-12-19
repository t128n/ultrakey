package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/t128n/ultrakey/internal/backend"
	"github.com/t128n/ultrakey/internal/settings"
)

// DebugSnapshot is the complete headless-friendly internal state view. It is
// returned by the `debug` control action and `ultrakey debug --json`.
type DebugSnapshot struct {
	Running        bool              `json:"running"`
	Version        string            `json:"version,omitempty"`
	PID            int               `json:"pid"`
	OS             string            `json:"os"`
	Arch           string            `json:"arch"`
	WorkingDir     string            `json:"working_dir,omitempty"`
	Executable     string            `json:"executable,omitempty"`
	Args           []string          `json:"args,omitempty"`
	ConfigDir      string            `json:"config_dir,omitempty"`
	SettingsFile   string            `json:"settings_file,omitempty"`
	ControlDir     string            `json:"control_dir,omitempty"`
	InstanceLock   string            `json:"instance_lock,omitempty"`
	Settings       DebugSettings     `json:"settings"`
	Backend        DebugBackend      `json:"backend"`
	LoginItem      bool              `json:"login_item"`
	LoginItemError string            `json:"login_item_error,omitempty"`
	Permissions    map[string]bool   `json:"permissions,omitempty"`
	Wizard         DebugWizard       `json:"wizard"`
	Details        map[string]string `json:"details,omitempty"`
	Warning        string            `json:"warning,omitempty"`
}

// DebugSettings reports the active settings and where they live.
type DebugSettings struct {
	TapAction string `json:"tap_action"`
	Enabled   bool   `json:"enabled"`
	LoadError string `json:"load_error,omitempty"`
}

// DebugBackend reports controller and adapter state.
type DebugBackend struct {
	State          string `json:"state"`
	Message        string `json:"message,omitempty"`
	SetupError     string `json:"setup_error,omitempty"`
	ActionError    string `json:"action_error,omitempty"`
	Device         string `json:"device,omitempty"`
	TapAction      string `json:"tap_action,omitempty"`
	OwnedModifiers string `json:"owned_modifiers,omitempty"`
	Closed         bool   `json:"closed"`
}

// DebugWizard reports the macOS permission wizard state.
type DebugWizard struct {
	Supported bool   `json:"supported"`
	Enabled   bool   `json:"enabled"`
	Watching  bool   `json:"watching"`
	Kind      string `json:"kind,omitempty"`
}

// LocalDebugSnapshot gathers diagnostics without requiring a running instance.
func LocalDebugSnapshot(version string) DebugSnapshot {
	return localDebugSnapshot(version, nil, LoginItemEnabled)
}

func localDebugSnapshot(version string, store *settings.Store, loginEnabled func() (bool, error)) DebugSnapshot {
	snap := DebugSnapshot{
		Version: version,
		PID:     os.Getpid(),
		OS:      runtime.GOOS,
		Arch:    runtime.GOARCH,
		Args:    append([]string(nil), os.Args...),
		Backend: DebugBackend{State: "stopped"},
		Wizard:  DebugWizard{Supported: permissionWizardSupported()},
	}
	if wd, err := os.Getwd(); err == nil {
		snap.WorkingDir = wd
	}
	if exe, err := os.Executable(); err == nil {
		snap.Executable = exe
	}
	if store == nil {
		if dir, err := settings.DefaultDir(); err == nil {
			store = settings.NewStore(dir)
		}
	}
	if store != nil {
		snap.ConfigDir = store.Dir
		snap.SettingsFile = store.Path()
		snap.ControlDir = ControlDir(store.Dir)
		snap.InstanceLock = filepath.Join(store.Dir, "instance.lock")
		if cfg, err := store.Load(); err != nil {
			snap.Settings = DebugSettings{
				TapAction: settings.TapActionString(settings.Default().TapAction),
				Enabled:   false,
				LoadError: err.Error(),
			}
		} else {
			snap.Settings = DebugSettings{
				TapAction: settings.TapActionString(cfg.TapAction),
				Enabled:   cfg.Enabled,
			}
		}
	}
	if loginEnabled != nil {
		if enabled, err := loginEnabled(); err != nil {
			snap.LoginItemError = err.Error()
		} else {
			snap.LoginItem = enabled
		}
	}
	if permissionWizardSupported() {
		snap.Permissions = map[string]bool{
			"accessibility":    permissionGranted(PermissionAccessibility),
			"input_monitoring": permissionGranted(PermissionInputMonitoring),
		}
	}
	return snap
}

// DebugSnapshot returns the full live internal state for the tray debug menu
// and `ultrakey debug --json`.
func (c *Controller) DebugSnapshot() DebugSnapshot {
	c.mu.Lock()
	st := c.backendStatus
	cfg := c.cfg
	setupErr := c.setupErr
	actionErr := c.actionErr
	closed := c.closed
	watching := c.permCancel != nil
	adapter := c.adapter
	version := c.runOpts.Version
	store := c.store
	loginEnabled := c.loginEnabled
	c.mu.Unlock()

	snap := localDebugSnapshot(version, store, loginEnabled)
	snap.Running = true
	snap.Version = version
	snap.Settings = DebugSettings{
		TapAction: settings.TapActionString(cfg.TapAction),
		Enabled:   cfg.Enabled,
	}
	state := string(st.State)
	if state == "" {
		if closed {
			state = string(backend.StateStopped)
		} else {
			state = string(backend.StateStopped)
		}
	}
	snap.Backend = DebugBackend{
		State:          state,
		Message:        st.Message,
		SetupError:     setupErr,
		ActionError:    actionErr,
		Device:         st.Device,
		TapAction:      settings.TapActionString(st.TapAction),
		OwnedModifiers: st.OwnedModifiers.String(),
		Closed:         closed,
	}
	snap.Wizard = DebugWizard{
		Supported: permissionWizardSupported(),
		Enabled:   c.runOpts.EnablePermissionWizard,
		Watching:  watching,
	}
	if adapter != nil {
		if provider, ok := adapter.(backend.DebugInfoProvider); ok {
			details := provider.DebugDetails()
			if len(details) > 0 {
				snap.Details = details
			}
		}
	}
	return snap
}

// DebugText renders a compact human-readable snapshot for CLI output.
func DebugText(s DebugSnapshot) string {
	var b strings.Builder
	if s.Warning != "" {
		fmt.Fprintf(&b, "warning: %s\n", s.Warning)
	}
	fmt.Fprintf(&b, "running: %t\n", s.Running)
	fmt.Fprintf(&b, "version: %s\n", s.Version)
	fmt.Fprintf(&b, "process: pid=%d os=%s/%s\n", s.PID, s.OS, s.Arch)
	if s.Executable != "" {
		fmt.Fprintf(&b, "executable: %s\n", s.Executable)
	}
	if s.WorkingDir != "" {
		fmt.Fprintf(&b, "working_dir: %s\n", s.WorkingDir)
	}
	fmt.Fprintf(&b, "settings: tap=%s enabled=%t", s.Settings.TapAction, s.Settings.Enabled)
	if s.Settings.LoadError != "" {
		fmt.Fprintf(&b, " error=%s", s.Settings.LoadError)
	}
	b.WriteByte('\n')
	fmt.Fprintf(&b, "backend: state=%s", s.Backend.State)
	if s.Backend.Device != "" {
		fmt.Fprintf(&b, " device=%s", s.Backend.Device)
	}
	if s.Backend.TapAction != "" {
		fmt.Fprintf(&b, " tap=%s", s.Backend.TapAction)
	}
	if s.Backend.OwnedModifiers != "" {
		fmt.Fprintf(&b, " owned=%s", s.Backend.OwnedModifiers)
	}
	b.WriteByte('\n')
	if s.Backend.Message != "" {
		fmt.Fprintf(&b, "backend_message: %s\n", s.Backend.Message)
	}
	if s.Backend.SetupError != "" {
		fmt.Fprintf(&b, "setup_error: %s\n", s.Backend.SetupError)
	}
	if s.Backend.ActionError != "" {
		fmt.Fprintf(&b, "action_error: %s\n", s.Backend.ActionError)
	}
	fmt.Fprintf(&b, "login_item: %t", s.LoginItem)
	if s.LoginItemError != "" {
		fmt.Fprintf(&b, " error=%s", s.LoginItemError)
	}
	b.WriteByte('\n')
	if len(s.Permissions) > 0 {
		keys := make([]string, 0, len(s.Permissions))
		for k := range s.Permissions {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(&b, "permission.%s: %t\n", k, s.Permissions[k])
		}
	}
	fmt.Fprintf(&b, "wizard: supported=%t enabled=%t watching=%t", s.Wizard.Supported, s.Wizard.Enabled, s.Wizard.Watching)
	if s.Wizard.Kind != "" {
		fmt.Fprintf(&b, " kind=%s", s.Wizard.Kind)
	}
	b.WriteByte('\n')
	if s.ConfigDir != "" {
		fmt.Fprintf(&b, "config_dir: %s\n", s.ConfigDir)
	}
	if s.SettingsFile != "" {
		fmt.Fprintf(&b, "settings_file: %s\n", s.SettingsFile)
	}
	if s.ControlDir != "" {
		fmt.Fprintf(&b, "control_dir: %s\n", s.ControlDir)
	}
	if s.InstanceLock != "" {
		fmt.Fprintf(&b, "instance_lock: %s\n", s.InstanceLock)
	}
	if len(s.Details) > 0 {
		keys := make([]string, 0, len(s.Details))
		for k := range s.Details {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(&b, "detail.%s: %s\n", k, s.Details[k])
		}
	}
	return b.String()
}
