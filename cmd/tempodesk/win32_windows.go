//go:build windows

package main

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"tempodesk/internal/dateutil"
)

const (
	wmClose         = 0x0010
	wmSetIcon       = 0x0080
	wmLButtonUp     = 0x0202
	wmLButtonDblClk = 0x0203
	wmRButtonUp     = 0x0205
	wmContextMenu   = 0x007B
	wmApp           = 0x8000
	wmTrayIcon      = wmApp + 1
	wmShowInstance  = wmApp + 2
	wmTrayUpdate    = wmApp + 3
	wmTrayNotify    = wmApp + 4

	ninBalloonUserClick = 0x0405

	gwlpWndProc = -4
	iconSmall   = 0
	iconBig     = 1

	swShow    = 5
	swHide    = 0
	swRestore = 9

	wsPopup        = 0x80000000
	wsExToolWindow = 0x00000080

	nimAdd    = 0x00000000
	nimModify = 0x00000001
	nimDelete = 0x00000002

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004
	nifInfo    = 0x00000010

	niifInfo = 0x00000001

	dpiAwarenessPerMonitorAwareV2 = ^uintptr(3) // (DPI_AWARENESS_CONTEXT)-4

	runRegPath = `Software\Microsoft\Windows\CurrentVersion\Run`
	runRegName = "TempoDesk"
)

var (
	modUser32   = windows.NewLazySystemDLL("user32.dll")
	modShell32  = windows.NewLazySystemDLL("shell32.dll")
	modKernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procCreateIconFromResourceEx      = modUser32.NewProc("CreateIconFromResourceEx")
	procDestroyIcon                   = modUser32.NewProc("DestroyIcon")
	procSendMessageW                  = modUser32.NewProc("SendMessageW")
	procPostMessageW                  = modUser32.NewProc("PostMessageW")
	procSetWindowLongPtrW             = modUser32.NewProc("SetWindowLongPtrW")
	procCallWindowProcW               = modUser32.NewProc("CallWindowProcW")
	procDefWindowProcW                = modUser32.NewProc("DefWindowProcW")
	procRegisterClassExW              = modUser32.NewProc("RegisterClassExW")
	procCreateWindowExW               = modUser32.NewProc("CreateWindowExW")
	procDestroyWindow                 = modUser32.NewProc("DestroyWindow")
	procShowWindow                    = modUser32.NewProc("ShowWindow")
	procIsIconic                      = modUser32.NewProc("IsIconic")
	procSetForegroundWindow           = modUser32.NewProc("SetForegroundWindow")
	procFindWindowW                   = modUser32.NewProc("FindWindowW")
	procGetCursorPos                  = modUser32.NewProc("GetCursorPos")
	procRegisterWindowMessageW        = modUser32.NewProc("RegisterWindowMessageW")
	procSetProcessDpiAwarenessContext = modUser32.NewProc("SetProcessDpiAwarenessContext")
	procShellNotifyIconW              = modShell32.NewProc("Shell_NotifyIconW")
	procGetModuleHandleW              = modKernel32.NewProc("GetModuleHandleW")
)

type wndClassExW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

func enablePerMonitorDPI() {
	if procSetProcessDpiAwarenessContext.Find() == nil {
		procSetProcessDpiAwarenessContext.Call(dpiAwarenessPerMonitorAwareV2)
	}
}

type point struct {
	X int32
	Y int32
}

type guid struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

// NOTIFYICONDATAW matches the Windows Vista+ structure layout.
type notifyIconDataW struct {
	CbSize           uint32
	HWnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         guid
	HBalloonIcon     uintptr
}

func copyUTF16(dst []uint16, s string) {
	u, err := windows.UTF16FromString(s)
	if err != nil {
		return
	}
	if len(u) > len(dst) {
		u = u[:len(dst)]
		u[len(u)-1] = 0
	}
	copy(dst, u)
}

func ensureSingleInstance(windowTitle string) (windows.Handle, bool) {
	name, _ := windows.UTF16PtrFromString(`Local\TempoDeskSingleInstance_v1`)
	h, err := windows.CreateMutex(nil, false, name)
	if err == windows.ERROR_ALREADY_EXISTS {
		titlePtr, _ := windows.UTF16PtrFromString(windowTitle)
		hwnd, _, _ := procFindWindowW.Call(0, uintptr(unsafe.Pointer(titlePtr)))
		if hwnd != 0 {
			procPostMessageW.Call(hwnd, wmShowInstance, 0, 0)
		}
		if h != 0 {
			_ = windows.CloseHandle(h)
		}
		return 0, false
	}
	if err != nil {
		return 0, true
	}
	return h, true
}

func createIconFromPNG(png []byte, size int32) uintptr {
	if len(png) == 0 {
		return 0
	}
	h, _, _ := procCreateIconFromResourceEx.Call(
		uintptr(unsafe.Pointer(&png[0])),
		uintptr(len(png)),
		1,          // TRUE = icon
		0x00030000, // version
		uintptr(size),
		uintptr(size),
		0,
	)
	return h
}

func destroyIcon(h uintptr) {
	if h != 0 {
		procDestroyIcon.Call(h)
	}
}

func setWindowIcons(hwnd, bigIcon, smallIcon uintptr) {
	if bigIcon != 0 {
		procSendMessageW.Call(hwnd, wmSetIcon, iconBig, bigIcon)
	}
	if smallIcon != 0 {
		procSendMessageW.Call(hwnd, wmSetIcon, iconSmall, smallIcon)
	}
}

func showWindow(hwnd uintptr) {
	iconic, _, _ := procIsIconic.Call(hwnd)
	if iconic != 0 {
		procShowWindow.Call(hwnd, swRestore)
	} else {
		procShowWindow.Call(hwnd, swShow)
	}
	procSetForegroundWindow.Call(hwnd)
}

func hideWindow(hwnd uintptr) {
	procShowWindow.Call(hwnd, swHide)
}

func registerTaskbarCreated() uint32 {
	ptr, _ := windows.UTF16PtrFromString("TaskbarCreated")
	msg, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(ptr)))
	return uint32(msg)
}

type trayManager struct {
	hwnd          uintptr
	normalIcon    uintptr
	doneIcon      uintptr
	current       uintptr
	tooltip       string
	todaySeconds  int
	targetSeconds int
	hasSynced     bool
	popup         *trayPopupMenu
}

func newTrayManager(hwnd, normalIcon, doneIcon uintptr, popup *trayPopupMenu) *trayManager {
	return &trayManager{
		hwnd:       hwnd,
		normalIcon: normalIcon,
		doneIcon:   doneIcon,
		current:    normalIcon,
		tooltip:    "Workdeck · 正在同步...",
		popup:      popup,
	}
}

func (tm *trayManager) add() {
	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = tm.hwnd
	nid.UID = 1
	nid.UFlags = nifMessage | nifIcon | nifTip
	nid.UCallbackMessage = wmTrayIcon
	nid.HIcon = tm.current
	copyUTF16(nid.SzTip[:], tm.tooltip)
	procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
}

func (tm *trayManager) updateProgress(todaySeconds, targetSeconds int) {
	tm.todaySeconds = todaySeconds
	tm.targetSeconds = targetSeconds
	tm.hasSynced = true
	isDone := targetSeconds > 0 && todaySeconds >= targetSeconds
	if isDone && tm.doneIcon != 0 {
		tm.current = tm.doneIcon
	} else if tm.normalIcon != 0 {
		tm.current = tm.normalIcon
	}
	status := fmt.Sprintf("还差 %s", dateutil.FormatHoursFixed(targetSeconds-todaySeconds))
	if isDone {
		status = "已达标"
	}
	tm.tooltip = fmt.Sprintf("Workdeck · 今日 %s / %s（%s）",
		dateutil.FormatHoursFixed(todaySeconds),
		dateutil.FormatHoursFixed(targetSeconds),
		status,
	)
	if tm.popup != nil {
		tm.popup.setProgress(todaySeconds, targetSeconds, true)
	}

	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = tm.hwnd
	nid.UID = 1
	nid.UFlags = nifIcon | nifTip
	nid.HIcon = tm.current
	copyUTF16(nid.SzTip[:], tm.tooltip)
	procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
}

func (tm *trayManager) showBalloon(title, body string) {
	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = tm.hwnd
	nid.UID = 1
	nid.UFlags = nifInfo
	nid.DwInfoFlags = niifInfo
	copyUTF16(nid.SzInfoTitle[:], title)
	copyUTF16(nid.SzInfo[:], body)
	procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
}

func (tm *trayManager) remove() {
	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = tm.hwnd
	nid.UID = 1
	procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
}

func (tm *trayManager) showContextMenu() {
	if tm.popup != nil {
		tm.popup.showAtCursor()
	}
}

func syncAutoLaunch(enabled bool) {
	k, err := registry.OpenKey(registry.CURRENT_USER, runRegPath, registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	if !enabled {
		_ = k.DeleteValue(runRegName)
		return
	}
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return
	}
	_ = k.SetStringValue(runRegName, `"`+exe+`"`)
}

type windowHooks struct {
	origProc       uintptr
	mainHwnd       uintptr
	taskbarCreated uint32
	isQuitting     bool
	tray           *trayManager
	onOpen         func()
	onQuickLog     func()
	onRefresh      func()
	onQuit         func()
	onDrainTray    func()
	onDrainBalloon func()
}

var (
	activeHooks   *windowHooks
	mainWndProcCB uintptr
	trayWndProcCB uintptr
)

func createTrayHostWindow() uintptr {
	hInstance, _, _ := procGetModuleHandleW.Call(0)
	className, _ := windows.UTF16PtrFromString("TempoDeskTrayHostWindow")
	title, _ := windows.UTF16PtrFromString("TempoDeskTrayHost")
	if trayWndProcCB == 0 {
		trayWndProcCB = syscall.NewCallback(trayHostWndProcCallback)
	}
	wc := wndClassExW{
		CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		LpfnWndProc:   trayWndProcCB,
		HInstance:     hInstance,
		LpszClassName: className,
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	// Top-level invisible popup (NOT HWND_MESSAGE) so TaskbarCreated broadcasts still arrive,
	// and SetForegroundWindow(trayHwnd) never brings the main WebView2 window forward on right-click.
	hwnd, _, _ := procCreateWindowExW.Call(
		wsExToolWindow,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(title)),
		wsPopup,
		0, 0, 0, 0,
		0, 0,
		hInstance,
		0,
	)
	return hwnd
}

func destroyTrayHostWindow(hwnd uintptr) {
	if hwnd != 0 {
		procDestroyWindow.Call(hwnd)
	}
}

func trayHostWndProcCallback(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	h := activeHooks
	if h != nil {
		if h.taskbarCreated != 0 && msg == h.taskbarCreated && h.tray != nil {
			h.tray.add()
			return 0
		}
		switch msg {
		case wmTrayUpdate:
			if h.onDrainTray != nil {
				h.onDrainTray()
			}
			return 0
		case wmTrayNotify:
			if h.onDrainBalloon != nil {
				h.onDrainBalloon()
			}
			return 0
		case wmTrayIcon:
			evt := uint32(lParam & 0xFFFF)
			switch evt {
			case wmLButtonUp, wmLButtonDblClk:
				// Left-clicking tray always shows/raises main window (never hides/closes it).
				if h.mainHwnd != 0 {
					showWindow(h.mainHwnd)
				}
			case wmRButtonUp, wmContextMenu:
				if h.tray != nil {
					h.tray.showContextMenu()
				}
			case ninBalloonUserClick:
				if h.onOpen != nil {
					h.onOpen()
				}
			}
			return 0
		}
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}

func wndProcCallback(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	h := activeHooks
	if h == nil {
		return 0
	}
	switch msg {
	case wmClose:
		if !h.isQuitting {
			hideWindow(hwnd)
			return 0
		}
	case wmShowInstance:
		showWindow(hwnd)
		return 0
	}
	r, _, _ := procCallWindowProcW.Call(h.origProc, hwnd, uintptr(msg), wParam, lParam)
	return r
}

func subclassWindow(hwnd uintptr, h *windowHooks) {
	h.mainHwnd = hwnd
	activeHooks = h
	if mainWndProcCB == 0 {
		mainWndProcCB = syscall.NewCallback(wndProcCallback)
	}
	idx := gwlpWndProc
	orig, _, _ := procSetWindowLongPtrW.Call(hwnd, uintptr(idx), mainWndProcCB)
	h.origProc = orig
}
