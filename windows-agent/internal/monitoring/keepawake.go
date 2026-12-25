//go:build windows

package monitoring

import "fmt"

var procSetThreadExecutionState = kernel32.NewProc("SetThreadExecutionState")

const (
	esContinuous      = 0x80000000
	esSystemRequired  = 0x00000001
	esDisplayRequired = 0x00000002
)

// SetKeepAwake prevents Windows from sleeping (and optionally dimming the display) while remote access is active.
func (s *Service) SetKeepAwake(enabled bool) error {
	var flags uintptr = esContinuous
	if enabled {
		flags |= esSystemRequired | esDisplayRequired
	}
	r1, _, err := procSetThreadExecutionState.Call(flags)
	if r1 == 0 {
		return fmt.Errorf("SetThreadExecutionState failed: %w", err)
	}
	s.mu.Lock()
	s.keepAwake = enabled
	s.mu.Unlock()
	return nil
}

func (s *Service) KeepAwake() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.keepAwake
}
