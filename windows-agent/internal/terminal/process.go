//go:build windows

package terminal

import (
	"fmt"
	"os/exec"
	"strconv"
	"syscall"
)

// killProcessTree terminates a process and all of its child processes on Windows.
func killProcessTree(pid int) error {
	if pid <= 0 {
		return nil
	}
	cmd := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Run(); err != nil {
		// Fallback to direct TerminateProcess if taskkill fails
		handle, oErr := syscall.OpenProcess(syscall.PROCESS_TERMINATE, false, uint32(pid))
		if oErr != nil {
			return fmt.Errorf("kill process tree failed: %w", err)
		}
		defer syscall.CloseHandle(handle)
		return syscall.TerminateProcess(handle, 1)
	}
	return nil
}

// sendCtrlC attempts to send a console interrupt; callers should gracefully handle failures
// because piped background processes without an attached console may not accept CTRL_C_EVENT.
func sendCtrlC(pid int) error {
	kernel32 := syscall.NewLazyDLL("kernel32.dll")
	procGen := kernel32.NewProc("GenerateConsoleCtrlEvent")
	r1, _, err := procGen.Call(0, uintptr(pid))
	if r1 == 0 {
		return err
	}
	return nil
}
