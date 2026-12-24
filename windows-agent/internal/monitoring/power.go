//go:build windows

package monitoring

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

func ExecutePowerAction(action string, confirm bool, delaySec int) error {
	a := strings.ToLower(strings.TrimSpace(action))
	if delaySec < 0 || delaySec > 3600 {
		delaySec = 0
	}

	switch a {
	case "lock":
		user32 := syscall.NewLazyDLL("user32.dll")
		procLock := user32.NewProc("LockWorkStation")
		r1, _, err := procLock.Call()
		if r1 == 0 {
			return fmt.Errorf("LockWorkStation failed: %w", err)
		}
		return nil

	case "cancel_shutdown":
		cmd := exec.Command("shutdown.exe", "/a")
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		return cmd.Run()

	case "sleep", "hibernate", "restart", "shutdown":
		if !confirm {
			return fmt.Errorf("power action %q requires explicit confirmation", a)
		}
		switch a {
		case "sleep":
			powrprof := syscall.NewLazyDLL("powrprof.dll")
			procSuspend := powrprof.NewProc("SetSuspendState")
			r1, _, err := procSuspend.Call(0, 0, 0)
			if r1 == 0 {
				return fmt.Errorf("sleep failed: %w", err)
			}
			return nil
		case "hibernate":
			cmd := exec.Command("shutdown.exe", "/h")
			cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
			return cmd.Run()
		case "restart":
			cmd := exec.Command("shutdown.exe", "/r", "/t", strconv.Itoa(delaySec))
			cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
			return cmd.Run()
		case "shutdown":
			cmd := exec.Command("shutdown.exe", "/s", "/t", strconv.Itoa(delaySec))
			cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
			return cmd.Run()
		}
	}
	return fmt.Errorf("unsupported power action: %s", action)
}
