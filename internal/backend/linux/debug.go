//go:build linux && (amd64 || arm64 || riscv64 || loong64)

package linux

import "fmt"

// DebugDetails exposes adapter internals to the developer debug menu and
// `ultrakey debug --json`.
func (a *adapter) DebugDetails() map[string]string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return map[string]string{
		"backend":         "linux-evdev-uinput",
		"started":         fmt.Sprintf("%t", a.started),
		"closed":          fmt.Sprintf("%t", a.closed),
		"status_state":    string(a.status.State),
		"owned_modifiers": a.status.OwnedModifiers.String(),
		"device":          a.status.Device,
	}
}
