//go:build windows

package terminal

import (
	"os/exec"
	"syscall"
)

func buildCMDCmd(cwd string) *exec.Cmd {
	cmd := exec.Command("cmd.exe", "/Q", "/K")
	cmd.Dir = cwd
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP,
	}
	return cmd
}
