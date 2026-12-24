//go:build windows

package capture

import (
	"testing"
	"time"
)

func TestDesktopCaptureAndMeasureFPS(t *testing.T) {
	capBackend, err := NewCapturer(nil)
	if err != nil {
		t.Fatalf("NewCapturer failed: %v", err)
	}
	defer capBackend.Close()

	if capBackend.MonitorCount() < 1 {
		t.Fatalf("expected at least 1 monitor, got %d", capBackend.MonitorCount())
	}

	var buf []byte
	frames := 0
	start := time.Now()
	var w, h int
	for i := 0; i < 15; i++ {
		cw, ch, _, newBuf, err := capBackend.CaptureBGRA(buf)
		buf = newBuf
		if err != nil {
			t.Fatalf("CaptureBGRA frame %d failed: %v", i, err)
		}
		if cw > 0 && ch > 0 {
			w, h = cw, ch
			frames++
		}
	}
	elapsed := time.Since(start)
	if frames == 0 || w == 0 || h == 0 {
		t.Fatalf("no valid frames captured (frames=%d, w=%d, h=%d)", frames, w, h)
	}
	fps := float64(frames) / elapsed.Seconds()
	t.Logf("Backend=%s Resolution=%dx%d CapturedFrames=%d Elapsed=%v MeasuredFPS=%.2f",
		capBackend.Name(), w, h, frames, elapsed, fps)
}
