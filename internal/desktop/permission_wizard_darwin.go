//go:build darwin && cgo

package desktop

/*
#cgo darwin CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework Cocoa -framework ApplicationServices
#include <ApplicationServices/ApplicationServices.h>

void uk_wizard_show(int kind);
void uk_wizard_hide(void);
*/
import "C"

import (
	"errors"

	"github.com/t128n/ultrakey/internal/backend"
)

func permissionWizardSupported() bool { return true }

func showPermissionWizard(kind PermissionKind) {
	C.uk_wizard_show(C.int(kind))
}

func hidePermissionWizard() {
	C.uk_wizard_hide()
}

func permissionGranted(kind PermissionKind) bool {
	switch kind {
	case PermissionAccessibility:
		return C.AXIsProcessTrusted() != 0
	case PermissionInputMonitoring:
		return bool(C.CGPreflightListenEventAccess())
	default:
		return false
	}
}

func permissionKindForError(err error) (PermissionKind, bool) {
	if !errors.Is(err, backend.ErrPermission) {
		return 0, false
	}
	if C.AXIsProcessTrusted() == 0 {
		return PermissionAccessibility, true
	}
	return PermissionInputMonitoring, true
}
