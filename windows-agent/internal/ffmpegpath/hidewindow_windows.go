//go:build windows

package ffmpegpath

import (
	"os/exec"
	"syscall"
)

// HideWindow prevents Windows from flashing a console window for child ffmpeg processes.
func HideWindow(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	} else {
		cmd.SysProcAttr.HideWindow = true
	}
}
