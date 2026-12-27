//go:build !windows

package ffmpegpath

import "os/exec"

func HideWindow(cmd *exec.Cmd) {}
