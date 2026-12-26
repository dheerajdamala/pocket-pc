//go:build windows

package audio

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"syscall"

	"github.com/pocketpc/windows-agent/internal/audit"
	"github.com/pocketpc/windows-agent/internal/ffmpegpath"
)

type Status struct {
	Enabled bool     `json:"enabled"`
	Muted   bool     `json:"muted"`
	Volume  float64  `json:"volume"` // 0.0 to 1.0
	Active  bool     `json:"active"`
	Device  string   `json:"device,omitempty"`
	Devices []string `json:"devices,omitempty"`
}

// Service manages permission-gated Windows system audio capture and Opus encoding.
type Service struct {
	mu      sync.Mutex
	enabled bool
	muted   bool
	volume  float64
	active  bool
	device  string
	cmd     *exec.Cmd
	stdout  io.ReadCloser
	logger  *slog.Logger
	audit   *audit.Logger
}

func NewService(logger *slog.Logger, aud *audit.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		enabled: false, // Privacy-first: disabled until explicitly authorized
		muted:   false,
		volume:  1.0,
		logger:  logger,
		audit:   aud,
	}
}

func (s *Service) HandleMessage(peerID, expectedSessionID string, raw []byte) []byte {
	var req struct {
		ReqID     string          `json:"req_id"`
		SessionID string          `json:"session_id"`
		Op        string          `json:"op"`
		Params    json.RawMessage `json:"params,omitempty"`
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		return mustJSON(map[string]any{"ok": false, "error_code": "bad_request", "error": "malformed JSON"})
	}
	if req.SessionID != expectedSessionID {
		return mustJSON(map[string]any{"req_id": req.ReqID, "op": req.Op, "ok": false, "error_code": "unauthorized", "error": "invalid session_id"})
	}

	switch req.Op {
	case "audio_status":
		return mustJSON(map[string]any{"req_id": req.ReqID, "op": req.Op, "ok": true, "data": s.Status()})

	case "audio_set_enabled":
		var p struct {
			Enabled bool `json:"enabled"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return mustJSON(map[string]any{"req_id": req.ReqID, "op": req.Op, "ok": false, "error": err.Error()})
		}
		s.SetEnabled(p.Enabled)
		if s.audit != nil {
			s.audit.Log("audio", "permission_changed", peerID, "ok", fmt.Sprintf("enabled=%v", p.Enabled))
		}
		return mustJSON(map[string]any{"req_id": req.ReqID, "op": req.Op, "ok": true, "data": s.Status()})

	case "audio_set_mute":
		var p struct {
			Muted bool `json:"muted"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return mustJSON(map[string]any{"req_id": req.ReqID, "op": req.Op, "ok": false, "error": err.Error()})
		}
		s.mu.Lock()
		s.muted = p.Muted
		s.mu.Unlock()
		return mustJSON(map[string]any{"req_id": req.ReqID, "op": req.Op, "ok": true, "data": s.Status()})

	case "audio_set_volume":
		var p struct {
			Volume float64 `json:"volume"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return mustJSON(map[string]any{"req_id": req.ReqID, "op": req.Op, "ok": false, "error": err.Error()})
		}
		if p.Volume < 0 {
			p.Volume = 0
		} else if p.Volume > 1 {
			p.Volume = 1
		}
		s.mu.Lock()
		s.volume = p.Volume
		s.mu.Unlock()
		return mustJSON(map[string]any{"req_id": req.ReqID, "op": req.Op, "ok": true, "data": s.Status()})

	default:
		return mustJSON(map[string]any{"req_id": req.ReqID, "op": req.Op, "ok": false, "error_code": "unknown_op", "error": "unsupported audio op"})
	}
}

func (s *Service) SetEnabled(enabled bool) {
	s.mu.Lock()
	s.enabled = enabled
	s.mu.Unlock()
	if !enabled {
		s.Stop()
	}
}

func (s *Service) Status() Status {
	s.mu.Lock()
	st := Status{
		Enabled: s.enabled,
		Muted:   s.muted,
		Volume:  s.volume,
		Active:  s.active,
		Device:  s.device,
	}
	s.mu.Unlock()
	st.Devices = ListAudioDevices()
	return st
}

// StartCapture launches an ffmpeg DirectShow/WASAPI audio capture piped to Opus packets.
func (s *Service) StartCapture(deviceName string, onOpusFrame func(pkt []byte)) error {
	s.mu.Lock()
	if !s.enabled {
		s.mu.Unlock()
		return fmt.Errorf("audio capture disabled by permission policy")
	}
	if s.active {
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()

	if deviceName == "" {
		devs := ListAudioDevices()
		if len(devs) == 0 {
			return fmt.Errorf("no Windows loopback/audio capture device exposed to ffmpeg")
		}
		deviceName = devs[0]
	}

	args := []string{
		"-hide_banner", "-loglevel", "error",
		"-f", "dshow",
		"-i", "audio=" + deviceName,
		"-ac", "2",
		"-ar", "48000",
		"-c:a", "libopus",
		"-b:a", "64k",
		"-application", "lowdelay",
		"-f", "opus",
		"pipe:1",
	}

	cmd := exec.Command(ffmpegpath.Resolve(), args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start audio capture: %w", err)
	}

	s.mu.Lock()
	s.cmd = cmd
	s.stdout = stdout
	s.device = deviceName
	s.active = true
	s.mu.Unlock()

	go func() {
		defer s.Stop()
		buf := make([]byte, 4096)
		for {
			n, rErr := stdout.Read(buf)
			if n > 0 && onOpusFrame != nil {
				s.mu.Lock()
				muted := s.muted
				s.mu.Unlock()
				if !muted {
					pkt := make([]byte, n)
					copy(pkt, buf[:n])
					onOpusFrame(pkt)
				}
			}
			if rErr != nil {
				return
			}
		}
	}()

	return nil
}

func (s *Service) Stop() {
	s.mu.Lock()
	cmd := s.cmd
	stdout := s.stdout
	s.cmd = nil
	s.stdout = nil
	s.active = false
	s.mu.Unlock()

	if stdout != nil {
		_ = stdout.Close()
	}
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}
}

func ListAudioDevices() []string {
	cmd := exec.Command(ffmpegpath.Resolve(), "-hide_banner", "-list_devices", "true", "-f", "dshow", "-i", "dummy")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	_ = cmd.Run()

	re := regexp.MustCompile(`"([^"]+)"\s+\(audio\)`)
	matches := re.FindAllStringSubmatch(stderr.String(), -1)
	var out []string
	for _, m := range matches {
		if len(m) >= 2 && strings.TrimSpace(m[1]) != "" {
			out = append(out, m[1])
		}
	}
	return out
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
