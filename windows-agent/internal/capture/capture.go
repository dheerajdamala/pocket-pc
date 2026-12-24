package capture

import (
	"fmt"
	"log/slog"
)

// Capturer captures desktop frames in BGRA8888 (4 bytes per pixel) into a caller-supplied buffer.
type Capturer interface {
	Name() string
	MonitorCount() int
	SelectMonitor(index int) error
	Bounds() (width, height int)
	CaptureBGRA(dst []byte) (width, height int, changed bool, buf []byte, err error)
	Close() error
}

// NewCapturer initializes DXGI Desktop Duplication and falls back to GDI BitBlt if unavailable.
func NewCapturer(logger *slog.Logger) (Capturer, error) {
	if logger == nil {
		logger = slog.Default()
	}
	dxgi, err := NewDXGICapturer()
	if err == nil {
		logger.Info("desktop capture initialized", "backend", dxgi.Name(), "monitors", dxgi.MonitorCount())
		return dxgi, nil
	}
	logger.Warn("DXGI Desktop Duplication unavailable, falling back to GDI BitBlt", "err", err)

	gdi, gErr := NewGDICapturer()
	if gErr != nil {
		return nil, fmt.Errorf("all capture backends failed (dxgi=%v, gdi=%v)", err, gErr)
	}
	logger.Info("desktop capture initialized", "backend", gdi.Name(), "monitors", gdi.MonitorCount())
	return gdi, nil
}
