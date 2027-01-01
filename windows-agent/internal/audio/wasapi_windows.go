//go:build windows

package audio

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

var (
	ole32                  = syscall.NewLazyDLL("ole32.dll")
	procCoInitializeEx     = ole32.NewProc("CoInitializeEx")
	procCoUninitialize     = ole32.NewProc("CoUninitialize")
	procCoCreateInstance   = ole32.NewProc("CoCreateInstance")
	procCoTaskMemFree      = ole32.NewProc("CoTaskMemFree")
)

const (
	coinitMultithreaded       = 0x0
	clsctxAll                 = 23
	eRender                   = 0
	eConsole                  = 0
	audclntSharemodeShared    = 0
	audclntStreamflagsLoopback = 0x00020000
	audclntBufferflagsSilent  = 0x2
	waveFormatPCM             = 0x0001
	waveFormatIEEEFloat       = 0x0003
	waveFormatExtensible      = 0xFFFE
	hnsPerMillisecond         = 10000
)

type guid struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

var (
	clsidMMDeviceEnumerator = guid{0xBCDE0395, 0xE52F, 0x467C, [8]byte{0x8E, 0x3D, 0xC4, 0x57, 0x92, 0x91, 0x69, 0x2E}}
	iidIMMDeviceEnumerator  = guid{0xA95664D2, 0x9614, 0x4F35, [8]byte{0xA7, 0x46, 0xDE, 0x8D, 0xB6, 0x36, 0x17, 0xE6}}
	iidIAudioClient         = guid{0x1CB9AD4C, 0xDBFA, 0x4C32, [8]byte{0xB1, 0x78, 0xC2, 0xF5, 0x68, 0xA7, 0x03, 0xB2}}
	iidIAudioCaptureClient  = guid{0xC8ADBD64, 0xE71E, 0x48A0, [8]byte{0xA4, 0xDE, 0x18, 0x5C, 0x39, 0x5C, 0xD3, 0x17}}
	subFormatIEEEFloat      = guid{0x00000003, 0x0000, 0x0010, [8]byte{0x80, 0x00, 0x00, 0xAA, 0x00, 0x38, 0x9B, 0x71}}
)

type comObj struct {
	vtbl *uintptr
}

func (o *comObj) call(index int, args ...uintptr) uintptr {
	vt := (*[64]uintptr)(unsafe.Pointer(o.vtbl))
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

type waveFormatEx struct {
	WFormatTag      uint16
	NChannels       uint16
	NSamplesPerSec  uint32
	NAvgBytesPerSec uint32
	NBlockAlign     uint16
	WBitsPerSample  uint16
	CbSize          uint16
}

type waveFormatExtensibleStruct struct {
	Format              waveFormatEx
	WValidBitsPerSample uint16
	DwChannelMask       uint32
	SubFormat           guid
}

type mixFormatInfo struct {
	SampleRate int
	Channels   int
	BlockAlign int
	IsFloat    bool
	Bits       int
	FFmpegFmt  string
}

func parseMixFormat(ptr uintptr) (mixFormatInfo, error) {
	if ptr == 0 {
		return mixFormatInfo{}, fmt.Errorf("null WAVEFORMATEX")
	}
	wf := (*waveFormatEx)(unsafe.Pointer(ptr))
	info := mixFormatInfo{
		SampleRate: int(wf.NSamplesPerSec),
		Channels:   int(wf.NChannels),
		BlockAlign: int(wf.NBlockAlign),
		Bits:       int(wf.WBitsPerSample),
	}
	switch wf.WFormatTag {
	case waveFormatIEEEFloat:
		info.IsFloat = true
	case waveFormatPCM:
		info.IsFloat = false
	case waveFormatExtensible:
		if wf.CbSize >= 22 {
			wfe := (*waveFormatExtensibleStruct)(unsafe.Pointer(ptr))
			info.IsFloat = wfe.SubFormat == subFormatIEEEFloat
		}
	}
	if info.IsFloat && info.Bits == 32 {
		info.FFmpegFmt = "f32le"
	} else if !info.IsFloat && info.Bits == 16 {
		info.FFmpegFmt = "s16le"
	} else if !info.IsFloat && info.Bits == 32 {
		info.FFmpegFmt = "s32le"
	} else {
		return mixFormatInfo{}, fmt.Errorf("unsupported WASAPI mix format: tag=0x%x bits=%d float=%v", wf.WFormatTag, wf.WBitsPerSample, info.IsFloat)
	}
	if info.SampleRate <= 0 || info.Channels <= 0 || info.BlockAlign <= 0 {
		return mixFormatInfo{}, fmt.Errorf("invalid WASAPI mix format dimensions: rate=%d ch=%d align=%d", info.SampleRate, info.Channels, info.BlockAlign)
	}
	return info, nil
}

// runWASAPILoopback initializes the default Windows render endpoint in WASAPI loopback mode
// and streams raw PCM bytes into onPCM until ctx is canceled.
func runWASAPILoopback(
	ctx context.Context,
	onReady func(info mixFormatInfo) error,
	onPCM func(pcm []byte) error,
	getGain func() (volume float64, muted bool),
) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hr, _, _ := procCoInitializeEx.Call(0, coinitMultithreaded)
	if int32(hr) >= 0 {
		defer procCoUninitialize.Call()
	}

	var enumerator *comObj
	hr, _, _ = procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidMMDeviceEnumerator)),
		0,
		clsctxAll,
		uintptr(unsafe.Pointer(&iidIMMDeviceEnumerator)),
		uintptr(unsafe.Pointer(&enumerator)),
	)
	if int32(hr) < 0 || enumerator == nil {
		return fmt.Errorf("CoCreateInstance(MMDeviceEnumerator) failed: 0x%x", uint32(hr))
	}
	defer enumerator.release()

	var device *comObj
	hr = enumerator.call(4, eRender, eConsole, uintptr(unsafe.Pointer(&device)))
	if int32(hr) < 0 || device == nil {
		return fmt.Errorf("GetDefaultAudioEndpoint(eRender) failed: 0x%x", uint32(hr))
	}
	defer device.release()

	var audioClient *comObj
	hr = device.call(3, uintptr(unsafe.Pointer(&iidIAudioClient)), clsctxAll, 0, uintptr(unsafe.Pointer(&audioClient)))
	if int32(hr) < 0 || audioClient == nil {
		return fmt.Errorf("IMMDevice.Activate(IAudioClient) failed: 0x%x", uint32(hr))
	}
	defer audioClient.release()

	var wfexPtr uintptr
	hr = audioClient.call(8, uintptr(unsafe.Pointer(&wfexPtr)))
	if int32(hr) < 0 || wfexPtr == 0 {
		return fmt.Errorf("IAudioClient.GetMixFormat failed: 0x%x", uint32(hr))
	}
	defer procCoTaskMemFree.Call(wfexPtr)

	info, err := parseMixFormat(wfexPtr)
	if err != nil {
		return err
	}

	bufDur := int64(200 * hnsPerMillisecond) // 200ms ring buffer
	if unsafe.Sizeof(uintptr(0)) == 4 {
		// On windows/386, 64-bit REFERENCE_TIME args occupy two stack slots (low, high).
		hr = audioClient.call(
			3,
			audclntSharemodeShared,
			audclntStreamflagsLoopback,
			uintptr(uint32(bufDur)),
			uintptr(uint32(bufDur>>32)),
			0,
			0,
			wfexPtr,
			0,
		)
	} else {
		hr = audioClient.call(
			3,
			audclntSharemodeShared,
			audclntStreamflagsLoopback,
			uintptr(bufDur),
			0,
			wfexPtr,
			0,
		)
	}
	if int32(hr) < 0 {
		return fmt.Errorf("IAudioClient.Initialize(LOOPBACK) failed: 0x%x", uint32(hr))
	}

	var capClient *comObj
	hr = audioClient.call(14, uintptr(unsafe.Pointer(&iidIAudioCaptureClient)), uintptr(unsafe.Pointer(&capClient)))
	if int32(hr) < 0 || capClient == nil {
		return fmt.Errorf("IAudioClient.GetService(IAudioCaptureClient) failed: 0x%x", uint32(hr))
	}
	defer capClient.release()

	if onReady != nil {
		if err := onReady(info); err != nil {
			return err
		}
	}

	hr = audioClient.call(10) // Start
	if int32(hr) < 0 {
		return fmt.Errorf("IAudioClient.Start failed: 0x%x", uint32(hr))
	}
	defer audioClient.call(11) // Stop

	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()

	var pcmBuf []byte
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			for {
				var packetFrames uint32
				hr = capClient.call(5, uintptr(unsafe.Pointer(&packetFrames)))
				if int32(hr) < 0 {
					return fmt.Errorf("GetNextPacketSize failed: 0x%x", uint32(hr))
				}
				if packetFrames == 0 {
					break
				}

				var dataPtr uintptr
				var framesRead uint32
				var flags uint32
				hr = capClient.call(3, uintptr(unsafe.Pointer(&dataPtr)), uintptr(unsafe.Pointer(&framesRead)), uintptr(unsafe.Pointer(&flags)), 0, 0)
				if int32(hr) < 0 {
					return fmt.Errorf("GetBuffer failed: 0x%x", uint32(hr))
				}

				byteCount := int(framesRead) * info.BlockAlign
				if cap(pcmBuf) < byteCount {
					pcmBuf = make([]byte, byteCount)
				} else {
					pcmBuf = pcmBuf[:byteCount]
				}

				vol, muted := 1.0, false
				if getGain != nil {
					vol, muted = getGain()
				}
				if muted || vol <= 0 || (flags&audclntBufferflagsSilent) != 0 || dataPtr == 0 {
					clear(pcmBuf)
				} else {
					src := unsafe.Slice((*byte)(unsafe.Pointer(dataPtr)), byteCount)
					copy(pcmBuf, src)
					if vol < 0.999 {
						applyPCMVolume(pcmBuf, info, float32(vol))
					}
				}

				capClient.call(4, uintptr(framesRead)) // ReleaseBuffer

				if len(pcmBuf) > 0 && onPCM != nil {
					if err := onPCM(pcmBuf); err != nil {
						return err
					}
				}
			}
		}
	}
}

func applyPCMVolume(buf []byte, info mixFormatInfo, vol float32) {
	if info.IsFloat && info.Bits == 32 {
		for i := 0; i+4 <= len(buf); i += 4 {
			v := math.Float32frombits(binary.LittleEndian.Uint32(buf[i : i+4]))
			binary.LittleEndian.PutUint32(buf[i:i+4], math.Float32bits(v*vol))
		}
	} else if !info.IsFloat && info.Bits == 16 {
		for i := 0; i+2 <= len(buf); i += 2 {
			v := int16(binary.LittleEndian.Uint16(buf[i : i+2]))
			s := int32(float32(v) * vol)
			if s > 32767 {
				s = 32767
			} else if s < -32768 {
				s = -32768
			}
			binary.LittleEndian.PutUint16(buf[i:i+2], uint16(int16(s)))
		}
	}
}
