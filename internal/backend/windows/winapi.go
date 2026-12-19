//go:build windows

package windows

import (
	"fmt"
	"syscall"

	xwindows "golang.org/x/sys/windows"
)

var (
	user32   = xwindows.NewLazySystemDLL("user32.dll")
	kernel32 = xwindows.NewLazySystemDLL("kernel32.dll")
	wtsapi32 = xwindows.NewLazySystemDLL("wtsapi32.dll")

	procSetWindowsHookExW                = user32.NewProc("SetWindowsHookExW")
	procUnhookWindowsHookEx              = user32.NewProc("UnhookWindowsHookEx")
	procCallNextHookEx                   = user32.NewProc("CallNextHookEx")
	procSendInput                        = user32.NewProc("SendInput")
	procMapVirtualKeyW                   = user32.NewProc("MapVirtualKeyW")
	procGetMessageW                      = user32.NewProc("GetMessageW")
	procTranslateMessage                 = user32.NewProc("TranslateMessage")
	procDispatchMessageW                 = user32.NewProc("DispatchMessageW")
	procPostMessageW                     = user32.NewProc("PostMessageW")
	procPostThreadMessageW               = user32.NewProc("PostThreadMessageW")
	procRegisterClassExW                 = user32.NewProc("RegisterClassExW")
	procUnregisterClassW                 = user32.NewProc("UnregisterClassW")
	procCreateWindowExW                  = user32.NewProc("CreateWindowExW")
	procDestroyWindow                    = user32.NewProc("DestroyWindow")
	procDefWindowProcW                   = user32.NewProc("DefWindowProcW")
	procGetModuleHandleW                 = kernel32.NewProc("GetModuleHandleW")
	procWTSRegisterSessionNotification   = wtsapi32.NewProc("WTSRegisterSessionNotification")
	procWTSUnRegisterSessionNotification = wtsapi32.NewProc("WTSUnRegisterSessionNotification")
)

const (
	whKeyboardLL = 13
	hcAction     = 0

	wmKeyDown    = 0x0100
	wmKeyUp      = 0x0101
	wmSysKeyDown = 0x0104
	wmSysKeyUp   = 0x0105

	wmDestroy          = 0x0002
	wmClose            = 0x0010
	wmQueryEndSession  = 0x0011
	wmEndSession       = 0x0016
	wmPowerBroadcast   = 0x0218
	wmWTSSessionChange = 0x02B1

	wmAppWake  = 0x8001
	wmAppClose = 0x8002

	pbtAPMSuspend         = 0x0004
	pbtAPMResumeCritical  = 0x0006
	pbtAPMResumeSuspend   = 0x0007
	pbtAPMResumeAutomatic = 0x0012

	wtsSessionLogoff    = 0x0006
	wtsSessionLock      = 0x0007
	wtsSessionUnlock    = 0x0008
	wtsSessionTerminate = 0x000B

	notifyForThisSession = 0

	inputKeyboard  = 1
	keyEventFKeyUp = 0x0002
	mapVkVKToVSC   = 0
)

// msg mirrors the Win32 MSG structure. Pointer-sized fields keep the layout
// correct for both 32-bit and 64-bit Windows.
type msg struct {
	hwnd     uintptr
	message  uint32
	wParam   uintptr
	lParam   uintptr
	time     uint32
	pt       point
	lPrivate uint32
}

type point struct {
	x int32
	y int32
}

// wndClassExW mirrors WNDCLASSEXW.
type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

// kbdllHookStruct mirrors KBDLLHOOKSTRUCT passed to a WH_KEYBOARD_LL hook.
type kbdllHookStruct struct {
	vkCode      uint32
	scanCode    uint32
	flags       uint32
	time        uint32
	dwExtraInfo uintptr
}

// mouseInput only supplies the maximum union size/alignment for input. The
// keyboard view is written through keybdInput.
type mouseInput struct {
	dx          int32
	dy          int32
	mouseData   uint32
	dwFlags     uint32
	time        uint32
	dwExtraInfo uintptr
}

type keybdInput struct {
	wVk         uint16
	wScan       uint16
	dwFlags     uint32
	time        uint32
	dwExtraInfo uintptr
}

type inputUnion struct {
	mi mouseInput
}

// input mirrors the Win32 INPUT structure. SendInput requires cbSize to equal
// sizeof(INPUT), so the union is sized by its largest member rather than the
// keyboard view alone.
type input struct {
	typ   uint32
	union inputUnion
}

func postMessage(hwnd uintptr, message uint32, wParam, lParam uintptr) bool {
	if hwnd == 0 {
		return false
	}
	r, _, _ := procPostMessageW.Call(hwnd, uintptr(message), wParam, lParam)
	return r != 0
}

func postThreadMessage(threadID uint32, message uint32, wParam, lParam uintptr) bool {
	if threadID == 0 {
		return false
	}
	r, _, _ := procPostThreadMessageW.Call(uintptr(threadID), uintptr(message), wParam, lParam)
	return r != 0
}

func callNextHookEx(nCode int32, wParam, lParam uintptr) uintptr {
	r, _, _ := procCallNextHookEx.Call(0, uintptr(nCode), wParam, lParam)
	return r
}

func mapVirtualKey(vk uint32) uint32 {
	r, _, _ := procMapVirtualKeyW.Call(uintptr(vk), mapVkVKToVSC)
	return uint32(r)
}

func winErrText(err error) string {
	if err == nil {
		return "unknown error"
	}
	if errno, ok := err.(syscall.Errno); ok && errno == 0 {
		return "unknown error"
	}
	return err.Error()
}

func windowTitlePtr() (*uint16, error) {
	p, err := xwindows.UTF16PtrFromString("Ultrakey")
	if err != nil {
		return nil, fmt.Errorf("prepare window title: %w", err)
	}
	return p, nil
}
