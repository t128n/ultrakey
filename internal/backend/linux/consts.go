//go:build linux && (amd64 || arm64 || riscv64 || loong64)

package linux

import (
	"encoding/binary"
	"fmt"

	"github.com/t128n/ultrakey/internal/engine"
)

// Linux input subsystem constants from <linux/input-event-codes.h> and
// <linux/input.h>. They are defined here because golang.org/x/sys/unix does
// not export the evdev/uinput ioctl or key code definitions.
const (
	evSyn = 0x00
	evKey = 0x01
	evRel = 0x02
	evAbs = 0x03
	evMsc = 0x04
	evLed = 0x11
	evRep = 0x14

	evMax  = 0x1f
	mscMax = 0x07
	ledMax = 0x0f
	keyMax = 0x2ff

	synReport  = 0x00
	synDropped = 0x03

	// Key codes from <linux/input-event-codes.h>.
	keyEsc        = 1
	keyQ          = 16
	keyP          = 25
	keyEnter      = 28
	keyLeftCtrl   = 29
	keyA          = 30
	keyL          = 38
	keyLeftShift  = 42
	keyZ          = 44
	keyB          = 48
	keyM          = 50
	keyRightShift = 54
	keyLeftAlt    = 56
	keySpace      = 57
	keyCapsLock   = 58
	keyRightCtrl  = 97
	keyRightAlt   = 100
	keyLeftMeta   = 125
	keyRightMeta  = 126

	// Bitmap lengths in bytes (native unsigned long word padding included for
	// the ioctl bitmaps; key is BITS_TO_LONGS(KEY_CNT)*8 = 12*8 = 96).
	smallBitmapLen = 8
	keyBitmapLen   = 96

	// inputEventSize is sizeof(struct input_event) on 64-bit Linux:
	// struct timeval { __kernel_time64_t tv_sec, tv_usec; } (16 bytes) followed
	// by __u16 type, __u16 code, __s32 value (8 bytes).
	inputEventSize = 24

	// uinputMaxNameSize is UINPUT_MAX_NAME_SIZE from <linux/uinput.h>.
	uinputMaxNameSize = 80

	// uinputSetupSize is sizeof(struct uinput_setup) on 64-bit Linux:
	// struct input_id id (4 * __u16 = 8), char name[80], __u32 ff_effects_max
	// (4), with 4-byte alignment, giving 92 bytes.
	uinputSetupSize = 92

	virtualDeviceName = "Ultrakey Virtual Keyboard"
)

// _IOC encoding for asm-generic ioctl (amd64, arm64, riscv64, loong64).
const (
	iocNRBits   = 8
	iocTypeBits = 8
	iocSizeBits = 14
	iocDirBits  = 2

	iocNRShift   = 0
	iocTypeShift = iocNRBits
	iocSizeShift = iocTypeShift + iocTypeBits
	iocDirShift  = iocSizeShift + iocSizeBits

	iocRead  = 2
	iocWrite = 1

	evdevIoctlBase  = 'E'
	uinputIoctlBase = 'U'

	uiNrDevCreate  = 0x01
	uiNrDevDestroy = 0x02
	uiNrDevSetup   = 0x03
	uiNrGetSysname = 0x2c // decimal 44

	uiNrSetEvBit  = 100
	uiNrSetKeyBit = 101
	uiNrSetMscBit = 104
	uiNrSetLedBit = 105
)

func ioctlNumber(dir, typ, nr, size uintptr) uintptr {
	return (dir << iocDirShift) |
		(size << iocSizeShift) |
		(typ << iocTypeShift) |
		(nr << iocNRShift)
}

// evdev ioctls.
func eviocGNameReq(length uintptr) uintptr {
	return ioctlNumber(iocRead, evdevIoctlBase, 0x06, length)
}

func eviocGIDReq() uintptr {
	return ioctlNumber(iocRead, evdevIoctlBase, 0x02, 8)
}

func eviocGKeyReq(length uintptr) uintptr {
	return ioctlNumber(iocRead, evdevIoctlBase, 0x18, length)
}

func eviocGBitReq(ev uintptr, length uintptr) uintptr {
	return ioctlNumber(iocRead, evdevIoctlBase, 0x20+ev, length)
}

func eviocGrabReq() uintptr {
	return ioctlNumber(iocWrite, evdevIoctlBase, 0x90, 4)
}

// uinput ioctls.
func uiDevCreateReq() uintptr {
	return ioctlNumber(0, uinputIoctlBase, uiNrDevCreate, 0)
}

func uiDevDestroyReq() uintptr {
	return ioctlNumber(0, uinputIoctlBase, uiNrDevDestroy, 0)
}

func uiDevSetupReq() uintptr {
	return ioctlNumber(iocWrite, uinputIoctlBase, uiNrDevSetup, uinputSetupSize)
}

func uiGetSysnameReq(length uintptr) uintptr {
	return ioctlNumber(iocRead, uinputIoctlBase, uiNrGetSysname, length)
}

func uiSetBitReq(nr uintptr) uintptr {
	return ioctlNumber(iocWrite, uinputIoctlBase, nr, 4)
}

// inputEvent mirrors struct input_event on 64-bit Linux.
type inputEvent struct {
	Sec   int64
	Usec  int64
	Type  uint16
	Code  uint16
	Value int32
}

func (e inputEvent) marshal(buf []byte) {
	binary.NativeEndian.PutUint64(buf[0:8], uint64(e.Sec))
	binary.NativeEndian.PutUint64(buf[8:16], uint64(e.Usec))
	binary.NativeEndian.PutUint16(buf[16:18], e.Type)
	binary.NativeEndian.PutUint16(buf[18:20], e.Code)
	binary.NativeEndian.PutUint32(buf[20:24], uint32(e.Value))
}

func decodeInputEvent(buf []byte) inputEvent {
	return inputEvent{
		Sec:   int64(binary.NativeEndian.Uint64(buf[0:8])),
		Usec:  int64(binary.NativeEndian.Uint64(buf[8:16])),
		Type:  binary.NativeEndian.Uint16(buf[16:18]),
		Code:  binary.NativeEndian.Uint16(buf[18:20]),
		Value: int32(binary.NativeEndian.Uint32(buf[20:24])),
	}
}

// inputID mirrors struct input_id.
type inputID struct {
	Bustype uint16
	Vendor  uint16
	Product uint16
	Version uint16
}

func decodeInputID(buf []byte) inputID {
	return inputID{
		Bustype: binary.NativeEndian.Uint16(buf[0:2]),
		Vendor:  binary.NativeEndian.Uint16(buf[2:4]),
		Product: binary.NativeEndian.Uint16(buf[4:6]),
		Version: binary.NativeEndian.Uint16(buf[6:8]),
	}
}

// uinputSetup mirrors struct uinput_setup and encodes it natively.
type uinputSetup struct {
	ID           inputID
	Name         [uinputMaxNameSize]byte
	FFEffectsMax uint32
}

func (s uinputSetup) marshal() [uinputSetupSize]byte {
	var buf [uinputSetupSize]byte
	binary.NativeEndian.PutUint16(buf[0:2], s.ID.Bustype)
	binary.NativeEndian.PutUint16(buf[2:4], s.ID.Vendor)
	binary.NativeEndian.PutUint16(buf[4:6], s.ID.Product)
	binary.NativeEndian.PutUint16(buf[6:8], s.ID.Version)
	copy(buf[8:8+uinputMaxNameSize], s.Name[:])
	binary.NativeEndian.PutUint32(buf[88:92], s.FFEffectsMax)
	return buf
}

// newUinputSetup builds the UI_DEV_SETUP payload for the virtual keyboard.
func newUinputSetup(physID inputID) uinputSetup {
	var s uinputSetup
	s.ID = inputID{
		// BUS_VIRTUAL marks the device as virtual while copying vendor and
		// product identity from the physical keyboard for native identity.
		Bustype: 0x06,
		Vendor:  physID.Vendor,
		Product: physID.Product,
		Version: physID.Version,
	}
	copy(s.Name[:], virtualDeviceName)
	return s
}

// engineConfig returns the fixed Linux evdev key mapping used by the engine.
func engineConfig(action engine.TapAction) engine.Config {
	return engine.Config{
		CapsKey: engine.Key(keyCapsLock),
		Chord: []engine.ChordModifier{
			{Mod: engine.ModCtrl, Key: engine.Key(keyLeftCtrl)},
			{Mod: engine.ModAlt, Key: engine.Key(keyLeftAlt)},
			{Mod: engine.ModShift, Key: engine.Key(keyLeftShift)},
			{Mod: engine.ModSuper, Key: engine.Key(keyLeftMeta)},
		},
		TapAction: action,
		TapKey:    engine.Key(keyEsc),
	}
}

// modifierForKey maps both left and right physical modifier key codes to a
// logical modifier. Non-modifier keys return 0.
func modifierForKey(code uint32) engine.Modifier {
	switch code {
	case keyLeftCtrl, keyRightCtrl:
		return engine.ModCtrl
	case keyLeftAlt, keyRightAlt:
		return engine.ModAlt
	case keyLeftShift, keyRightShift:
		return engine.ModShift
	case keyLeftMeta, keyRightMeta:
		return engine.ModSuper
	default:
		return 0
	}
}

// modifierSlotForKey returns a distinct one-bit slot for each of the eight
// left/right physical modifier keys so releasing one side does not clear a
// modifier still held on the other side.
func modifierSlotForKey(code uint32) (uint8, bool) {
	switch code {
	case keyLeftCtrl:
		return 1 << 0, true
	case keyRightCtrl:
		return 1 << 1, true
	case keyLeftAlt:
		return 1 << 2, true
	case keyRightAlt:
		return 1 << 3, true
	case keyLeftShift:
		return 1 << 4, true
	case keyRightShift:
		return 1 << 5, true
	case keyLeftMeta:
		return 1 << 6, true
	case keyRightMeta:
		return 1 << 7, true
	default:
		return 0, false
	}
}

func modsForSlots(slots uint8) engine.Modifier {
	var mods engine.Modifier
	if slots&(1<<0|1<<1) != 0 {
		mods |= engine.ModCtrl
	}
	if slots&(1<<2|1<<3) != 0 {
		mods |= engine.ModAlt
	}
	if slots&(1<<4|1<<5) != 0 {
		mods |= engine.ModShift
	}
	if slots&(1<<6|1<<7) != 0 {
		mods |= engine.ModSuper
	}
	return mods
}

func modifierSlotsForKeys(keys []engine.Key) uint8 {
	var slots uint8
	for _, key := range keys {
		if slot, ok := modifierSlotForKey(uint32(key)); ok {
			slots |= slot
		}
	}
	return slots
}

// eventKindForValue converts an evdev EV_KEY value into an engine event kind.
func eventKindForValue(value int32) (engine.EventKind, bool) {
	switch value {
	case 0:
		return engine.KeyUp, true
	case 1:
		return engine.KeyDown, true
	case 2:
		return engine.KeyRepeat, true
	default:
		return 0, false
	}
}

// valueForOutput converts an engine output kind into an evdev EV_KEY value.
func valueForOutput(kind engine.EventKind) (int32, bool) {
	switch kind {
	case engine.KeyDown:
		return 1, true
	case engine.KeyUp:
		return 0, true
	case engine.KeyRepeat:
		return 2, true
	default:
		return 0, false
	}
}

func bitSet(bits []byte, bit int) bool {
	if bit < 0 || bit/8 >= len(bits) {
		return false
	}
	return bits[bit/8]&(1<<(uint(bit)%8)) != 0
}

func setBit(bits []byte, bit int) {
	if bit < 0 || bit/8 >= len(bits) {
		return
	}
	bits[bit/8] |= 1 << (uint(bit) % 8)
}

// requiredTypingKeys lists the ordinary typing keys every auto-selected or
// explicitly selected keyboard must advertise: all 26 letters (the evdev
// codes follow the physical QWERTY rows), Space, Enter, and LeftShift.
var requiredTypingKeys = []int{
	keyQ, 17, 18, 19, 20, 21, 22, 23, 24, keyP, // QWERTYUIOP
	keyA, 31, 32, 33, 34, 35, 36, 37, keyL, // ASDFGHJKL
	keyZ, 45, 46, 47, 48, 49, keyM, // ZXCVBNM
	keySpace, keyEnter, keyLeftShift,
}

// isKeyboardCandidate applies the documented keyboard selection rule to a
// device's name and EV/KEY capability bitmaps. It returns false plus a short
// human-readable reason when the device must be skipped.
func isKeyboardCandidate(name string, evBits, keyBits []byte) (bool, string) {
	if name == virtualDeviceName {
		return false, "it is Ultrakey's own virtual keyboard"
	}
	if len(evBits) < smallBitmapLen || len(keyBits) < keyBitmapLen {
		return false, "its capability bitmaps are too short"
	}
	if !bitSet(evBits, evKey) {
		return false, "it does not advertise EV_KEY"
	}
	if bitSet(evBits, evRel) || bitSet(evBits, evAbs) {
		return false, "it advertises pointer axes (EV_REL/EV_ABS)"
	}
	for _, code := range requiredTypingKeys {
		if !bitSet(keyBits, code) {
			return false, fmt.Sprintf("it lacks required typing key code %d", code)
		}
	}
	return true, ""
}
