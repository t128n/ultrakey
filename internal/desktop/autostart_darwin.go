//go:build darwin && cgo

package desktop

/*
#cgo LDFLAGS: -framework ServiceManagement -framework Foundation
#include <stdbool.h>
#include <stddef.h>

int uk_login_status(void);
int uk_login_set(int enable, char *errbuf, size_t errlen);
*/
import "C"

import (
	"fmt"
	"unsafe"
)

// LoginItemEnabled reads SMAppService.mainAppService status.
func LoginItemEnabled() (bool, error) {
	switch status := int(C.uk_login_status()); status {
	case 0:
		return false, nil
	case 1:
		return true, nil
	case 2:
		return false, fmt.Errorf("Launch at login requires approval in System Settings > General > Login Items")
	default:
		return false, fmt.Errorf("autostart: could not read login item status")
	}
}

// SetLoginItem registers or unregisters SMAppService.mainAppService.
func SetLoginItem(enabled bool) error {
	var flag C.int
	if enabled {
		flag = 1
	}
	buf := make([]byte, 512)
	rc := C.uk_login_set(flag, (*C.char)(unsafe.Pointer(&buf[0])), C.size_t(len(buf)))
	if rc == 0 {
		if enabled {
			if status := int(C.uk_login_status()); status == 2 {
				return fmt.Errorf("Launch at login requires approval in System Settings > General > Login Items")
			}
		}
		return nil
	}
	msg := cString(buf)
	if msg == "" {
		msg = "autostart: SMAppService request failed"
	}
	return fmt.Errorf("%s", msg)
}

func cString(buf []byte) string {
	for i, b := range buf {
		if b == 0 {
			return string(buf[:i])
		}
	}
	return ""
}
