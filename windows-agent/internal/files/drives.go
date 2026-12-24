//go:build windows

package files

import (
	"fmt"
	"strings"
	"syscall"
	"unsafe"
)

var (
	kernel32               = syscall.NewLazyDLL("kernel32.dll")
	procGetLogicalDrives   = kernel32.NewProc("GetLogicalDrives")
	procGetDriveTypeW      = kernel32.NewProc("GetDriveTypeW")
	procGetDiskFreeSpaceEx = kernel32.NewProc("GetDiskFreeSpaceExW")
	procGetVolumeInfoW     = kernel32.NewProc("GetVolumeInformationW")
)

type DriveInfo struct {
	Letter     string `json:"letter"`
	Path       string `json:"path"`
	Label      string `json:"label"`
	DriveType  string `json:"drive_type"`
	TotalBytes uint64 `json:"total_bytes"`
	FreeBytes  uint64 `json:"free_bytes"`
	Accessible bool   `json:"accessible"`
}

func ListDrives(policy *Policy) ([]DriveInfo, error) {
	mask, _, err := procGetLogicalDrives.Call()
	if mask == 0 {
		return nil, fmt.Errorf("GetLogicalDrives failed: %w", err)
	}

	var drives []DriveInfo
	for i := 0; i < 26; i++ {
		if (mask & (1 << i)) == 0 {
			continue
		}
		letter := string(rune('A' + i))
		rootPath := letter + `:\`
		rootPtr, _ := syscall.UTF16PtrFromString(rootPath)

		dt, _, _ := procGetDriveTypeW.Call(uintptr(unsafe.Pointer(rootPtr)))
		driveType := driveTypeName(uint32(dt))

		var freeAvail, totalBytes, totalFree uint64
		r1, _, _ := procGetDiskFreeSpaceEx.Call(
			uintptr(unsafe.Pointer(rootPtr)),
			uintptr(unsafe.Pointer(&freeAvail)),
			uintptr(unsafe.Pointer(&totalBytes)),
			uintptr(unsafe.Pointer(&totalFree)),
		)
		if r1 == 0 {
			continue
		}

		volBuf := make([]uint16, 256)
		_, _, _ = procGetVolumeInfoW.Call(
			uintptr(unsafe.Pointer(rootPtr)),
			uintptr(unsafe.Pointer(&volBuf[0])),
			uintptr(len(volBuf)),
			0, 0, 0, 0, 0,
		)
		label := syscall.UTF16ToString(volBuf)

		accessible := false
		if policy != nil {
			for _, ar := range policy.AllowedRoots {
				if len(ar) >= 2 && strings.EqualFold(ar[:2], letter+":") {
					accessible = true
					break
				}
			}
		}

		drives = append(drives, DriveInfo{
			Letter:     letter,
			Path:       rootPath,
			Label:      label,
			DriveType:  driveType,
			TotalBytes: totalBytes,
			FreeBytes:  freeAvail,
			Accessible: accessible,
		})
	}
	return drives, nil
}

func FreeSpaceForPath(path string) (uint64, error) {
	ptr, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	var freeAvail, totalBytes, totalFree uint64
	r1, _, callErr := procGetDiskFreeSpaceEx.Call(
		uintptr(unsafe.Pointer(ptr)),
		uintptr(unsafe.Pointer(&freeAvail)),
		uintptr(unsafe.Pointer(&totalBytes)),
		uintptr(unsafe.Pointer(&totalFree)),
	)
	if r1 == 0 {
		return 0, fmt.Errorf("GetDiskFreeSpaceExW(%s): %w", path, callErr)
	}
	return freeAvail, nil
}

func driveTypeName(dt uint32) string {
	switch dt {
	case 2:
		return "removable"
	case 3:
		return "fixed"
	case 4:
		return "network"
	case 5:
		return "cdrom"
	case 6:
		return "ramdisk"
	default:
		return "unknown"
	}
}
