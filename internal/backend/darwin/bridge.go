//go:build darwin && cgo

package darwin

/*
#cgo LDFLAGS: -framework ApplicationServices -framework CoreGraphics -framework CoreFoundation -framework IOKit
#include "bridge.h"
*/
import "C"

import "unsafe"

//export ukGoTapEvent
func ukGoTapEvent(tapID C.int64_t, evType C.uint32_t, keycode C.uint16_t, flags C.uint64_t, autorepeat C.int32_t, userData C.int64_t, sourceState C.int32_t, event unsafe.Pointer) C.int32_t {
	v, ok := sessions.Load(int64(tapID))
	if !ok {
		return C.int32_t(actionPass)
	}
	a := v.(*adapter)
	raw := rawEvent{
		evType:      uint32(evType),
		keycode:     uint16(keycode),
		flags:       uint64(flags),
		autorepeat:  autorepeat != 0,
		userData:    int64(userData),
		sourceState: int32(sourceState),
	}
	return C.int32_t(a.handleTapEvent(raw, event))
}

//export ukGoTapDisabled
func ukGoTapDisabled(tapID C.int64_t, evType C.uint32_t) {
	v, ok := sessions.Load(int64(tapID))
	if !ok {
		return
	}
	a := v.(*adapter)
	a.handleTapDisabled(uint32(evType))
}

//export ukGoHIDDevicesChanged
func ukGoHIDDevicesChanged(tapID C.int64_t) {
	v, ok := sessions.Load(int64(tapID))
	if !ok {
		return
	}
	a := v.(*adapter)
	a.handleHIDDevicesChanged()
}
