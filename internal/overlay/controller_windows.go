//go:build windows

package overlay

import (
	"fmt"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	overlayWidth       = 256
	overlayHeight      = 72
	overlayCorner      = 28
	overlayBottomInset = 56
	overlayTimerID     = 1
	overlayTimerMS     = 33

	smCxscreen = 0
	smCyscreen = 1

	wmDestroy       = 0x0002
	wmClose         = 0x0010
	wmPaint         = 0x000F
	wmTimer         = 0x0113
	wmMouseActivate = 0x0021
	wmNCHitTest     = 0x0084
	wmApp           = 0x8000
	wmOverlayShow   = wmApp + 1
	wmOverlayHide   = wmApp + 2

	wsPopup = 0x80000000

	wsExLayered     = 0x00080000
	wsExTopmost     = 0x00000008
	wsExToolWindow  = 0x00000080
	wsExNoActivate  = 0x08000000
	wsExTransparent = 0x00000020

	swHide           = 0
	swShowNoActivate = 4
	swpNoSize        = 0x0001
	swpNoActivate    = 0x0010
	swpShowWindow    = 0x0040
	lwaAlpha         = 0x0002
	maNoActivate     = 3
	nullPen          = 8
)

var (
	overlayUser32               = windows.NewLazySystemDLL("user32.dll")
	overlayGDI32                = windows.NewLazySystemDLL("gdi32.dll")
	overlayKernel32             = windows.NewLazySystemDLL("kernel32.dll")
	pRegisterClassExW           = overlayUser32.NewProc("RegisterClassExW")
	pCreateWindowExW            = overlayUser32.NewProc("CreateWindowExW")
	pDefWindowProcW             = overlayUser32.NewProc("DefWindowProcW")
	pDestroyWindow              = overlayUser32.NewProc("DestroyWindow")
	pDispatchMessageW           = overlayUser32.NewProc("DispatchMessageW")
	pGetModuleHandleW           = overlayKernel32.NewProc("GetModuleHandleW")
	pGetMessageW                = overlayUser32.NewProc("GetMessageW")
	pGetSystemMetrics           = overlayUser32.NewProc("GetSystemMetrics")
	pInvalidateRect             = overlayUser32.NewProc("InvalidateRect")
	pPostMessageW               = overlayUser32.NewProc("PostMessageW")
	pPostQuitMessage            = overlayUser32.NewProc("PostQuitMessage")
	pSetLayeredWindowAttributes = overlayUser32.NewProc("SetLayeredWindowAttributes")
	pSetTimer                   = overlayUser32.NewProc("SetTimer")
	pKillTimer                  = overlayUser32.NewProc("KillTimer")
	pSetWindowPos               = overlayUser32.NewProc("SetWindowPos")
	pSetWindowRgn               = overlayUser32.NewProc("SetWindowRgn")
	pShowWindow                 = overlayUser32.NewProc("ShowWindow")
	pTranslateMessage           = overlayUser32.NewProc("TranslateMessage")

	pBeginPaint         = overlayUser32.NewProc("BeginPaint")
	pEndPaint           = overlayUser32.NewProc("EndPaint")
	pCreateSolidBrush   = overlayGDI32.NewProc("CreateSolidBrush")
	pCreateRoundRectRgn = overlayGDI32.NewProc("CreateRoundRectRgn")
	pDeleteObject       = overlayGDI32.NewProc("DeleteObject")
	pEllipse            = overlayGDI32.NewProc("Ellipse")
	pGetStockObject     = overlayGDI32.NewProc("GetStockObject")
	pRoundRect          = overlayGDI32.NewProc("RoundRect")
	pSelectObject       = overlayGDI32.NewProc("SelectObject")

	overlayClassOnce sync.Once
	overlayClassErr  error
	overlayWndProc   = windows.NewCallback(overlayWindowProc)
	overlayClassName = windows.StringToUTF16Ptr("TypedRecordingOverlay")
	overlayRegistry  sync.Map
)

type overlayPoint struct {
	X int32
	Y int32
}

type overlayMsg struct {
	HWnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      overlayPoint
}

type overlayRect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type overlayPaintStruct struct {
	Hdc         uintptr
	Erase       int32
	Paint       overlayRect
	Restore     int32
	IncUpdate   int32
	RGBReserved [32]byte
}

type overlayWndClassEx struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

type windowsController struct {
	hwnd    atomic.Uintptr
	closed  atomic.Bool
	done    chan struct{}
	stateMu sync.Mutex
	state   controllerState
	frame   frameState
}

func NewController() (Controller, error) {
	c := &windowsController{
		done:  make(chan struct{}),
		state: newControllerState(defaultDotCount),
		frame: frameState{DotOffsets: make([]float64, defaultDotCount)},
	}

	initErr := make(chan error, 1)
	go c.run(initErr)

	if err := <-initErr; err != nil {
		return nil, err
	}
	return c, nil
}

func (c *windowsController) Show() {
	c.post(wmOverlayShow)
}

func (c *windowsController) Hide() {
	c.post(wmOverlayHide)
}

func (c *windowsController) SetLevel(level float64) {
	c.stateMu.Lock()
	c.state.SetLevel(level)
	c.stateMu.Unlock()
}

func (c *windowsController) Close() error {
	if c.closed.Swap(true) {
		return nil
	}
	c.post(wmClose)
	<-c.done
	return nil
}

func (c *windowsController) post(message uint32) {
	hwnd := c.hwnd.Load()
	if hwnd == 0 {
		return
	}
	pPostMessageW.Call(hwnd, uintptr(message), 0, 0)
}

func (c *windowsController) run(initErr chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(c.done)

	if err := ensureOverlayClass(); err != nil {
		initErr <- err
		return
	}

	instance, err := overlayModuleHandle()
	if err != nil {
		initErr <- fmt.Errorf("overlay module handle: %w", err)
		return
	}

	hwnd, _, createErr := pCreateWindowExW.Call(
		uintptr(wsExLayered|wsExTopmost|wsExToolWindow|wsExNoActivate|wsExTransparent),
		uintptr(unsafe.Pointer(overlayClassName)),
		0,
		uintptr(wsPopup),
		0,
		0,
		overlayWidth,
		overlayHeight,
		0,
		0,
		uintptr(instance),
		0,
	)
	if hwnd == 0 {
		initErr <- fmt.Errorf("overlay window create: %w", createErr)
		return
	}

	c.hwnd.Store(hwnd)
	overlayRegistry.Store(hwnd, c)
	defer overlayRegistry.Delete(hwnd)

	applyOverlayShape(hwnd)
	positionOverlayWindow(hwnd, false)
	pSetLayeredWindowAttributes.Call(hwnd, 0, 236, lwaAlpha)
	pSetTimer.Call(hwnd, overlayTimerID, overlayTimerMS, 0)

	initErr <- nil

	var msg overlayMsg
	for {
		ret, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		switch int32(ret) {
		case -1:
			return
		case 0:
			return
		default:
			pTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
			pDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
		}
	}
}

func (c *windowsController) handleMessage(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmOverlayShow:
		positionOverlayWindow(hwnd, true)
		c.stateMu.Lock()
		c.state.Show()
		c.frame = c.state.Step()
		c.stateMu.Unlock()
		pShowWindow.Call(hwnd, swShowNoActivate)
		pInvalidateRect.Call(hwnd, 0, 0)
		return 0
	case wmOverlayHide:
		c.stateMu.Lock()
		c.state.Hide()
		c.frame = c.state.Step()
		c.stateMu.Unlock()
		pShowWindow.Call(hwnd, swHide)
		return 0
	case wmTimer:
		c.stateMu.Lock()
		c.frame = c.state.Step()
		visible := c.frame.Visible
		c.stateMu.Unlock()
		if visible {
			pInvalidateRect.Call(hwnd, 0, 0)
		}
		return 0
	case wmPaint:
		c.paint(hwnd)
		return 0
	case wmNCHitTest:
		return ^uintptr(0)
	case wmMouseActivate:
		return maNoActivate
	case wmClose:
		pDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		pKillTimer.Call(hwnd, overlayTimerID)
		pPostQuitMessage.Call(0)
		return 0
	default:
		ret, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
		return ret
	}
}

func (c *windowsController) paint(hwnd uintptr) {
	var ps overlayPaintStruct
	hdc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	if hdc == 0 {
		return
	}
	defer pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))

	shadowBrush, _, _ := pCreateSolidBrush.Call(rgb(19, 27, 41))
	if shadowBrush == 0 {
		return
	}
	defer pDeleteObject.Call(shadowBrush)

	backgroundBrush, _, _ := pCreateSolidBrush.Call(rgb(236, 241, 247))
	if backgroundBrush == 0 {
		return
	}
	defer pDeleteObject.Call(backgroundBrush)

	accentBrush, _, _ := pCreateSolidBrush.Call(rgb(88, 160, 255))
	if accentBrush == 0 {
		return
	}
	defer pDeleteObject.Call(accentBrush)

	dotBrush, _, _ := pCreateSolidBrush.Call(rgb(39, 58, 86))
	if dotBrush == 0 {
		return
	}
	defer pDeleteObject.Call(dotBrush)

	nullPenHandle, _, _ := pGetStockObject.Call(nullPen)
	oldBrush, _, _ := pSelectObject.Call(hdc, backgroundBrush)
	oldPen, _, _ := pSelectObject.Call(hdc, nullPenHandle)
	frame := c.snapshot()
	pSelectObject.Call(hdc, shadowBrush)
	pRoundRect.Call(hdc, 8, 10, overlayWidth-8, overlayHeight-4, overlayCorner, overlayCorner)

	pSelectObject.Call(hdc, backgroundBrush)
	pRoundRect.Call(hdc, 0, 0, overlayWidth-12, overlayHeight-10, overlayCorner, overlayCorner)

	pSelectObject.Call(hdc, accentBrush)
	drawDots(hdc, glowOffsets(frame.DotOffsets))

	pSelectObject.Call(hdc, dotBrush)
	drawDots(hdc, frame.DotOffsets)

	pSelectObject.Call(hdc, oldBrush)
	pSelectObject.Call(hdc, oldPen)
}

func (c *windowsController) snapshot() frameState {
	c.stateMu.Lock()
	defer c.stateMu.Unlock()

	offsets := make([]float64, len(c.frame.DotOffsets))
	copy(offsets, c.frame.DotOffsets)
	return frameState{
		Visible:    c.frame.Visible,
		DotOffsets: offsets,
	}
}

func ensureOverlayClass() error {
	overlayClassOnce.Do(func() {
		instance, err := overlayModuleHandle()
		if err != nil {
			overlayClassErr = fmt.Errorf("overlay class module handle: %w", err)
			return
		}

		wc := overlayWndClassEx{
			Size:      uint32(unsafe.Sizeof(overlayWndClassEx{})),
			WndProc:   overlayWndProc,
			Instance:  uintptr(instance),
			ClassName: overlayClassName,
		}
		atom, _, regErr := pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		if atom == 0 && regErr != windows.ERROR_CLASS_ALREADY_EXISTS {
			overlayClassErr = fmt.Errorf("overlay class register: %w", regErr)
		}
	})
	return overlayClassErr
}

func overlayModuleHandle() (uintptr, error) {
	handle, _, err := pGetModuleHandleW.Call(0)
	if handle == 0 {
		return 0, err
	}
	return handle, nil
}

func applyOverlayShape(hwnd uintptr) {
	region, _, _ := pCreateRoundRectRgn.Call(0, 0, overlayWidth+1, overlayHeight+1, overlayCorner, overlayCorner)
	if region != 0 {
		pSetWindowRgn.Call(hwnd, region, 1)
	}
}

func positionOverlayWindow(hwnd uintptr, show bool) {
	screenWidth, _, _ := pGetSystemMetrics.Call(smCxscreen)
	screenHeight, _, _ := pGetSystemMetrics.Call(smCyscreen)
	x := int32(screenWidth)/2 - overlayWidth/2
	y := int32(screenHeight) - overlayHeight - overlayBottomInset
	flags := uintptr(swpNoActivate)
	if show {
		flags |= swpShowWindow
	}
	pSetWindowPos.Call(hwnd, ^uintptr(0), uintptr(x), uintptr(y), overlayWidth, overlayHeight, flags)
}

func drawDots(hdc uintptr, offsets []float64) {
	if len(offsets) == 0 {
		return
	}

	const (
		dotDiameter = 12
		sideInset   = 30
	)

	usableWidth := overlayWidth - sideInset*2 - dotDiameter
	step := float64(usableWidth) / math.Max(float64(len(offsets)-1), 1)
	baseY := float64(overlayHeight - 22 - dotDiameter)

	for i, offset := range offsets {
		x := float64(sideInset) + step*float64(i)
		y := baseY - offset
		left := int32(math.Round(x))
		top := int32(math.Round(y))
		pEllipse.Call(
			hdc,
			uintptr(left),
			uintptr(top),
			uintptr(left+dotDiameter),
			uintptr(top+dotDiameter),
		)
	}
}

func glowOffsets(offsets []float64) []float64 {
	glow := make([]float64, len(offsets))
	for i, offset := range offsets {
		glow[i] = offset + 2.5
	}
	return glow
}

func overlayWindowProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	if value, ok := overlayRegistry.Load(hwnd); ok {
		return value.(*windowsController).handleMessage(hwnd, msg, wParam, lParam)
	}
	ret, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

func rgb(r, g, b byte) uintptr {
	return uintptr(r) | uintptr(g)<<8 | uintptr(b)<<16
}
