//go:build windows

package camera

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"log/slog"
	"os/exec"
	"regexp"
	"strings"
	"sync"

	"github.com/pocketpc/windows-agent/internal/ffmpegpath"
)

var videoDeviceRe = regexp.MustCompile(`"([^"]+)"\s+\(video\)`)

// ParseVideoDevices extracts DirectShow video device names from ffmpeg -list_devices output.
func ParseVideoDevices(stderr string) []string {
	matches := videoDeviceRe.FindAllStringSubmatch(stderr, -1)
	seen := make(map[string]bool)
	var out []string
	for _, m := range matches {
		if len(m) >= 2 {
			name := strings.TrimSpace(m[1])
			if name != "" && !seen[name] {
				seen[name] = true
				out = append(out, name)
			}
		}
	}
	return out
}

// ListDevices enumerates connected Windows webcams visible to ffmpeg DirectShow.
func ListDevices() []string {
	cmd := exec.Command(ffmpegpath.Resolve(), "-hide_banner", "-list_devices", "true", "-f", "dshow", "-i", "dummy")
	ffmpegpath.HideWindow(cmd)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	_ = cmd.Run()
	return ParseVideoDevices(stderr.String())
}

// Config configures webcam capture and H.264 encoding.
type Config struct {
	Device      string
	Width       int
	FPS         int
	BitrateKbps int
}

// Stream captures a Windows webcam via ffmpeg DirectShow and emits Annex-B H.264 Access Units.
type Stream struct {
	mu      sync.Mutex
	cmd     *exec.Cmd
	stdout  io.ReadCloser
	device  string
	closed  bool
	logger  *slog.Logger
	onFrame func(au []byte)
}

func StartStream(cfg Config, logger *slog.Logger, onFrame func(au []byte)) (*Stream, error) {
	if logger == nil {
		logger = slog.Default()
	}
	dev := strings.TrimSpace(cfg.Device)
	if dev == "" {
		devs := ListDevices()
		if len(devs) == 0 {
			return nil, fmt.Errorf("no Windows webcam found")
		}
		dev = devs[0]
	}
	if cfg.Width < 320 || cfg.Width > 1920 {
		cfg.Width = 1280
	}
	cfg.Width &^= 1
	if cfg.FPS <= 0 || cfg.FPS > 30 {
		cfg.FPS = 20
	}
	if cfg.BitrateKbps < 300 || cfg.BitrateKbps > 8000 {
		cfg.BitrateKbps = 1500
	}

	args := []string{
		"-hide_banner", "-loglevel", "error",
		"-f", "dshow",
		"-rtbufsize", "64M",
		"-i", "video=" + dev,
		"-vf", fmt.Sprintf("scale=%d:-2", cfg.Width),
		"-r", fmt.Sprintf("%d", cfg.FPS),
		"-c:v", "libx264",
		"-preset", "ultrafast",
		"-tune", "zerolatency",
		"-profile:v", "baseline",
		"-x264-params", "repeat-headers=1:keyint=15:min-keyint=15:scenecut=0",
		"-pix_fmt", "yuv420p",
		"-b:v", fmt.Sprintf("%dk", cfg.BitrateKbps),
		"-maxrate", fmt.Sprintf("%dk", cfg.BitrateKbps),
		"-bufsize", fmt.Sprintf("%dk", cfg.BitrateKbps),
		"-g", "15",
		"-keyint_min", "15",
		"-bf", "0",
		"-f", "h264",
		"pipe:1",
	}

	cmd := exec.Command(ffmpegpath.Resolve(), args...)
	ffmpegpath.HideWindow(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start webcam capture: %w", err)
	}

	s := &Stream{
		cmd:     cmd,
		stdout:  stdout,
		device:  dev,
		logger:  logger,
		onFrame: onFrame,
	}
	logger.Info("webcam stream started", "device", dev, "width", cfg.Width, "fps", cfg.FPS)
	go s.readLoop()
	return s, nil
}

func (s *Stream) Device() string { return s.device }

func (s *Stream) readLoop() {
	reader := bufio.NewReaderSize(s.stdout, 256*1024)
	var buf bytes.Buffer
	chunk := make([]byte, 32*1024)
	startCode := []byte{0x00, 0x00, 0x00, 0x01}

	for {
		n, err := reader.Read(chunk)
		if n > 0 {
			buf.Write(chunk[:n])
			for {
				data := buf.Bytes()
				idx1 := bytes.Index(data, startCode)
				if idx1 < 0 {
					break
				}
				idx2 := bytes.Index(data[idx1+4:], startCode)
				if idx2 < 0 {
					break
				}
				end := idx1 + 4 + idx2
				nal := make([]byte, end-idx1)
				copy(nal, data[idx1:end])
				buf.Next(end)

				if s.onFrame != nil {
					s.onFrame(nal)
				}
			}
		}
		if err != nil {
			if buf.Len() > 0 && s.onFrame != nil {
				rem := make([]byte, buf.Len())
				copy(rem, buf.Bytes())
				s.onFrame(rem)
			}
			return
		}
	}
}

func (s *Stream) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	stdout := s.stdout
	cmd := s.cmd
	s.stdout = nil
	s.cmd = nil
	s.mu.Unlock()

	if stdout != nil {
		_ = stdout.Close()
	}
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}
	s.logger.Info("webcam stream stopped", "device", s.device)
	return nil
}
