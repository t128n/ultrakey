//go:build windows

package windows

import "fmt"

// DebugDetails exposes adapter internals to the developer debug menu and
// `ultrakey debug --json`.
func (a *adapter) DebugDetails() map[string]string {
	a.mu.Lock()
	defer a.mu.Unlock()
	lifecycleName := map[lifecycle]string{
		lifeNew:      "new",
		lifeStarting: "starting",
		lifeRunning:  "running",
		lifeClosed:   "closed",
	}[a.state]
	if lifecycleName == "" {
		lifecycleName = fmt.Sprintf("state(%d)", a.state)
	}
	return map[string]string{
		"backend":           "windows-wh-keyboard-ll",
		"lifecycle":         lifecycleName,
		"hwnd":              fmt.Sprintf("0x%x", a.hwnd),
		"thread_id":         fmt.Sprintf("%d", a.threadID),
		"output_tag":        fmt.Sprintf("0x%x", a.outputTag),
		"status_state":      string(a.status.State),
		"owned_modifiers":   a.status.OwnedModifiers.String(),
		"status_tap_action": fmt.Sprintf("%d", a.status.TapAction),
	}
}
