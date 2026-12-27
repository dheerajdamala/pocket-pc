package encoder

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"log/slog"
	"os/exec"
	"sync"

	"github.com/pocketpc/windows-agent/internal/ffmpegpath"
)

type Config struct {
	InWidth     int
	InHeight    int
	OutWidth    int
	OutHeight   int
	FPS         int
	BitrateKbps int
	CodecName   string // optional override: h264_nvenc, h264_qsv, h264_amf, libx264
}

// H264Encoder streams BGRA frames into ffmpeg and emits Annex-B H.264 Access Units.
type H264Encoder struct {
	mu      sync.Mutex
	cfg     Config
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	stdout  io.ReadCloser
	logger  *slog.Logger
	codec   string
	closed  bool
	onFrame func(au []byte)
}

func NewH264Encoder(cfg Config, logger *slog.Logger, onFrame func(au []byte)) (*H264Encoder, error) {
	if logger == nil {
		logger = slog.Default()
	}
	if cfg.FPS <= 0 {
		cfg.FPS = 30
	}
	if cfg.BitrateKbps <= 0 {
		cfg.BitrateKbps = 3500
	}
	if cfg.OutWidth <= 0 {
		cfg.OutWidth = cfg.InWidth
	}
	if cfg.OutHeight <= 0 {
		cfg.OutHeight = cfg.InHeight
	}
	// H.264 requires even dimensions
	cfg.OutWidth &^= 1
	cfg.OutHeight &^= 1

	e := &H264Encoder{
		cfg:     cfg,
		logger:  logger,
		onFrame: onFrame,
	}

	candidates := []string{"libx264"}
	if cfg.CodecName != "" {
		candidates = []string{cfg.CodecName, "libx264"}
	} else {
		// Prefer hardware encoders if available, then software libx264
		candidates = []string{"h264_nvenc", "h264_qsv", "h264_amf", "libx264"}
	}

	var lastErr error
	for _, c := range candidates {
		if c != "libx264" && !probeEncoder(c) {
			continue
		}
		if err := e.start(c); err == nil {
			e.codec = c
			logger.Info("H.264 encoder started", "codec", c, "in", fmt.Sprintf("%dx%d", cfg.InWidth, cfg.InHeight), "out", fmt.Sprintf("%dx%d", cfg.OutWidth, cfg.OutHeight), "fps", cfg.FPS)
			return e, nil
		} else {
			lastErr = err
		}
	}
	return nil, fmt.Errorf("failed to start any H.264 encoder: %w", lastErr)
}

func probeEncoder(name string) bool {
	cmd := exec.Command(ffmpegpath.Resolve(), "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "color=black:s=64x64:d=0.1",
		"-c:v", name, "-f", "null", "-")
	ffmpegpath.HideWindow(cmd)
	return cmd.Run() == nil
}

func (e *H264Encoder) Codec() string { return e.codec }

func (e *H264Encoder) start(codec string) error {
	args := []string{
		"-hide_banner", "-loglevel", "error",
		"-f", "rawvideo",
		"-pix_fmt", "bgra",
		"-s", fmt.Sprintf("%dx%d", e.cfg.InWidth, e.cfg.InHeight),
		"-r", fmt.Sprintf("%d", e.cfg.FPS),
		"-i", "pipe:0",
	}
	if e.cfg.OutWidth != e.cfg.InWidth || e.cfg.OutHeight != e.cfg.InHeight {
		args = append(args, "-vf", fmt.Sprintf("scale=%d:%d", e.cfg.OutWidth, e.cfg.OutHeight))
	}

	args = append(args, "-c:v", codec)
	switch codec {
	case "libx264":
		args = append(args,
			"-preset", "ultrafast",
			"-tune", "zerolatency",
			"-profile:v", "baseline",
			"-x264-params", "repeat-headers=1:keyint=15:min-keyint=15:scenecut=0",
			"-pix_fmt", "yuv420p",
		)
	case "h264_nvenc":
		args = append(args, "-preset", "p1", "-tune", "ull", "-zerolatency", "1", "-pix_fmt", "yuv420p")
	case "h264_qsv":
		args = append(args, "-preset", "veryfast", "-look_ahead", "0", "-pix_fmt", "yuv420p")
	default:
		args = append(args, "-pix_fmt", "yuv420p")
	}

	args = append(args,
		"-b:v", fmt.Sprintf("%dk", e.cfg.BitrateKbps),
		"-maxrate", fmt.Sprintf("%dk", e.cfg.BitrateKbps),
		"-bufsize", fmt.Sprintf("%dk", e.cfg.BitrateKbps),
		"-g", "15",
		"-keyint_min", "15",
		"-bf", "0",
		"-f", "h264",
		"pipe:1",
	)

	cmd := exec.Command(ffmpegpath.Resolve(), args...)
	ffmpegpath.HideWindow(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}

	e.cmd = cmd
	e.stdin = stdin
	e.stdout = stdout

	go e.readLoop()
	return nil
}

func (e *H264Encoder) WriteFrame(bgra []byte) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed || e.stdin == nil {
		return fmt.Errorf("encoder closed")
	}
	expected := e.cfg.InWidth * e.cfg.InHeight * 4
	if len(bgra) < expected {
		return fmt.Errorf("frame buffer too small: %d < %d", len(bgra), expected)
	}
	_, err := e.stdin.Write(bgra[:expected])
	return err
}

func (e *H264Encoder) readLoop() {
	reader := bufio.NewReaderSize(e.stdout, 256*1024)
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

				if e.onFrame != nil {
					e.onFrame(nal)
				}
			}
		}
		if err != nil {
			if buf.Len() > 0 && e.onFrame != nil {
				rem := make([]byte, buf.Len())
				copy(rem, buf.Bytes())
				e.onFrame(rem)
			}
			return
		}
	}
}

func (e *H264Encoder) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil
	}
	e.closed = true
	if e.stdin != nil {
		_ = e.stdin.Close()
	}
	if e.cmd != nil && e.cmd.Process != nil {
		_ = e.cmd.Process.Kill()
		_ = e.cmd.Wait()
	}
	return nil
}
