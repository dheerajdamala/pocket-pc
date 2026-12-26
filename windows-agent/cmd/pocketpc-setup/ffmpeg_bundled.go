//go:build windows && bundleffmpeg

package main

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

//go:embed ffmpeg.exe.gz
var ffmpegGzipped []byte

func hasBundledFFmpeg() bool { return len(ffmpegGzipped) > 0 }

func extractFFmpeg(installDir string) error {
	if len(ffmpegGzipped) == 0 {
		return nil
	}

	// Stop any running ffmpeg spawned by an older agent so we can replace it cleanly
	stopCmd := exec.Command("taskkill", "/F", "/IM", "ffmpeg.exe")
	stopCmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = stopCmd.Run()

	dest := filepath.Join(installDir, "ffmpeg.exe")
	tmp := dest + ".tmp"

	gr, err := gzip.NewReader(bytes.NewReader(ffmpegGzipped))
	if err != nil {
		return fmt.Errorf("open bundled ffmpeg stream: %w", err)
	}
	defer gr.Close()

	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return fmt.Errorf("create temp ffmpeg.exe: %w", err)
	}
	if _, err := io.Copy(out, gr); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return fmt.Errorf("extract ffmpeg.exe: %w", err)
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("flush ffmpeg.exe: %w", err)
	}

	var lastErr error
	for i := 0; i < 6; i++ {
		if err := os.Rename(tmp, dest); err == nil {
			return nil
		} else {
			lastErr = err
		}
		_ = exec.Command("timeout", "/T", "1", "/NOBREAK").Run()
	}
	_ = os.Remove(tmp)
	return fmt.Errorf("install ffmpeg.exe: %w", lastErr)
}
