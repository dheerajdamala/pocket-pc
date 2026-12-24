//go:build windows

package capture

import (
	"fmt"
	"syscall"
	"unsafe"
)

var (
	d3d11                   = syscall.NewLazyDLL("d3d11.dll")
	procD3D11CreateDevice   = d3d11.NewProc("D3D11CreateDevice")
)

const (
	d3dDriverTypeHardware = 1
	d3d11SDKVersion       = 7
	d3d11UsageStaging     = 3
	d3d11CPUAccessRead    = 0x20000
	d3d11MapRead          = 1

	dxgiErrorWaitTimeout = 0x887A0027
	dxgiErrorAccessLost  = 0x887A0026
)

type guid struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

var (
	iidIDXGIDevice     = guid{0x54ec77fa, 0x1377, 0x44e6, [8]byte{0x8c, 0x32, 0x88, 0xfd, 0x5f, 0x44, 0xc8, 0x4c}}
	iidIDXGIOutput1    = guid{0x00cddea8, 0x939b, 0x4b83, [8]byte{0xa3, 0x40, 0xa6, 0x85, 0x22, 0x66, 0x66, 0xcc}}
	iidID3D11Texture2D = guid{0x6f15aaf2, 0xd208, 0x4e89, [8]byte{0x9a, 0xb4, 0x48, 0x95, 0x35, 0xd3, 0x4f, 0x9c}}
)

type comObj struct {
	vtbl *uintptr
}

func (o *comObj) call(index int, args ...uintptr) uintptr {
	vt := (*[128]uintptr)(unsafe.Pointer(o.vtbl))
	all := make([]uintptr, 0, 1+len(args))
	all = append(all, uintptr(unsafe.Pointer(o)))
	all = append(all, args...)
	r1, _, _ := syscall.SyscallN(vt[index], all...)
	return r1
}

func (o *comObj) release() {
	if o != nil {
		o.call(2)
	}
}

type d3d11Texture2DDesc struct {
	Width          uint32
	Height         uint32
	MipLevels      uint32
	ArraySize      uint32
	Format         uint32
	SampleDesc     [2]uint32
	Usage          uint32
	BindFlags      uint32
	CPUAccessFlags uint32
	MiscFlags      uint32
}

type d3d11MappedSubresource struct {
	PData      uintptr
	RowPitch   uint32
	DepthPitch uint32
}

type dxgiOutputDuplFrameInfo struct {
	LastPresentTime           int64
	LastMouseUpdateTime       int64
	AccumulatedFrames         uint32
	RectsCoalesced            int32
	ProtectedContentMaskedOut int32
	PointerPosition           [3]int32
	TotalMetadataBufferSize   uint32
	PointerShapeBufferSize    uint32
}

type DXGICapturer struct {
	device       *comObj
	context      *comObj
	dupl         *comObj
	staging      *comObj
	width        int
	height       int
	monitorIndex int
	monitorCount int
}

func NewDXGICapturer() (*DXGICapturer, error) {
	c := &DXGICapturer{}
	if err := c.init(0); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

func (d *DXGICapturer) Name() string      { return "DXGI-DesktopDuplication" }
func (d *DXGICapturer) MonitorCount() int { return d.monitorCount }
func (d *DXGICapturer) Bounds() (int, int) {
	return d.width, d.height
}

func (d *DXGICapturer) SelectMonitor(index int) error {
	if index == d.monitorIndex && d.dupl != nil {
		return nil
	}
	d.Close()
	return d.init(index)
}

func (d *DXGICapturer) init(monIdx int) error {
	var dev, ctx *comObj
	hr, _, _ := procD3D11CreateDevice.Call(
		0, d3dDriverTypeHardware, 0, 0, 0, 0, d3d11SDKVersion,
		uintptr(unsafe.Pointer(&dev)), 0, uintptr(unsafe.Pointer(&ctx)),
	)
	if int32(hr) < 0 || dev == nil || ctx == nil {
		return fmt.Errorf("D3D11CreateDevice failed: 0x%08x", uint32(hr))
	}
	d.device = dev
	d.context = ctx

	var dxgiDev *comObj
	if hr := dev.call(0, uintptr(unsafe.Pointer(&iidIDXGIDevice)), uintptr(unsafe.Pointer(&dxgiDev))); int32(hr) < 0 {
		return fmt.Errorf("QueryInterface IDXGIDevice failed: 0x%08x", uint32(hr))
	}
	defer dxgiDev.release()

	var adapter *comObj
	if hr := dxgiDev.call(7, uintptr(unsafe.Pointer(&adapter))); int32(hr) < 0 {
		return fmt.Errorf("GetAdapter failed: 0x%08x", uint32(hr))
	}
	defer adapter.release()

	// Count outputs
	count := 0
	for i := 0; i < 16; i++ {
		var out *comObj
		if hr := adapter.call(7, uintptr(i), uintptr(unsafe.Pointer(&out))); int32(hr) < 0 {
			break
		}
		out.release()
		count++
	}
	if count == 0 {
		return fmt.Errorf("no DXGI outputs found")
	}
	d.monitorCount = count
	if monIdx < 0 || monIdx >= count {
		monIdx = 0
	}
	d.monitorIndex = monIdx

	var output *comObj
	if hr := adapter.call(7, uintptr(monIdx), uintptr(unsafe.Pointer(&output))); int32(hr) < 0 {
		return fmt.Errorf("EnumOutputs(%d) failed: 0x%08x", monIdx, uint32(hr))
	}
	defer output.release()

	var output1 *comObj
	if hr := output.call(0, uintptr(unsafe.Pointer(&iidIDXGIOutput1)), uintptr(unsafe.Pointer(&output1))); int32(hr) < 0 {
		return fmt.Errorf("QueryInterface IDXGIOutput1 failed: 0x%08x", uint32(hr))
	}
	defer output1.release()

	var dupl *comObj
	if hr := output1.call(22, uintptr(unsafe.Pointer(dev)), uintptr(unsafe.Pointer(&dupl))); int32(hr) < 0 {
		return fmt.Errorf("DuplicateOutput failed: 0x%08x", uint32(hr))
	}
	d.dupl = dupl
	return nil
}

func (d *DXGICapturer) CaptureBGRA(dst []byte) (int, int, bool, []byte, error) {
	if d.dupl == nil {
		if err := d.init(d.monitorIndex); err != nil {
			return 0, 0, false, dst, err
		}
	}

	var frameInfo dxgiOutputDuplFrameInfo
	var desktopRes *comObj
	hr := d.dupl.call(8, 33, uintptr(unsafe.Pointer(&frameInfo)), uintptr(unsafe.Pointer(&desktopRes)))
	if uint32(hr) == dxgiErrorWaitTimeout {
		return d.width, d.height, false, dst, nil
	}
	if uint32(hr) == dxgiErrorAccessLost {
		d.Close()
		_ = d.init(d.monitorIndex)
		return d.width, d.height, false, dst, nil
	}
	if int32(hr) < 0 || desktopRes == nil {
		return 0, 0, false, dst, fmt.Errorf("AcquireNextFrame failed: 0x%08x", uint32(hr))
	}
	defer d.dupl.call(14) // ReleaseFrame
	defer desktopRes.release()

	var tex *comObj
	if hr := desktopRes.call(0, uintptr(unsafe.Pointer(&iidID3D11Texture2D)), uintptr(unsafe.Pointer(&tex))); int32(hr) < 0 {
		return 0, 0, false, dst, fmt.Errorf("QueryInterface ID3D11Texture2D failed: 0x%08x", uint32(hr))
	}
	defer tex.release()

	var desc d3d11Texture2DDesc
	tex.call(10, uintptr(unsafe.Pointer(&desc)))
	w, h := int(desc.Width), int(desc.Height)
	if w <= 0 || h <= 0 {
		return 0, 0, false, dst, fmt.Errorf("invalid texture size %dx%d", w, h)
	}

	// Recreate staging texture on first frame or resolution change
	if d.staging == nil || d.width != w || d.height != h {
		if d.staging != nil {
			d.staging.release()
			d.staging = nil
		}
		stagingDesc := desc
		stagingDesc.Usage = d3d11UsageStaging
		stagingDesc.BindFlags = 0
		stagingDesc.CPUAccessFlags = d3d11CPUAccessRead
		stagingDesc.MiscFlags = 0
		var st *comObj
		if hr := d.device.call(5, uintptr(unsafe.Pointer(&stagingDesc)), 0, uintptr(unsafe.Pointer(&st))); int32(hr) < 0 {
			return 0, 0, false, dst, fmt.Errorf("CreateTexture2D staging failed: 0x%08x", uint32(hr))
		}
		d.staging = st
		d.width = w
		d.height = h
	}

	// CopyResource(staging, tex)
	d.context.call(47, uintptr(unsafe.Pointer(d.staging)), uintptr(unsafe.Pointer(tex)))

	var mapped d3d11MappedSubresource
	if hr := d.context.call(14, uintptr(unsafe.Pointer(d.staging)), 0, d3d11MapRead, 0, uintptr(unsafe.Pointer(&mapped))); int32(hr) < 0 {
		return 0, 0, false, dst, fmt.Errorf("Map staging texture failed: 0x%08x", uint32(hr))
	}
	defer d.context.call(15, uintptr(unsafe.Pointer(d.staging)), 0)

	needed := w * h * 4
	if cap(dst) < needed {
		dst = make([]byte, needed)
	} else {
		dst = dst[:needed]
	}

	rowBytes := w * 4
	pitch := int(mapped.RowPitch)
	if mapped.PData == 0 || pitch < rowBytes {
		return 0, 0, false, dst, fmt.Errorf("invalid mapped DXGI surface (ptr=0x%x pitch=%d rowBytes=%d)", mapped.PData, pitch, rowBytes)
	}
	srcSlice := unsafe.Slice((*byte)(unsafe.Pointer(mapped.PData)), pitch*h)
	if pitch == rowBytes {
		copy(dst, srcSlice[:needed])
	} else {
		for y := 0; y < h; y++ {
			copy(dst[y*rowBytes:(y+1)*rowBytes], srcSlice[y*pitch:y*pitch+rowBytes])
		}
	}

	return w, h, true, dst, nil
}

func (d *DXGICapturer) Close() error {
	if d.staging != nil {
		d.staging.release()
		d.staging = nil
	}
	if d.dupl != nil {
		d.dupl.release()
		d.dupl = nil
	}
	if d.context != nil {
		d.context.release()
		d.context = nil
	}
	if d.device != nil {
		d.device.release()
		d.device = nil
	}
	return nil
}
