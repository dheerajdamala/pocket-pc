//go:build windows

package capture

import (
	"fmt"
	"syscall"
	"unsafe"
)

var (
	user32               = syscall.NewLazyDLL("user32.dll")
	gdi32                = syscall.NewLazyDLL("gdi32.dll")
	procGetDC            = user32.NewProc("GetDC")
	procReleaseDC        = user32.NewProc("ReleaseDC")
	procEnumDisplayMon   = user32.NewProc("EnumDisplayMonitors")
	procGetMonitorInfoW  = user32.NewProc("GetMonitorInfoW")
	procCreateCompDC     = gdi32.NewProc("CreateCompatibleDC")
	procCreateCompBitmap = gdi32.NewProc("CreateCompatibleBitmap")
	procSelectObject     = gdi32.NewProc("SelectObject")
	procBitBlt           = gdi32.NewProc("BitBlt")
	procGetDIBits        = gdi32.NewProc("GetDIBits")
	procDeleteObject     = gdi32.NewProc("DeleteObject")
	procDeleteDC         = gdi32.NewProc("DeleteDC")
)

const (
	srccopy        = 0x00CC0020
	dibRGBColors   = 0
	biRGB          = 0
	captureBltFlag = 0x40000000
)

type rect struct {
	Left, Top, Right, Bottom int32
}

type monitorInfo struct {
	CbSize    uint32
	RcMonitor rect
	RcWork    rect
	DwFlags   uint32
}

type bitmapInfoHeader struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

type bitmapInfo struct {
	BmiHeader bitmapInfoHeader
	BmiColors [1]uint32
}

type GDICapturer struct {
	monitors []rect
	selected int
}

func NewGDICapturer() (*GDICapturer, error) {
	c := &GDICapturer{}
	if err := c.refreshMonitors(); err != nil {
		return nil, err
	}
	if len(c.monitors) == 0 {
		return nil, fmt.Errorf("no display monitors found")
	}
	return c, nil
}

func (g *GDICapturer) Name() string      { return "GDI-BitBlt" }
func (g *GDICapturer) MonitorCount() int { return len(g.monitors) }

func (g *GDICapturer) SelectMonitor(index int) error {
	if index < 0 || index >= len(g.monitors) {
		return fmt.Errorf("monitor index %d out of range", index)
	}
	g.selected = index
	return nil
}

func (g *GDICapturer) Bounds() (int, int) {
	if g.selected >= len(g.monitors) {
		return 0, 0
	}
	r := g.monitors[g.selected]
	return int(r.Right - r.Left), int(r.Bottom - r.Top)
}

func (g *GDICapturer) refreshMonitors() error {
	var mons []rect
	cb := syscall.NewCallback(func(hMon uintptr, hdc uintptr, lprc *rect, dwData uintptr) uintptr {
		var mi monitorInfo
		mi.CbSize = uint32(unsafe.Sizeof(mi))
		r1, _, _ := procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi)))
		if r1 != 0 {
			mons = append(mons, mi.RcMonitor)
		}
		return 1
	})
	_, _, _ = procEnumDisplayMon.Call(0, 0, cb, 0)
	g.monitors = mons
	return nil
}

func (g *GDICapturer) CaptureBGRA(dst []byte) (int, int, bool, []byte, error) {
	if g.selected >= len(g.monitors) {
		return 0, 0, false, dst, fmt.Errorf("invalid monitor selection")
	}
	r := g.monitors[g.selected]
	w := int(r.Right - r.Left)
	h := int(r.Bottom - r.Top)
	if w <= 0 || h <= 0 {
		return 0, 0, false, dst, fmt.Errorf("invalid monitor dimensions %dx%d", w, h)
	}

	needed := w * h * 4
	if cap(dst) < needed {
		dst = make([]byte, needed)
	} else {
		dst = dst[:needed]
	}

	hdcScreen, _, err := procGetDC.Call(0)
	if hdcScreen == 0 {
		return 0, 0, false, dst, fmt.Errorf("GetDC failed: %w", err)
	}
	defer procReleaseDC.Call(0, hdcScreen)

	hdcMem, _, err := procCreateCompDC.Call(hdcScreen)
	if hdcMem == 0 {
		return 0, 0, false, dst, fmt.Errorf("CreateCompatibleDC failed: %w", err)
	}
	defer procDeleteDC.Call(hdcMem)

	hBmp, _, err := procCreateCompBitmap.Call(hdcScreen, uintptr(w), uintptr(h))
	if hBmp == 0 {
		return 0, 0, false, dst, fmt.Errorf("CreateCompatibleBitmap failed: %w", err)
	}
	defer procDeleteObject.Call(hBmp)

	oldObj, _, _ := procSelectObject.Call(hdcMem, hBmp)
	defer procSelectObject.Call(hdcMem, oldObj)

	ok, _, err := procBitBlt.Call(
		hdcMem, 0, 0, uintptr(w), uintptr(h),
		hdcScreen, uintptr(r.Left), uintptr(r.Top),
		srccopy|captureBltFlag,
	)
	if ok == 0 {
		return 0, 0, false, dst, fmt.Errorf("BitBlt failed: %w", err)
	}

	bi := bitmapInfo{
		BmiHeader: bitmapInfoHeader{
			BiSize:        uint32(unsafe.Sizeof(bitmapInfoHeader{})),
			BiWidth:       int32(w),
			BiHeight:      -int32(h), // top-down
			BiPlanes:      1,
			BiBitCount:    32,
			BiCompression: biRGB,
		},
	}

	lines, _, err := procGetDIBits.Call(
		hdcMem, hBmp, 0, uintptr(h),
		uintptr(unsafe.Pointer(&dst[0])),
		uintptr(unsafe.Pointer(&bi)),
		dibRGBColors,
	)
	if lines == 0 {
		return 0, 0, false, dst, fmt.Errorf("GetDIBits failed: %w", err)
	}
	return w, h, true, dst, nil
}

func (g *GDICapturer) Close() error { return nil }
