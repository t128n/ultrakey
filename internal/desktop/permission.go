package desktop

// PermissionKind identifies a macOS privacy pane that requires the user to add
// and enable the app.
type PermissionKind int

const (
	PermissionAccessibility PermissionKind = iota
	PermissionInputMonitoring
)
