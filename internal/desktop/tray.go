//go:build (darwin && cgo) || windows || linux

package desktop

import (
	"context"
	"fmt"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"fyne.io/systray"

	"github.com/t128n/ultrakey/assets"
	"github.com/t128n/ultrakey/internal/engine"
)

// RunTray runs the native tray/menu bar menu and blocks until Quit or context
// cancellation. The menu exposes only status, Pause/Resume (Retry on setup
// error), Tap action, Launch at login, and Quit.
func RunTray(ctx context.Context, ctrl *Controller, devMode bool) {
	var (
		statusItem *systray.MenuItem
		pauseItem  *systray.MenuItem
		escapeItem *systray.MenuItem
		capsItem   *systray.MenuItem
		loginItem  *systray.MenuItem
		quitItem   *systray.MenuItem
		devItems   []*systray.MenuItem
		refreshMu  sync.Mutex
	)
	debugLabels := []string{
		"State", "Backend", "Engine", "Permissions", "Wizard", "Settings",
		"Login", "Device", "Message", "Process", "Config", "Control", "Details",
	}
	refresh := func() {
		refreshMu.Lock()
		defer refreshMu.Unlock()
		view := ctrl.Status()
		if statusItem == nil {
			return
		}
		var title, tooltip string
		switch view.State {
		case "running":
			title = "Running"
			tooltip = "Ultrakey is remapping Caps Lock"
		case "paused":
			title = "Paused"
			tooltip = "Ultrakey is paused; keyboard works normally"
		case "error":
			title = view.Message
			if title == "" {
				title = "Setup required"
			}
			tooltip = title
		default:
			title = "Stopped"
			tooltip = "Ultrakey is not running"
		}
		if view.Message != "" && (view.State == "running" || view.State == "paused") {
			title = view.Message
			tooltip = view.Message
		}
		statusItem.SetTitle(title)
		statusItem.SetTooltip(tooltip)

		if pauseItem != nil {
			pauseItem.SetTitle(pauseTitle(view.State))
			if view.State == "stopped" {
				pauseItem.Hide()
			} else {
				pauseItem.Show()
			}
		}
		if escapeItem != nil {
			if view.TapAction == "escape" {
				escapeItem.Check()
			} else {
				escapeItem.Uncheck()
			}
		}
		if capsItem != nil {
			capsItem.Show()
			capsItem.SetTitle("Caps Lock")
			if view.TapAction == "capslock" {
				capsItem.Check()
			} else {
				capsItem.Uncheck()
			}
		}
		if loginItem != nil {
			if view.LoginItem {
				loginItem.Check()
			} else {
				loginItem.Uncheck()
			}
			if view.LoginItemError != "" {
				loginItem.SetTooltip(view.LoginItemError)
			} else {
				loginItem.SetTooltip("Start Ultrakey when you log in")
			}
		}
		if len(devItems) > 0 {
			lines := debugMenuLines(ctrl.DebugSnapshot())
			for i, item := range devItems {
				if i < len(lines) {
					item.SetTitle(lines[i])
				}
			}
		}
	}
	onReady := func() {
		switch runtime.GOOS {
		case "darwin":
			systray.SetTemplateIcon(assets.IconTemplatePNG, assets.IconPNG)
		case "windows":
			systray.SetIcon(assets.IconICO)
		default:
			systray.SetIcon(assets.IconPNG)
		}
		systray.SetTooltip("Ultrakey")

		statusItem = systray.AddMenuItem("Ultrakey", "Ultrakey status")
		statusItem.Disable()
		pauseItem = systray.AddMenuItem("Pause", "Pause or resume Caps Lock remapping")
		systray.AddSeparator()
		tapRoot := systray.AddMenuItem("Tap action", "Action sent when Caps Lock is tapped alone")
		escapeItem = tapRoot.AddSubMenuItemCheckbox("Escape", "Send Escape when Caps Lock is tapped alone", true)
		capsItem = tapRoot.AddSubMenuItemCheckbox("Caps Lock", "Toggle Caps Lock when Caps Lock is tapped alone", false)
		loginItem = systray.AddMenuItemCheckbox("Launch at login", "Start Ultrakey when you log in", false)
		if devMode {
			systray.AddSeparator()
			devRoot := systray.AddMenuItem("Developer", "Live debug internals")
			for _, label := range debugLabels {
				item := devRoot.AddSubMenuItem(label, "")
				item.Disable()
				devItems = append(devItems, item)
			}
		}
		systray.AddSeparator()
		quitItem = systray.AddMenuItem("Quit", "Quit Ultrakey")

		go func() {
			var tick <-chan time.Time
			if devMode {
				ticker := time.NewTicker(500 * time.Millisecond)
				defer ticker.Stop()
				tick = ticker.C
			}
			for {
				select {
				case <-ctx.Done():
					return
				case <-ctrl.Updates():
					refresh()
				case <-tick:
					refresh()
				}
			}
		}()

		handle := func(item *systray.MenuItem, fn func(context.Context) error) {
			go func() {
				for {
					select {
					case <-ctx.Done():
						return
					case _, ok := <-item.ClickedCh:
						if !ok {
							return
						}
						go func() { _ = fn(ctx) }()
					}
				}
			}()
		}
		handle(pauseItem, func(c context.Context) error {
			view := ctrl.Status()
			if view.State == "paused" {
				return ctrl.Resume(c)
			}
			if view.State == "error" {
				return ctrl.Resume(c)
			}
			return ctrl.Pause(c)
		})
		handle(escapeItem, func(c context.Context) error {
			return ctrl.SetTapAction(c, engine.TapEscape)
		})
		handle(capsItem, func(c context.Context) error {
			return ctrl.SetTapAction(c, engine.TapCapsLock)
		})
		handle(loginItem, func(c context.Context) error {
			view := ctrl.Status()
			return ctrl.SetLoginItem(!view.LoginItem)
		})
		handle(quitItem, func(c context.Context) error {
			_ = ctrl.Close()
			systray.Quit()
			return nil
		})

		refresh()
		go func() {
			<-ctx.Done()
			_ = ctrl.Close()
			systray.Quit()
		}()
	}

	systray.Run(onReady, func() {})
}

func pauseTitle(state string) string {
	switch state {
	case "running":
		return "Pause"
	case "error":
		return "Retry"
	default:
		return "Resume"
	}
}

func debugMenuLines(snap DebugSnapshot) []string {
	state := snap.Backend.State
	if snap.Backend.Closed {
		state = "stopped"
	}
	backendLine := "Backend: " + state
	if snap.Backend.OwnedModifiers != "" {
		backendLine += ", owned " + snap.Backend.OwnedModifiers
	}
	engineState := valueOrNone(snap.Details["engine_state"])
	engineOwned := valueOrNone(snap.Details["engine_owned"])
	engineLine := fmt.Sprintf("Engine: state %s, owned %s", engineState, engineOwned)
	if tap := snap.Details["event_tap_active"]; tap != "" {
		engineLine += ", event tap " + tap
	}
	permLine := "Permissions: n/a"
	if len(snap.Permissions) > 0 {
		permLine = fmt.Sprintf("Permissions: Accessibility %t, Input Monitoring %t",
			snap.Permissions["accessibility"], snap.Permissions["input_monitoring"])
	}
	wizard := "unsupported"
	if snap.Wizard.Supported {
		switch {
		case snap.Wizard.Watching:
			wizard = "watching"
		case snap.Wizard.Enabled:
			wizard = "enabled"
		default:
			wizard = "disabled"
		}
	}
	settingsLine := fmt.Sprintf("Settings: tap %s, enabled %t", snap.Settings.TapAction, snap.Settings.Enabled)
	if snap.Settings.LoadError != "" {
		settingsLine += ", load error " + snap.Settings.LoadError
	}
	loginLine := fmt.Sprintf("Login: %t", snap.LoginItem)
	if snap.LoginItemError != "" {
		loginLine += ", " + snap.LoginItemError
	}
	message := snap.Backend.Message
	for _, extra := range []string{snap.Backend.SetupError, snap.Backend.ActionError} {
		if extra != "" && extra != message {
			if message == "" {
				message = extra
			} else {
				message += "; " + extra
			}
		}
	}
	details := make([]string, 0, len(snap.Details))
	for k := range snap.Details {
		if k == "engine_state" || k == "engine_owned" || k == "event_tap_active" {
			continue
		}
		details = append(details, k+"="+snap.Details[k])
	}
	sort.Strings(details)
	if len(details) == 0 {
		details = []string{"none"}
	}
	return []string{
		"State: " + state,
		backendLine,
		engineLine,
		permLine,
		"Wizard: " + wizard,
		settingsLine,
		loginLine,
		"Device: " + valueOrNone(snap.Backend.Device),
		"Message: " + valueOrNone(message),
		fmt.Sprintf("Process: pid %d, %s/%s, %s", snap.PID, snap.OS, snap.Arch, valueOrNone(snap.Version)),
		"Config: " + valueOrNone(snap.ConfigDir),
		"Control: " + valueOrNone(snap.ControlDir),
		"Details: " + strings.Join(details, ", "),
	}
}

func valueOrNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}

// CanTray reports whether a native tray implementation is compiled in.
func CanTray() bool { return true }
