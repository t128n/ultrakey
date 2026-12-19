//go:build darwin && !cgo

package desktop

import "fmt"

// LoginItemEnabled is unavailable when cgo is disabled.
func LoginItemEnabled() (bool, error) {
	return false, fmt.Errorf("autostart: ServiceManagement requires cgo")
}

// SetLoginItem is unavailable when cgo is disabled.
func SetLoginItem(bool) error {
	return fmt.Errorf("autostart: ServiceManagement requires cgo")
}
