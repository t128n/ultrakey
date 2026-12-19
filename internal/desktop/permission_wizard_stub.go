//go:build !(darwin && cgo)

package desktop

func permissionWizardSupported() bool { return false }

func showPermissionWizard(PermissionKind) {}

func hidePermissionWizard() {}

func permissionGranted(PermissionKind) bool { return false }

func permissionKindForError(error) (PermissionKind, bool) { return 0, false }
