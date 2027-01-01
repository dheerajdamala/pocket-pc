//go:build windows

package privacy

import (
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

var (
	user32                          = syscall.NewLazyDLL("user32.dll")
	kernel32                        = syscall.NewLazyDLL("kernel32.dll")
	gdi32                           = syscall.NewLazyDLL("gdi32.dll")
	procGetModuleHandleW            = kernel32.NewProc("GetModuleHandleW")
	procRegisterClassExW            = user32.NewProc("RegisterClassExW")
	procCreateWindowExW             = user32.NewProc("CreateWindowExW")
	procDestroyWindow               = user32.NewProc("DestroyWindow")
	procShowWindow                  = user32.NewProc("ShowWindow")
	procDefWindowProcW              = user32.NewProc("DefWindowProcW")
	procGetMessageW                 = user32.NewProc("GetMessageW")
	procTranslateMessage            = user32.NewProc("TranslateMessage")
	procDispatchMessageW            = user32.NewProc("DispatchMessageW")
	procPostMessageW                = user32.NewProc("PostMessageW")
	procPostQuitMessage             = user32.NewProc("PostQuitMessage")
	procGetSystemMetrics            = user32.NewProc("GetSystemMetrics")
	procSetLayeredWindowAttributes  = user32.NewProc("SetLayeredWindowAttributes")
	procSetWindowDisplayAffinity    = user32.NewProc("SetWindowDisplayAffinity")
	procGetStockObject              = gdi32.NewProc("GetStockObject")
)

const (
	wsPopup           = 0x80000000
	wsExTopmost       = 0x00000008
	wsExToolWindow    = 0x00000080
	wsExLayered       = 0x00080000
	wsExTransparent   = 0x00000020
	wsExNoActivate    = 0x08000000
	swShowNoActivate  = 4
	lwaAlpha          = 0x00000002
	wdaExcludeCapture = 0x00000011 // Windows 10 2004+ / 11: visible on physical monitor, excluded from DXGI capture
	wmDestroy         = 0x0002
	wmClose           = 0x0010
	blackBrush        = 4
	smXVirtualScreen  = 76
	smYVirtualScreen  = 77
	smCXVirtualScreen = 78
	smCYVirtualScreen = 79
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

type point struct {
	X, Y int32
}

type msgStruct struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

var (
	registerOnce sync.Once
	classNamePtr *uint16
	wndProcCB    = syscall.NewCallback(func(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
		if msg == wmDestroy {
			procPostQuitMessage.Call(0)
			return 0
		}
		r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
		return r
	})
)

// Overlay blanks the physical Windows display with a topmost click-through black window
// excluded from screen capture (WDA_EXCLUDEFROMCAPTURE), keeping remote viewing clear.
type Overlay struct {
	mu      sync.Mutex
	enabled bool
	hwnd    uintptr
	done    chan struct{}
}

func New() *Overlay {
	return &Overlay{}
}

func (o *Overlay) IsEnabled() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.enabled
}

func (o *Overlay) SetEnabled(enable bool) error {
	if enable {
		return o.Enable()
	}
	o.Disable()
	return nil
}

func (o *Overlay) Enable() error {
	o.mu.Lock()
	if o.enabled {
		o.mu.Unlock()
		return nil
	}
	ready := make(chan error, 1)
	done := make(chan struct{})
	o.done = done
	o.enabled = true
	o.mu.Unlock()

	go func() {
		defer close(done)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		hInst, _, _ := procGetModuleHandleW.Call(0)
		registerOnce.Do(func() {
			classNamePtr, _ = syscall.UTF16PtrFromString("PocketPCPrivacyOverlay")
			wc := wndClassExW{
				CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
				LpfnWndProc:   wndProcCB,
				HInstance:     hInst,
				HbrBackground: getBlackBrush(),
				LpszClassName: classNamePtr,
			}
			procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		})

		vx, _, _ := procGetSystemMetrics.Call(smXVirtualScreen)
		vy, _, _ := procGetSystemMetrics.Call(smYVirtualScreen)
		vw, _, _ := procGetSystemMetrics.Call(smCXVirtualScreen)
		vh, _, _ := procGetSystemMetrics.Call(smCYVirtualScreen)
		if int32(vw) <= 0 || int32(vh) <= 0 {
			vx, vy, vw, vh = 0, 0, 1920, 1080
		}

		title, _ := syscall.UTF16PtrFromString("PocketPC Privacy Screen")
		hwnd, _, err := procCreateWindowExW.Call(
			wsExTopmost|wsExToolWindow|wsExLayered|wsExTransparent|wsExNoActivate,
			uintptr(unsafe.Pointer(classNamePtr)),
			uintptr(unsafe.Pointer(title)),
			wsPopup,
			vx, vy, vw, vh,
			0, 0, hInst, 0,
		)
		if hwnd == 0 {
			o.mu.Lock()
			o.enabled = false
			o.hwnd = 0
			o.mu.Unlock()
			ready <- fmt.Errorf("CreateWindowExW failed: %v", err)
			return
		}

		procSetLayeredWindowAttributes.Call(hwnd, 0, 255, lwaAlpha)
		// Exclude overlay from DXGI capture so the remote phone still sees the real desktop
		procSetWindowDisplayAffinity.Call(hwnd, wdaExcludeCapture)
		procShowWindow.Call(hwnd, swShowNoActivate)

		o.mu.Lock()
		o.hwnd = hwnd
		o.mu.Unlock()
		ready <- nil

		var m msgStruct
		for {
			ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
			if int32(ret) <= 0 {
				break
			}
			procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
			procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
		}

		o.mu.Lock()
		o.hwnd = 0
		o.enabled = false
		o.mu.Unlock()
	}()

	return <-ready
}

func (o *Overlay) Disable() {
	o.mu.Lock()
	hwnd := o.hwnd
	done := o.done
	o.enabled = false
	o.hwnd = 0
	o.done = nil
	o.mu.Unlock()

	if hwnd != 0 {
		procPostMessageW.Call(hwnd, wmClose, 0, 0)
	}
	if done != nil {
		<-done
	}
}

func (o *Overlay) Close() {
	o.Disable()
}

func getBlackBrush() uintptr {
	b, _, _ := procGetStockObject.Call(blackBrush)
	return b
}
