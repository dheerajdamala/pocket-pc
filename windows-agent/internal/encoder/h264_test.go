package encoder

import (
	"sync/atomic"
	"testing"
	"time"
)

func TestH264Encoder720pAnd1080p(t *testing.T) {
	cases := []struct {
		name   string
		w, h   int
		frames int
	}{
		{"720p", 1280, 720, 30},
		{"1080p", 1920, 1080, 30},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var nalCount atomic.Int64
			var byteCount atomic.Int64

			enc, err := NewH264Encoder(Config{
				InWidth:     tc.w,
				InHeight:    tc.h,
				OutWidth:    tc.w,
				OutHeight:   tc.h,
				FPS:         30,
				BitrateKbps: 3500,
			}, nil, func(au []byte) {
				nalCount.Add(1)
				byteCount.Add(int64(len(au)))
			})
			if err != nil {
				t.Fatalf("NewH264Encoder(%s) failed: %v", tc.name, err)
			}

			frame := make([]byte, tc.w*tc.h*4)
			for i := 0; i < len(frame); i += 4 {
				frame[i] = 0x40
				frame[i+1] = 0x80
				frame[i+2] = 0xC0
				frame[i+3] = 0xFF
			}

			start := time.Now()
			for i := 0; i < tc.frames; i++ {
				frame[0] = byte(i * 7)
				if err := enc.WriteFrame(frame); err != nil {
					t.Fatalf("WriteFrame: %v", err)
				}
			}
			_ = enc.Close()
			elapsed := time.Since(start)

			if nalCount.Load() == 0 {
				t.Fatalf("expected H.264 NAL units emitted, got 0")
			}
			fps := float64(tc.frames) / elapsed.Seconds()
			t.Logf("Resolution=%s Codec=%s Frames=%d NALs=%d Bytes=%d Elapsed=%v EncodeFPS=%.2f",
				tc.name, enc.Codec(), tc.frames, nalCount.Load(), byteCount.Load(), elapsed, fps)
		})
	}
}
