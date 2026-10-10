//go:build windows

package overlay

import (
	"fmt"
	"image"
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/nicewook/typed/internal/capsule"
	"golang.org/x/sys/windows"
)

// The overlay is a per-pixel-alpha layered window: each tick renders the
// capsule into a 32-bit DIB and hands it to UpdateLayeredWindow, so the pill
// gets smooth edges and a soft shadow over any background.
const (
	overlayWidth       = 188
	overlayHeight      = 76
	overlayBottomInset = 52
	overlayTimerID     = 1
	overlayTimerMS     = 33

	smCxscreen = 0
	smCyscreen = 1

	wmDestroy       = 0x0002
	wmClose         = 0x0010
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
	swpNoActivate    = 0x0010
	swpShowWindow    = 0x0040
	maNoActivate     = 3

	ulwAlpha    = 0x00000002
	acSrcOver   = 0x00
	acSrcAlpha  = 0x01
	dibRGBColor = 0
)

var (
	overlayUser32     = windows.NewLazySystemDLL("user32.dll")
	overlayGDI32      = windows.NewLazySystemDLL("gdi32.dll")
	overlayKernel32   = windows.NewLazySystemDLL("kernel32.dll")
	pRegisterClassExW = overlayUser32.NewProc("RegisterClassExW")
	pCreateWindowExW  = overlayUser32.NewProc("CreateWindowExW")
	pDefWindowProcW   = overlayUser32.NewProc("DefWindowProcW")
	pDestroyWindow    = overlayUser32.NewProc("DestroyWindow")
	pDispatchMessageW = overlayUser32.NewProc("DispatchMessageW")
	pGetModuleHandleW = overlayKernel32.NewProc("GetModuleHandleW")
	pGetMessageW      = overlayUser32.NewProc("GetMessageW")
	pGetSystemMetrics = overlayUser32.NewProc("GetSystemMetrics")
	pPostMessageW     = overlayUser32.NewProc("PostMessageW")
	pPostQuitMessage  = overlayUser32.NewProc("PostQuitMessage")
	pSetTimer         = overlayUser32.NewProc("SetTimer")
	pKillTimer        = overlayUser32.NewProc("KillTimer")
	pSetWindowPos     = overlayUser32.NewProc("SetWindowPos")
	pShowWindow       = overlayUser32.NewProc("ShowWindow")
	pTranslateMessage = overlayUser32.NewProc("TranslateMessage")
	pGetDC            = overlayUser32.NewProc("GetDC")
	pReleaseDC        = overlayUser32.NewProc("ReleaseDC")
	pUpdateLayered    = overlayUser32.NewProc("UpdateLayeredWindow")

	pCreateCompatibleDC = overlayGDI32.NewProc("CreateCompatibleDC")
	pCreateDIBSection   = overlayGDI32.NewProc("CreateDIBSection")
	pDeleteDC           = overlayGDI32.NewProc("DeleteDC")
	pDeleteObject       = overlayGDI32.NewProc("DeleteObject")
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

type overlaySize struct {
	CX int32
	CY int32
}

type overlayMsg struct {
	HWnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      overlayPoint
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

type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

type blendFunction struct {
	BlendOp             byte
	BlendFlags          byte
	SourceConstantAlpha byte
	AlphaFormat         byte
}

// surface is the offscreen DIB the overlay paints into.
type surface struct {
	dc     uintptr
	bitmap uintptr
	old    uintptr
	pixels []byte // BGRA, premultiplied, top-down
	canvas *image.RGBA
}

type windowsController struct {
	hwnd    atomic.Uintptr
	closed  atomic.Bool
	done    chan struct{}
	stateMu sync.Mutex
	state   controllerState
	frame   frameState
	surf    *surface
}

func NewController() (Controller, error) {
	c := &windowsController{
		done:  make(chan struct{}),
		state: newControllerState(),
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

	surf, err := newSurface(overlayWidth, overlayHeight)
	if err != nil {
		pDestroyWindow.Call(hwnd)
		initErr <- err
		return
	}
	c.surf = surf
	defer surf.release()

	c.hwnd.Store(hwnd)
	overlayRegistry.Store(hwnd, c)
	defer overlayRegistry.Delete(hwnd)

	positionOverlayWindow(hwnd, false)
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
		positionOverlayWindow(hwnd, false)
		c.stateMu.Lock()
		c.state.Show()
		c.frame = c.state.Step()
		c.stateMu.Unlock()
		c.render(hwnd)
		pShowWindow.Call(hwnd, swShowNoActivate)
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
			c.render(hwnd)
		}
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

// render draws the current frame and pushes it to the layered window.
func (c *windowsController) render(hwnd uintptr) {
	if c.surf == nil {
		return
	}
	c.stateMu.Lock()
	frame := c.frame
	c.stateMu.Unlock()

	capsule.DrawOverlay(c.surf.canvas, capsule.Frame{
		Level:     frame.Level,
		Time:      frame.Time,
		Recording: true,
	})
	c.surf.flush()

	screenDC, _, _ := pGetDC.Call(0)
	defer pReleaseDC.Call(0, screenDC)
	size := overlaySize{CX: overlayWidth, CY: overlayHeight}
	src := overlayPoint{}
	blend := blendFunction{BlendOp: acSrcOver, SourceConstantAlpha: 255, AlphaFormat: acSrcAlpha}
	pUpdateLayered.Call(
		hwnd,
		screenDC,
		0, // keep the current position
		uintptr(unsafe.Pointer(&size)),
		c.surf.dc,
		uintptr(unsafe.Pointer(&src)),
		0,
		uintptr(unsafe.Pointer(&blend)),
		ulwAlpha,
	)
}

func newSurface(width, height int) (*surface, error) {
	dc, _, err := pCreateCompatibleDC.Call(0)
	if dc == 0 {
		return nil, fmt.Errorf("overlay memory DC: %w", err)
	}
	header := bitmapInfoHeader{
		Size:     uint32(unsafe.Sizeof(bitmapInfoHeader{})),
		Width:    int32(width),
		Height:   -int32(height), // negative = top-down rows
		Planes:   1,
		BitCount: 32,
	}
	var bits unsafe.Pointer
	bitmap, _, err := pCreateDIBSection.Call(dc, uintptr(unsafe.Pointer(&header)), dibRGBColor, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bitmap == 0 || bits == nil {
		pDeleteDC.Call(dc)
		return nil, fmt.Errorf("overlay DIB section: %w", err)
	}
	old, _, _ := pSelectObject.Call(dc, bitmap)
	return &surface{
		dc:     dc,
		bitmap: bitmap,
		old:    old,
		pixels: unsafe.Slice((*byte)(bits), width*height*4),
		canvas: image.NewRGBA(image.Rect(0, 0, width, height)),
	}, nil
}

// flush copies the RGBA canvas into the DIB as premultiplied BGRA.
func (s *surface) flush() {
	src := s.canvas.Pix
	for i := 0; i+3 < len(src) && i+3 < len(s.pixels); i += 4 {
		s.pixels[i] = src[i+2]
		s.pixels[i+1] = src[i+1]
		s.pixels[i+2] = src[i]
		s.pixels[i+3] = src[i+3]
	}
}

func (s *surface) release() {
	pSelectObject.Call(s.dc, s.old)
	pDeleteObject.Call(s.bitmap)
	pDeleteDC.Call(s.dc)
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

func overlayWindowProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	if value, ok := overlayRegistry.Load(hwnd); ok {
		return value.(*windowsController).handleMessage(hwnd, msg, wParam, lParam)
	}
	ret, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}
