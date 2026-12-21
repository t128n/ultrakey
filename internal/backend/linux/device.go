//go:build linux && (amd64 || arm64 || riscv64 || loong64)

package linux

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/t128n/ultrakey/internal/backend"
	"github.com/t128n/ultrakey/internal/engine"
)

const (
	inputDir     = "/dev/input"
	uinputPath   = "/dev/uinput"
	inputSysfs   = "/sys/class/input"
	nodeWaitTime = 300 * time.Millisecond
)

// ioctlRaw issues an ioctl without a pointer argument (or with a pointer
// already converted to uintptr for ioctls whose argument is a value).
func ioctlRaw(fd int, req, arg uintptr) (uintptr, error) {
	r, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), req, arg)
	if errno != 0 {
		return 0, errno
	}
	return r, nil
}

// ioctlPtr issues an ioctl whose argument is a userspace pointer. The pointer
// conversion is confined to this call and kept alive through the syscall.
func ioctlPtr(fd int, req uintptr, arg unsafe.Pointer) (uintptr, error) {
	r, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), req, uintptr(arg))
	runtime.KeepAlive(arg)
	if errno != 0 {
		return 0, errno
	}
	return r, nil
}

func ioctlValue(fd int, req, value uintptr) error {
	_, err := ioctlRaw(fd, req, value)
	return err
}

func trimCString(buf []byte) string {
	for i, b := range buf {
		if b == 0 {
			buf = buf[:i]
			break
		}
	}
	return strings.TrimSpace(string(buf))
}

func permissionError(path string) error {
	return &backend.Error{
		Kind: backend.ErrPermission,
		Message: fmt.Sprintf("Permission denied opening %s. Ultrakey needs read/write access to /dev/input/event* and /dev/uinput "+
			"(for example a temporary ACL: sudo setfacl -m u:$USER:rw <device> /dev/uinput). It never changes device permissions itself. "+
			"See docs/platform/linux.md for required Linux device access.", path),
	}
}

func noKeyboardError(detail string) error {
	return &backend.Error{
		Kind: backend.ErrUnsupported,
		Message: fmt.Sprintf("No usable physical keyboard found under /dev/input (%s). Ultrakey needs an evdev keyboard node that advertises EV_KEY "+
			"with ordinary typing keys and no pointer axes; its own %q device is ignored. Connect a keyboard and see docs/platform/linux.md.",
			detail, virtualDeviceName),
	}
}

func uinputPermissionError() error {
	return &backend.Error{
		Kind: backend.ErrPermission,
		Message: "Permission denied opening /dev/uinput. Ultrakey needs read/write access to /dev/uinput to create its virtual keyboard " +
			"(for example a temporary ACL: sudo setfacl -m u:$USER:rw /dev/uinput). It never changes permissions itself. " +
			"See docs/platform/linux.md for required Linux device access.",
	}
}

func uinputSetupError(what string, err error) error {
	return &backend.Error{
		Message: fmt.Sprintf("Cannot create the Ultrakey virtual keyboard: %s failed (%v). Check that /dev/uinput is available and your user has "+
			"access to it, and that the uinput kernel module is loaded; see docs/platform/linux.md.", what, err),
		Err: err,
	}
}

// physicalDevice is an opened and validated evdev keyboard node.
type physicalDevice struct {
	fd      int
	path    string
	name    string
	evBits  [smallBitmapLen]byte
	keyBits [keyBitmapLen]byte
	mscBits [smallBitmapLen]byte
	ledBits [smallBitmapLen]byte
	id      inputID
}

func (d *physicalDevice) hasEventType(ev int) bool {
	return bitSet(d.evBits[:], ev)
}

// inspectDevice reads identity and capability bitmaps from an open evdev fd
// and applies the keyboard selection rule. dev is always returned when the
// ioctls succeed; reason is non-empty when the device fails the selection
// rule; err reports an ioctl failure.
func inspectDevice(fd int, path string) (dev *physicalDevice, reason string, err error) {
	var nameBuf [256]byte
	if _, err := ioctlPtr(fd, eviocGNameReq(uintptr(len(nameBuf))), unsafe.Pointer(&nameBuf[0])); err != nil {
		return nil, "", fmt.Errorf("EVIOCGNAME: %w", err)
	}
	d := &physicalDevice{
		fd:   fd,
		path: path,
		name: trimCString(nameBuf[:]),
	}
	if _, err := ioctlPtr(fd, eviocGBitReq(0, uintptr(len(d.evBits))), unsafe.Pointer(&d.evBits[0])); err != nil {
		return nil, "", fmt.Errorf("EVIOCGBIT(EV_SYN): %w", err)
	}
	if _, err := ioctlPtr(fd, eviocGBitReq(evKey, uintptr(len(d.keyBits))), unsafe.Pointer(&d.keyBits[0])); err != nil {
		return nil, "", fmt.Errorf("EVIOCGBIT(EV_KEY): %w", err)
	}
	_, reason = isKeyboardCandidate(d.name, d.evBits[:], d.keyBits[:])
	if reason != "" {
		return d, reason, nil
	}

	if d.hasEventType(evMsc) {
		if _, err := ioctlPtr(fd, eviocGBitReq(evMsc, uintptr(len(d.mscBits))), unsafe.Pointer(&d.mscBits[0])); err != nil {
			return nil, "", fmt.Errorf("EVIOCGBIT(EV_MSC): %w", err)
		}
	}
	if d.hasEventType(evLed) {
		if _, err := ioctlPtr(fd, eviocGBitReq(evLed, uintptr(len(d.ledBits))), unsafe.Pointer(&d.ledBits[0])); err != nil {
			return nil, "", fmt.Errorf("EVIOCGBIT(EV_LED): %w", err)
		}
	}

	var idBuf [8]byte
	if _, err := ioctlPtr(fd, eviocGIDReq(), unsafe.Pointer(&idBuf[0])); err == nil {
		d.id = decodeInputID(idBuf[:])
	}
	return d, "", nil
}

func isEventNodeName(name string) bool {
	if !strings.HasPrefix(name, "event") {
		return false
	}
	suffix := strings.TrimPrefix(name, "event")
	if suffix == "" {
		return false
	}
	for _, r := range suffix {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func eventNodeNumber(name string) int {
	n, err := strconv.Atoi(strings.TrimPrefix(name, "event"))
	if err != nil {
		return 0
	}
	return n
}

// eventNodeNames filters directory entries to /dev/input/event* device nodes
// and orders them by numeric event number, then name.
func eventNodeNames(entries []os.DirEntry) []string {
	var names []string
	for _, entry := range entries {
		if isEventNodeName(entry.Name()) {
			names = append(names, entry.Name())
		}
	}
	sort.Slice(names, func(i, j int) bool {
		ni, nj := eventNodeNumber(names[i]), eventNodeNumber(names[j])
		if ni != nj {
			return ni < nj
		}
		return names[i] < names[j]
	})
	return names
}

// discoverKeyboard scans /dev/input/event* and returns the first physical
// keyboard satisfying the selection rule.
func discoverKeyboard() (*physicalDevice, error) {
	entries, err := os.ReadDir(inputDir)
	if err != nil {
		switch {
		case errors.Is(err, os.ErrPermission):
			return nil, permissionError(inputDir)
		case errors.Is(err, os.ErrNotExist):
			return nil, noKeyboardError("/dev/input does not exist")
		default:
			return nil, &backend.Error{
				Message: fmt.Sprintf("Cannot list /dev/input (%v). Check that the kernel input subsystem is available; see docs/platform/linux.md.", err),
				Err:     err,
			}
		}
	}

	names := eventNodeNames(entries)
	if len(names) == 0 {
		return nil, noKeyboardError("no /dev/input/event* nodes are present")
	}

	var deniedPath string
	for _, name := range names {
		path := filepath.Join(inputDir, name)
		fd, err := unix.Open(path, unix.O_RDWR|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
		if err != nil {
			if errors.Is(err, unix.EACCES) || errors.Is(err, unix.EPERM) {
				if deniedPath == "" {
					deniedPath = path
				}
				continue
			}
			// Nodes can disappear between listing and opening; skip anything
			// that cannot be opened during discovery.
			continue
		}
		dev, reason, qerr := inspectDevice(fd, path)
		if qerr != nil || reason != "" {
			_ = unix.Close(fd)
			continue
		}
		return dev, nil
	}
	if deniedPath != "" {
		return nil, permissionError(deniedPath)
	}
	return nil, noKeyboardError("none of the nodes advertises ordinary typing keys without pointer axes")
}

// openExplicitDevice opens and validates Options.Device. missing reports that
// the node itself does not currently exist (ENOENT/ENODEV/ENXIO), which lets
// Resume after Restore fall back to auto-selection.
func openExplicitDevice(path string) (dev *physicalDevice, missing bool, err error) {
	fd, oerr := unix.Open(path, unix.O_RDWR|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if oerr != nil {
		switch {
		case errors.Is(oerr, unix.EACCES), errors.Is(oerr, unix.EPERM):
			return nil, false, permissionError(path)
		case errors.Is(oerr, unix.ENOENT), errors.Is(oerr, unix.ENODEV), errors.Is(oerr, unix.ENXIO):
			return nil, true, &backend.Error{
				Kind:    backend.ErrUnsupported,
				Message: fmt.Sprintf("Input device %s was not found. Check the Device path or leave it empty to auto-select a keyboard; see docs/platform/linux.md.", path),
				Err:     oerr,
			}
		default:
			return nil, false, &backend.Error{
				Message: fmt.Sprintf("Cannot open input device %s (%v). Check the device path and access permissions; see docs/platform/linux.md.", path, oerr),
				Err:     oerr,
			}
		}
	}
	d, reason, qerr := inspectDevice(fd, path)
	if qerr != nil {
		_ = unix.Close(fd)
		return nil, false, &backend.Error{
			Message: fmt.Sprintf("Cannot query input device %s (%v). Check that it is an evdev keyboard and that you have enough access; see docs/platform/linux.md.", path, qerr),
			Err:     qerr,
		}
	}
	if reason != "" {
		_ = unix.Close(fd)
		return nil, false, &backend.Error{
			Kind: backend.ErrUnsupported,
			Message: fmt.Sprintf("Device %s (%q) is not a supported physical keyboard: %s. Choose another /dev/input/eventN or leave Device empty "+
				"to auto-select; see docs/platform/linux.md.", path, d.name, reason),
		}
	}
	return d, false, nil
}

// openSelectedDevice resolves the requested device. fallbackToAuto controls
// whether a missing explicit path falls back to discovery (Resume after
// Restore) or returns a not-found error (initial Start).
func openSelectedDevice(requested string, fallbackToAuto bool) (*physicalDevice, error) {
	if requested == "" {
		return discoverKeyboard()
	}
	dev, missing, err := openExplicitDevice(requested)
	if err == nil {
		return dev, nil
	}
	if missing && fallbackToAuto {
		return discoverKeyboard()
	}
	return nil, err
}

// queryPressedKeys reads the physical key state with EVIOCGKEY.
func queryPressedKeys(fd int) ([]engine.Key, engine.Modifier, error) {
	var buf [keyBitmapLen]byte
	if _, err := ioctlPtr(fd, eviocGKeyReq(uintptr(len(buf))), unsafe.Pointer(&buf[0])); err != nil {
		return nil, 0, fmt.Errorf("EVIOCGKEY: %w", err)
	}
	var keys []engine.Key
	var mods engine.Modifier
	for code := 0; code <= keyMax; code++ {
		if !bitSet(buf[:], code) {
			continue
		}
		keys = append(keys, engine.Key(code))
		mods |= modifierForKey(uint32(code))
	}
	return keys, mods, nil
}

func grabDevice(fd int, grab bool) error {
	var v uintptr
	if grab {
		v = 1
	}
	return ioctlValue(fd, eviocGrabReq(), v)
}

func grabError(path string, err error) error {
	if errors.Is(err, unix.EACCES) || errors.Is(err, unix.EPERM) {
		return permissionError(path)
	}
	return &backend.Error{
		Message: fmt.Sprintf("Cannot exclusively grab keyboard %s (%v). Another program may already hold it; close that program and retry. "+
			"See docs/platform/linux.md.", path, err),
		Err: err,
	}
}

// uinputDevice is a created virtual keyboard.
type uinputDevice struct {
	fd      int
	sysname string
}

// createUinput opens /dev/uinput and creates the Ultrakey virtual keyboard
// with the physical device's key, MSC, and LED capabilities.
func createUinput(ctx context.Context, phys *physicalDevice) (*uinputDevice, error) {
	fd, err := unix.Open(uinputPath, unix.O_RDWR|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		switch {
		case errors.Is(err, unix.EACCES), errors.Is(err, unix.EPERM):
			return nil, uinputPermissionError()
		case errors.Is(err, unix.ENOENT), errors.Is(err, unix.ENODEV), errors.Is(err, unix.ENXIO):
			return nil, &backend.Error{
				Message: fmt.Sprintf("Cannot open %s (%v). The Linux uinput module is missing or not loaded; load the uinput kernel module and ensure /dev/uinput exists, "+
					"then restart Ultrakey. See docs/platform/linux.md.", uinputPath, err),
				Err: err,
			}
		default:
			return nil, &backend.Error{
				Message: fmt.Sprintf("Cannot open %s (%v). Check uinput support and device access permissions; see docs/platform/linux.md.", uinputPath, err),
				Err:     err,
			}
		}
	}

	created := false
	fail := func(werr error) (*uinputDevice, error) {
		if created {
			_ = ioctlValue(fd, uiDevDestroyReq(), 0)
		}
		_ = unix.Close(fd)
		return nil, werr
	}

	enable := func(what string, req, value uintptr) error {
		if err := ioctlValue(fd, req, value); err != nil {
			return uinputSetupError(what, err)
		}
		return nil
	}

	if err := enable("UI_SET_EVBIT(EV_SYN)", uiSetBitReq(uiNrSetEvBit), evSyn); err != nil {
		return fail(err)
	}
	if err := enable("UI_SET_EVBIT(EV_KEY)", uiSetBitReq(uiNrSetEvBit), evKey); err != nil {
		return fail(err)
	}
	for code := 0; code <= keyMax; code++ {
		if !bitSet(phys.keyBits[:], code) {
			continue
		}
		if err := enable("UI_SET_KEYBIT", uiSetBitReq(uiNrSetKeyBit), uintptr(code)); err != nil {
			return fail(err)
		}
	}
	if phys.hasEventType(evMsc) {
		if err := enable("UI_SET_EVBIT(EV_MSC)", uiSetBitReq(uiNrSetEvBit), evMsc); err != nil {
			return fail(err)
		}
		for code := 0; code <= mscMax; code++ {
			if !bitSet(phys.mscBits[:], code) {
				continue
			}
			if err := enable("UI_SET_MSCBIT", uiSetBitReq(uiNrSetMscBit), uintptr(code)); err != nil {
				return fail(err)
			}
		}
	}
	if phys.hasEventType(evLed) {
		if err := enable("UI_SET_EVBIT(EV_LED)", uiSetBitReq(uiNrSetEvBit), evLed); err != nil {
			return fail(err)
		}
		for code := 0; code <= ledMax; code++ {
			if !bitSet(phys.ledBits[:], code) {
				continue
			}
			if err := enable("UI_SET_LEDBIT", uiSetBitReq(uiNrSetLedBit), uintptr(code)); err != nil {
				return fail(err)
			}
		}
	}
	// EV_REP is deliberately not advertised: physical repeat edges are
	// forwarded verbatim, and virtual autorepeat would duplicate them.

	setup := newUinputSetup(phys.id)
	buf := setup.marshal()
	if _, err := ioctlPtr(fd, uiDevSetupReq(), unsafe.Pointer(&buf[0])); err != nil {
		return fail(uinputSetupError("UI_DEV_SETUP", err))
	}
	if err := ioctlValue(fd, uiDevCreateReq(), 0); err != nil {
		return fail(uinputSetupError("UI_DEV_CREATE", err))
	}
	created = true

	sysname := waitForInputNode(ctx, fd)
	if ctx.Err() != nil {
		return fail(ctx.Err())
	}
	return &uinputDevice{fd: fd, sysname: sysname}, nil
}

// waitForInputNode asks uinput for the sysfs input device name (UI_GET_SYSNAME)
// and briefly waits for its /dev/input event child to appear. It is a
// best-effort verification: failure or timeout still returns the sysname and
// does not fail setup.
func waitForInputNode(ctx context.Context, fd int) string {
	var buf [64]byte
	r, err := ioctlPtr(fd, uiGetSysnameReq(uintptr(len(buf))), unsafe.Pointer(&buf[0]))
	if err != nil || r == 0 {
		return ""
	}
	n := int(r)
	if n > len(buf) {
		n = len(buf)
	}
	sysname := trimCString(buf[:n])
	if sysname == "" || strings.ContainsAny(sysname, "/\x00") {
		return ""
	}
	deadline := time.Now().Add(nodeWaitTime)
	for {
		matches, _ := filepath.Glob(filepath.Join(inputSysfs, sysname, "event*"))
		if len(matches) > 0 {
			return sysname
		}
		if !time.Now().Before(deadline) {
			return sysname
		}
		select {
		case <-ctx.Done():
			return sysname
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func destroyUinputDevice(fd int) {
	if fd < 0 {
		return
	}
	_ = ioctlValue(fd, uiDevDestroyReq(), 0)
	_ = unix.Close(fd)
}
