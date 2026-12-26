package ffmpegpath

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// Resolve returns the path to a bundled ffmpeg binary next to the current
// executable if present, falling back to "ffmpeg" on PATH.
func Resolve() string {
	exeName := "ffmpeg"
	if runtime.GOOS == "windows" {
		exeName = "ffmpeg.exe"
	}
	if exe, err := os.Executable(); err == nil {
		sibling := filepath.Join(filepath.Dir(exe), exeName)
		if info, err := os.Stat(sibling); err == nil && !info.IsDir() {
			return sibling
		}
	}
	if p, err := exec.LookPath(exeName); err == nil {
		return p
	}
	return "ffmpeg"
}
