//go:build windows

package main

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"tempodesk/internal/dateutil"
)

const (
	csDropShadow = 0x00020000

	wsExTopmost = 0x00000008

	wmDestroy     = 0x0002
	wmPaint       = 0x000F
	wmEraseBkgnd  = 0x0014
	wmActivate    = 0x0006
	wmKillFocus   = 0x0008
	wmSetCursor   = 0x0020
	wmKeyDown     = 0x0100
	wmMouseMove   = 0x0200
	wmMouseLeave  = 0x02A3
	wmLButtonUpEx = 0x0202

	waInactive = 0
	vkEscape   = 0x1B
	idcArrow   = 32512

	tmeLeave = 0x00000002

	monitorDefaultToNearest = 2

	dwmwaWindowCornerPreference = 33
	dwmwcpRound                 = uint32(2)

	dtLeft       = 0x00000000
	dtCenter     = 0x00000001
	dtRight      = 0x00000002
	dtVCenter    = 0x00000004
	dtSingleLine = 0x00000020

	ggiMarkNonExistingGlyphs = 0x0001

	transparentBk = 1
	nullBrush     = 5
	psSolid       = 0
	srcCopy       = 0x00CC0020

	fwNormal   = 400
	fwSemibold = 600

	clearTypeQuality = 5
	defaultCharset   = 1
)

var (
	modGdi32  = windows.NewLazySystemDLL("gdi32.dll")
	modDwmapi = windows.NewLazySystemDLL("dwmapi.dll")

	procBeginPaint           = modUser32.NewProc("BeginPaint")
	procEndPaint             = modUser32.NewProc("EndPaint")
	procInvalidateRect       = modUser32.NewProc("InvalidateRect")
	procDrawTextW            = modUser32.NewProc("DrawTextW")
	procFillRect             = modUser32.NewProc("FillRect")
	procTrackMouseEvent      = modUser32.NewProc("TrackMouseEvent")
	procGetDpiForWindow      = modUser32.NewProc("GetDpiForWindow")
	procMonitorFromPoint     = modUser32.NewProc("MonitorFromPoint")
	procGetMonitorInfoW      = modUser32.NewProc("GetMonitorInfoW")
	procSetWindowPos         = modUser32.NewProc("SetWindowPos")
	procGetClientRect        = modUser32.NewProc("GetClientRect")
	procLoadCursorW          = modUser32.NewProc("LoadCursorW")
	procSetCursor            = modUser32.NewProc("SetCursor")
	procDwmSetWindowAttr     = modDwmapi.NewProc("DwmSetWindowAttribute")
	procCreateCompatibleDC   = modGdi32.NewProc("CreateCompatibleDC")
	procCreateCompatibleBmp  = modGdi32.NewProc("CreateCompatibleBitmap")
	procSelectObject         = modGdi32.NewProc("SelectObject")
	procDeleteObject         = modGdi32.NewProc("DeleteObject")
	procDeleteDC             = modGdi32.NewProc("DeleteDC")
	procBitBlt               = modGdi32.NewProc("BitBlt")
	procCreateSolidBrush     = modGdi32.NewProc("CreateSolidBrush")
	procCreatePen            = modGdi32.NewProc("CreatePen")
	procGetStockObject       = modGdi32.NewProc("GetStockObject")
	procRoundRect            = modGdi32.NewProc("RoundRect")
	procRectangle            = modGdi32.NewProc("Rectangle")
	procMoveToEx             = modGdi32.NewProc("MoveToEx")
	procLineTo               = modGdi32.NewProc("LineTo")
	procArc                  = modGdi32.NewProc("Arc")
	procCreateFontW          = modGdi32.NewProc("CreateFontW")
	procSetBkMode            = modGdi32.NewProc("SetBkMode")
	procSetTextColor         = modGdi32.NewProc("SetTextColor")
	procGetTextExtentPoint32 = modGdi32.NewProc("GetTextExtentPoint32W")
	procGetGlyphIndicesW     = modGdi32.NewProc("GetGlyphIndicesW")
)

type rect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type sizeStruct struct {
	CX int32
	CY int32
}

type paintStruct struct {
	Hdc         uintptr
	FErase      int32
	RcPaint     rect
	FRestore    int32
	FIncUpdate  int32
	RgbReserved [32]byte
}

type trackMouseEventStruct struct {
	CbSize      uint32
	DwFlags     uint32
	HwndTrack   uintptr
	DwHoverTime uint32
}

type monitorInfo struct {
	CbSize    uint32
	RcMonitor rect
	RcWork    rect
	DwFlags   uint32
}

func rgb(r, g, b byte) uintptr {
	return uintptr(r) | (uintptr(g) << 8) | (uintptr(b) << 16)
}

type trayMenuAction int

const (
	actionNone trayMenuAction = iota
	actionOpen
	actionQuickLog
	actionRefresh
	actionQuit
)

type trayPopupItem struct {
	id      trayMenuAction
	label   string
	bold    bool
	danger  bool
	yTop    int32 // logical px @ 96dpi
	yBottom int32
}

type trayPopupMenu struct {
	hwnd          uintptr
	arrowCursor   uintptr
	hasWin11Round bool
	dpi           uint32
	hoveredIdx    int
	trackingMouse bool
	todaySeconds  int
	targetSeconds int
	hasSynced     bool
	items         []trayPopupItem
	onAction      func(trayMenuAction)
}

var (
	activeTrayPopup *trayPopupMenu
	trayPopupCB     uintptr
)

const (
	popupLogicalW      = 168
	popupHeaderH       = 40
	popupDividerH      = 7 // 3px + 1px line + 3px
	popupRowH          = 28
	popupPadX          = 4
	popupPadBottom     = 5
	popupTotalLogicalH = popupHeaderH + popupDividerH + popupRowH*3 + popupDividerH + popupRowH + popupPadBottom
)

func newTrayPopupMenu(onAction func(trayMenuAction)) *trayPopupMenu {
	y := int32(popupHeaderH + popupDividerH)
	items := []trayPopupItem{
		{id: actionOpen, label: "打开 Workdeck", bold: true, yTop: y, yBottom: y + popupRowH},
		{id: actionQuickLog, label: "记工时", yTop: y + popupRowH, yBottom: y + popupRowH*2},
		{id: actionRefresh, label: "刷新工时", yTop: y + popupRowH*2, yBottom: y + popupRowH*3},
		{id: actionQuit, label: "退出", danger: true, yTop: y + popupRowH*3 + popupDividerH, yBottom: y + popupRowH*4 + popupDividerH},
	}

	arrowCursor, _, _ := procLoadCursorW.Call(0, idcArrow)

	m := &trayPopupMenu{
		arrowCursor: arrowCursor,
		dpi:         96,
		hoveredIdx:  -1,
		items:       items,
		onAction:    onAction,
	}
	activeTrayPopup = m

	hInstance, _, _ := procGetModuleHandleW.Call(0)
	className, _ := windows.UTF16PtrFromString("WorkdeckTrayPopupMenu")
	title, _ := windows.UTF16PtrFromString("WorkdeckMenu")
	if trayPopupCB == 0 {
		trayPopupCB = syscall.NewCallback(trayPopupWndProc)
	}
	wc := wndClassExW{
		CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		Style:         csDropShadow,
		LpfnWndProc:   trayPopupCB,
		HInstance:     hInstance,
		HCursor:       arrowCursor,
		LpszClassName: className,
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	hwnd, _, _ := procCreateWindowExW.Call(
		wsExTopmost|wsExToolWindow,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(title)),
		wsPopup,
		0, 0, popupLogicalW, popupTotalLogicalH,
		0, 0,
		hInstance,
		0,
	)
	m.hwnd = hwnd

	// Native Windows 11 rounded corners + native hairline border/shadow (graceful fallback on Win10).
	if hwnd != 0 && procDwmSetWindowAttr.Find() == nil {
		pref := dwmwcpRound
		hr, _, _ := procDwmSetWindowAttr.Call(
			hwnd,
			dwmwaWindowCornerPreference,
			uintptr(unsafe.Pointer(&pref)),
			unsafe.Sizeof(pref),
		)
		if hr == 0 {
			m.hasWin11Round = true
		}
	}
	return m
}

func (m *trayPopupMenu) destroy() {
	if m.hwnd != 0 {
		procDestroyWindow.Call(m.hwnd)
		m.hwnd = 0
	}
}

func (m *trayPopupMenu) setProgress(todaySeconds, targetSeconds int, hasSynced bool) {
	m.todaySeconds = todaySeconds
	m.targetSeconds = targetSeconds
	m.hasSynced = hasSynced
	if m.hwnd != 0 {
		procInvalidateRect.Call(m.hwnd, 0, 0)
	}
}

func (m *trayPopupMenu) scale(logical int32) int32 {
	dpi := int32(m.dpi)
	if dpi <= 0 {
		dpi = 96
	}
	return (logical*dpi + 48) / 96
}

func (m *trayPopupMenu) updateDPI() {
	if m.hwnd != 0 && procGetDpiForWindow.Find() == nil {
		r, _, _ := procGetDpiForWindow.Call(m.hwnd)
		if r > 0 {
			m.dpi = uint32(r)
			return
		}
	}
	m.dpi = 96
}

func (m *trayPopupMenu) showAtCursor() {
	if m.hwnd == 0 {
		return
	}
	m.hoveredIdx = -1
	m.trackingMouse = false
	m.updateDPI()

	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))

	w := m.scale(popupLogicalW)
	h := m.scale(popupTotalLogicalH)
	margin := m.scale(8)

	packedPt := uintptr(uint32(pt.X)) | (uintptr(uint32(pt.Y)) << 32)
	hMon, _, _ := procMonitorFromPoint.Call(packedPt, monitorDefaultToNearest)
	var work rect
	hasWork := false
	if hMon != 0 {
		var mi monitorInfo
		mi.CbSize = uint32(unsafe.Sizeof(mi))
		ret, _, _ := procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi)))
		if ret != 0 {
			work = mi.RcWork
			hasWork = true
		}
	}

	x := pt.X
	y := pt.Y - h - m.scale(4)
	if hasWork {
		if x+w > work.Right-margin {
			x = work.Right - w - margin
		}
		if x < work.Left+margin {
			x = work.Left + margin
		}
		if y < work.Top+margin {
			y = pt.Y + m.scale(6)
		}
		if y+h > work.Bottom-margin {
			y = work.Bottom - h - margin
		}
	}

	const swpNoActivate = 0x0010
	procSetWindowPos.Call(m.hwnd, ^uintptr(0), uintptr(x), uintptr(y), uintptr(w), uintptr(h), swpNoActivate)
	procInvalidateRect.Call(m.hwnd, 0, 0)
	procShowWindow.Call(m.hwnd, swShow)
	procSetForegroundWindow.Call(m.hwnd)
}

func (m *trayPopupMenu) hide() {
	if m.hwnd == 0 {
		return
	}
	m.hoveredIdx = -1
	m.trackingMouse = false
	procShowWindow.Call(m.hwnd, swHide)
}

func (m *trayPopupMenu) hitTest(yPx int32) int {
	for i, it := range m.items {
		if yPx >= m.scale(it.yTop) && yPx < m.scale(it.yBottom) {
			return i
		}
	}
	return -1
}

func makeNamedFont(faceName string, heightPx int32, weight int32) uintptr {
	face, _ := windows.UTF16PtrFromString(faceName)
	h, _, _ := procCreateFontW.Call(
		uintptr(uint32(-heightPx)),
		0, 0, 0,
		uintptr(weight),
		0, 0, 0,
		defaultCharset,
		0, 0,
		clearTypeQuality,
		0,
		uintptr(unsafe.Pointer(face)),
	)
	return h
}

func makeUIFont(heightPx int32, weight int32) uintptr {
	return makeNamedFont("Microsoft YaHei UI", heightPx, weight)
}

func menuActionGlyph(action trayMenuAction) string {
	switch action {
	case actionOpen:
		return "\uE8A7" // OpenInNewWindow
	case actionQuickLog:
		return "\uE710" // Add
	case actionRefresh:
		return "\uE72C" // Refresh
	case actionQuit:
		return "\uE7E8" // PowerButton
	default:
		return ""
	}
}

func fontHasGlyph(hdc uintptr, glyph string) bool {
	u, err := windows.UTF16FromString(glyph)
	if err != nil || len(u) <= 1 {
		return false
	}
	var idx uint16 = 0xFFFF
	res, _, _ := procGetGlyphIndicesW.Call(
		hdc,
		uintptr(unsafe.Pointer(&u[0])),
		1,
		uintptr(unsafe.Pointer(&idx)),
		ggiMarkNonExistingGlyphs,
	)
	return res == 1 && idx != 0xFFFF
}

func createIconFont(hdc uintptr, heightPx int32) uintptr {
	// Prefer native Windows 11 Segoe Fluent Icons, fall back to Windows 10 Segoe MDL2 Assets.
	for _, face := range []string{"Segoe Fluent Icons", "Segoe MDL2 Assets"} {
		f := makeNamedFont(face, heightPx, fwNormal)
		if f == 0 {
			continue
		}
		old, _, _ := procSelectObject.Call(hdc, f)
		ok := fontHasGlyph(hdc, "\uE72C")
		procSelectObject.Call(hdc, old)
		if ok {
			return f
		}
		procDeleteObject.Call(f)
	}
	return 0
}

func drawTextRect(hdc uintptr, s string, r rect, flags uintptr) {
	u, err := windows.UTF16FromString(s)
	if err != nil || len(u) <= 1 {
		return
	}
	procDrawTextW.Call(hdc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&r)), flags)
}

func measureTextWidth(hdc uintptr, s string) int32 {
	u, err := windows.UTF16FromString(s)
	if err != nil || len(u) <= 1 {
		return 0
	}
	var sz sizeStruct
	procGetTextExtentPoint32.Call(hdc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&sz)))
	return sz.CX
}

func drawMenuIcon(hdc uintptr, action trayMenuAction, cx, cy, sz int32, color uintptr, penW int32) {
	if penW < 1 {
		penW = 1
	}
	pen, _, _ := procCreatePen.Call(psSolid, uintptr(penW), color)
	oldPen, _, _ := procSelectObject.Call(hdc, pen)
	hollow, _, _ := procGetStockObject.Call(nullBrush)
	oldBrush, _, _ := procSelectObject.Call(hdc, hollow)
	defer func() {
		procSelectObject.Call(hdc, oldBrush)
		procSelectObject.Call(hdc, oldPen)
		procDeleteObject.Call(pen)
	}()

	half := sz / 2
	switch action {
	case actionOpen:
		r := sz / 5
		procRoundRect.Call(hdc, uintptr(cx-half), uintptr(cy-half+1), uintptr(cx+half), uintptr(cy+half-1), uintptr(r*2), uintptr(r*2))
		barY := cy - half + sz/3
		procMoveToEx.Call(hdc, uintptr(cx-half+1), uintptr(barY), 0)
		procLineTo.Call(hdc, uintptr(cx+half-1), uintptr(barY))
	case actionQuickLog:
		arm := half - 1
		procMoveToEx.Call(hdc, uintptr(cx-arm), uintptr(cy), 0)
		procLineTo.Call(hdc, uintptr(cx+arm+1), uintptr(cy))
		procMoveToEx.Call(hdc, uintptr(cx), uintptr(cy-arm), 0)
		procLineTo.Call(hdc, uintptr(cx), uintptr(cy+arm+1))
	case actionRefresh:
		// Win32 GDI Arc sweeps counter-clockwise: start at top (cx, cy-r) -> end at right (cx+r, cy)
		// draws the full 270° refresh ring (top -> left -> bottom -> right) with top-right gap.
		r := half - 1
		procArc.Call(hdc, uintptr(cx-r), uintptr(cy-r), uintptr(cx+r+1), uintptr(cy+r+1), uintptr(cx+1), uintptr(cy-r), uintptr(cx+r), uintptr(cy-1))
		ax := cx + 1
		ay := cy - r
		procMoveToEx.Call(hdc, uintptr(ax-3), uintptr(ay-2), 0)
		procLineTo.Call(hdc, uintptr(ax), uintptr(ay))
		procLineTo.Call(hdc, uintptr(ax-1), uintptr(ay+3))
	case actionQuit:
		r := half - 1
		procArc.Call(hdc, uintptr(cx-r), uintptr(cy-r+1), uintptr(cx+r+1), uintptr(cy+r+1), uintptr(cx-r/2), uintptr(cy-r+2), uintptr(cx+r/2+1), uintptr(cy-r+2))
		procMoveToEx.Call(hdc, uintptr(cx), uintptr(cy-half), 0)
		procLineTo.Call(hdc, uintptr(cx), uintptr(cy+1))
	}
}

func (m *trayPopupMenu) paint() {
	var ps paintStruct
	hdc, _, _ := procBeginPaint.Call(m.hwnd, uintptr(unsafe.Pointer(&ps)))
	if hdc == 0 {
		return
	}
	defer procEndPaint.Call(m.hwnd, uintptr(unsafe.Pointer(&ps)))

	var cr rect
	procGetClientRect.Call(m.hwnd, uintptr(unsafe.Pointer(&cr)))
	width := cr.Right - cr.Left
	height := cr.Bottom - cr.Top
	if width <= 0 || height <= 0 {
		return
	}

	memDC, _, _ := procCreateCompatibleDC.Call(hdc)
	if memDC == 0 {
		return
	}
	defer procDeleteDC.Call(memDC)
	bmp, _, _ := procCreateCompatibleBmp.Call(hdc, uintptr(width), uintptr(height))
	if bmp == 0 {
		return
	}
	defer procDeleteObject.Call(bmp)
	oldBmp, _, _ := procSelectObject.Call(memDC, bmp)
	defer procSelectObject.Call(memDC, oldBmp)

	// Pure white background
	bgBrush, _, _ := procCreateSolidBrush.Call(rgb(255, 255, 255))
	procFillRect.Call(memDC, uintptr(unsafe.Pointer(&cr)), bgBrush)
	procDeleteObject.Call(bgBrush)

	procSetBkMode.Call(memDC, transparentBk)

	// On Windows 10 (no DWM rounded corner support), draw a crisp 1px outer frame.
	if !m.hasWin11Round {
		borderPen, _, _ := procCreatePen.Call(psSolid, 1, rgb(226, 226, 220))
		oldPen, _, _ := procSelectObject.Call(memDC, borderPen)
		hollow, _, _ := procGetStockObject.Call(nullBrush)
		oldBrush, _, _ := procSelectObject.Call(memDC, hollow)
		procRectangle.Call(memDC, 0, 0, uintptr(width), uintptr(height))
		procSelectObject.Call(memDC, oldBrush)
		procSelectObject.Call(memDC, oldPen)
		procDeleteObject.Call(borderPen)
	}

	// Compact Win11-scale fonts
	fontLabel := makeUIFont(m.scale(12), fwNormal)
	fontBold := makeUIFont(m.scale(12), fwSemibold)
	fontSmall := makeUIFont(m.scale(11), fwNormal)
	fontSmallBold := makeUIFont(m.scale(11), fwSemibold)
	defer procDeleteObject.Call(fontLabel)
	defer procDeleteObject.Call(fontBold)
	defer procDeleteObject.Call(fontSmall)
	defer procDeleteObject.Call(fontSmallBold)

	padX := m.scale(11)

	// ---------- Compact Progress Header ----------
	hdrRow := rect{Left: padX, Top: m.scale(8), Right: width - padX, Bottom: m.scale(24)}
	oldFont, _, _ := procSelectObject.Call(memDC, fontSmall)
	procSetTextColor.Call(memDC, rgb(113, 113, 122))
	drawTextRect(memDC, "今日", hdrRow, dtLeft|dtVCenter|dtSingleLine)

	isDone := m.hasSynced && m.targetSeconds > 0 && m.todaySeconds >= m.targetSeconds
	isPartial := m.hasSynced && m.todaySeconds > 0 && !isDone
	valueColor := rgb(24, 24, 27)
	if isDone {
		valueColor = rgb(27, 153, 98)
	} else if isPartial {
		valueColor = rgb(212, 130, 30)
	}

	if !m.hasSynced {
		procSetTextColor.Call(memDC, rgb(161, 161, 170))
		drawTextRect(memDC, "同步中...", hdrRow, dtRight|dtVCenter|dtSingleLine)
	} else {
		targetStr := " / " + dateutil.FormatHoursFixed(m.targetSeconds)
		todayStr := dateutil.FormatHoursFixed(m.todaySeconds)

		procSelectObject.Call(memDC, fontSmall)
		suffixW := measureTextWidth(memDC, targetStr)
		procSetTextColor.Call(memDC, rgb(161, 161, 170))
		drawTextRect(memDC, targetStr, hdrRow, dtRight|dtVCenter|dtSingleLine)

		procSelectObject.Call(memDC, fontSmallBold)
		procSetTextColor.Call(memDC, valueColor)
		todayRect := hdrRow
		todayRect.Right -= suffixW
		drawTextRect(memDC, todayStr, todayRect, dtRight|dtVCenter|dtSingleLine)
	}

	// 4px rounded progress bar
	trackY := m.scale(28)
	trackH := m.scale(4)
	trackL := padX
	trackR := width - padX
	trackW := trackR - trackL
	trackBrush, _, _ := procCreateSolidBrush.Call(rgb(236, 236, 232))
	noPen, _, _ := procCreatePen.Call(psSolid, 1, rgb(236, 236, 232))
	p0, _, _ := procSelectObject.Call(memDC, noPen)
	b0, _, _ := procSelectObject.Call(memDC, trackBrush)
	procRoundRect.Call(memDC, uintptr(trackL), uintptr(trackY), uintptr(trackR), uintptr(trackY+trackH), uintptr(trackH), uintptr(trackH))
	procSelectObject.Call(memDC, b0)
	procSelectObject.Call(memDC, p0)
	procDeleteObject.Call(trackBrush)
	procDeleteObject.Call(noPen)

	if m.hasSynced && m.todaySeconds > 0 && m.targetSeconds > 0 {
		ratio := float64(m.todaySeconds) / float64(m.targetSeconds)
		if ratio > 1 {
			ratio = 1
		}
		fillW := int32(float64(trackW) * ratio)
		if fillW < trackH {
			fillW = trackH
		}
		fillColor := rgb(212, 130, 30)
		if isDone {
			fillColor = rgb(27, 153, 98)
		}
		fb, _, _ := procCreateSolidBrush.Call(fillColor)
		fp, _, _ := procCreatePen.Call(psSolid, 1, fillColor)
		p1, _, _ := procSelectObject.Call(memDC, fp)
		b1, _, _ := procSelectObject.Call(memDC, fb)
		procRoundRect.Call(memDC, uintptr(trackL), uintptr(trackY), uintptr(trackL+fillW), uintptr(trackY+trackH), uintptr(trackH), uintptr(trackH))
		procSelectObject.Call(memDC, b1)
		procSelectObject.Call(memDC, p1)
		procDeleteObject.Call(fb)
		procDeleteObject.Call(fp)
	}

	drawDivider := func(yLogical int32) {
		y := m.scale(yLogical)
		dp, _, _ := procCreatePen.Call(psSolid, 1, rgb(240, 239, 234))
		op, _, _ := procSelectObject.Call(memDC, dp)
		procMoveToEx.Call(memDC, uintptr(m.scale(1)), uintptr(y), 0)
		procLineTo.Call(memDC, uintptr(width-m.scale(1)), uintptr(y))
		procSelectObject.Call(memDC, op)
		procDeleteObject.Call(dp)
	}

	drawDivider(popupHeaderH + 3)
	drawDivider(popupHeaderH + popupDividerH + popupRowH*3 + 3)

	// ---------- Compact Action Rows ----------
	iconFont := createIconFont(memDC, m.scale(12))
	if iconFont != 0 {
		defer procDeleteObject.Call(iconFont)
	}
	iconCX := m.scale(20)
	iconSz := m.scale(12)
	penW := m.scale(1)
	if m.dpi >= 144 {
		penW = 2
	}
	textLeft := m.scale(34)
	hoverPadX := m.scale(popupPadX)
	hoverRadius := m.scale(5)

	for i, it := range m.items {
		hovered := i == m.hoveredIdx
		if hovered {
			hr := rect{Left: hoverPadX, Top: m.scale(it.yTop), Right: width - hoverPadX, Bottom: m.scale(it.yBottom)}
			hColor := rgb(244, 244, 241)
			if it.danger {
				hColor = rgb(254, 242, 242)
			}
			hb, _, _ := procCreateSolidBrush.Call(hColor)
			hp, _, _ := procCreatePen.Call(psSolid, 1, hColor)
			op, _, _ := procSelectObject.Call(memDC, hp)
			ob, _, _ := procSelectObject.Call(memDC, hb)
			procRoundRect.Call(memDC, uintptr(hr.Left), uintptr(hr.Top), uintptr(hr.Right), uintptr(hr.Bottom), uintptr(hoverRadius), uintptr(hoverRadius))
			procSelectObject.Call(memDC, ob)
			procSelectObject.Call(memDC, op)
			procDeleteObject.Call(hb)
			procDeleteObject.Call(hp)
		}

		fg := rgb(24, 24, 27)
		iconColor := rgb(82, 82, 91)
		if it.danger {
			if hovered {
				fg = rgb(220, 38, 38)
				iconColor = rgb(220, 38, 38)
			} else {
				fg = rgb(82, 82, 91)
				iconColor = rgb(113, 113, 122)
			}
		} else if hovered {
			iconColor = rgb(24, 24, 27)
		}

		cy := (m.scale(it.yTop) + m.scale(it.yBottom)) / 2
		glyph := menuActionGlyph(it.id)
		if iconFont != 0 && glyph != "" {
			procSelectObject.Call(memDC, iconFont)
			procSetTextColor.Call(memDC, iconColor)
			ir := rect{
				Left:   iconCX - m.scale(9),
				Top:    m.scale(it.yTop),
				Right:  iconCX + m.scale(9),
				Bottom: m.scale(it.yBottom),
			}
			drawTextRect(memDC, glyph, ir, dtCenter|dtVCenter|dtSingleLine)
		} else {
			drawMenuIcon(memDC, it.id, iconCX, cy, iconSz, iconColor, penW)
		}

		if it.bold {
			procSelectObject.Call(memDC, fontBold)
		} else {
			procSelectObject.Call(memDC, fontLabel)
		}
		procSetTextColor.Call(memDC, fg)
		tr := rect{Left: textLeft, Top: m.scale(it.yTop), Right: width - m.scale(10), Bottom: m.scale(it.yBottom)}
		drawTextRect(memDC, it.label, tr, dtLeft|dtVCenter|dtSingleLine)
	}

	procSelectObject.Call(memDC, oldFont)
	procBitBlt.Call(hdc, 0, 0, uintptr(width), uintptr(height), memDC, 0, 0, srcCopy)
}

func trayPopupWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	m := activeTrayPopup
	if m != nil {
		switch msg {
		case wmSetCursor:
			if m.arrowCursor != 0 {
				procSetCursor.Call(m.arrowCursor)
				return 1
			}
		case wmEraseBkgnd:
			return 1
		case wmPaint:
			m.paint()
			return 0
		case wmMouseMove:
			y := int32(int16((lParam >> 16) & 0xFFFF))
			idx := m.hitTest(y)
			if idx != m.hoveredIdx {
				m.hoveredIdx = idx
				procInvalidateRect.Call(hwnd, 0, 0)
			}
			if !m.trackingMouse {
				tme := trackMouseEventStruct{
					CbSize:    uint32(unsafe.Sizeof(trackMouseEventStruct{})),
					DwFlags:   tmeLeave,
					HwndTrack: hwnd,
				}
				procTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
				m.trackingMouse = true
			}
			return 0
		case wmMouseLeave:
			m.trackingMouse = false
			if m.hoveredIdx != -1 {
				m.hoveredIdx = -1
				procInvalidateRect.Call(hwnd, 0, 0)
			}
			return 0
		case wmLButtonUpEx:
			y := int32(int16((lParam >> 16) & 0xFFFF))
			idx := m.hitTest(y)
			m.hide()
			if idx >= 0 && idx < len(m.items) && m.onAction != nil {
				m.onAction(m.items[idx].id)
			}
			return 0
		case wmActivate:
			if (wParam & 0xFFFF) == waInactive {
				m.hide()
			}
			return 0
		case wmKillFocus:
			m.hide()
			return 0
		case wmKeyDown:
			if wParam == vkEscape {
				m.hide()
				return 0
			}
		case wmDestroy:
			return 0
		}
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}
