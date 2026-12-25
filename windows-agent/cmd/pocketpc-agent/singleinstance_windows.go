//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

const errorAlreadyExists = 183

// acquireSingleInstance creates a per-user Windows named mutex so two agents never fight over the same device_id.
func acquireSingleInstance(name string) (handle syscall.Handle, alreadyRunning bool) {
	k32 := syscall.NewLazyDLL("kernel32.dll")
	procCreateMutex := k32.NewProc("CreateMutexW")
	ptr, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return 0, false
	}
	r1, _, callErr := procCreateMutex.Call(0, 0, uintptr(unsafe.Pointer(ptr)))
	if r1 == 0 {
		return 0, false
	}
	if errno, ok := callErr.(syscall.Errno); ok && errno == errorAlreadyExists {
		_ = syscall.CloseHandle(syscall.Handle(r1))
		return 0, true
	}
	return syscall.Handle(r1), false
}
