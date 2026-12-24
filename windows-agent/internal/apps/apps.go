//go:build windows

package apps

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"unsafe"

	"github.com/pocketpc/windows-agent/internal/audit"
)

var (
	user32                  = syscall.NewLazyDLL("user32.dll")
	procEnumWindows         = user32.NewProc("EnumWindows")
	procGetWindowThreadPID  = user32.NewProc("GetWindowThreadProcessId")
	procIsWindowVisible     = user32.NewProc("IsWindowVisible")
	procShowWindow          = user32.NewProc("ShowWindow")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procPostMessageW        = user32.NewProc("PostMessageW")
)

const (
	swMinimize = 6
	swMaximize = 3
	swRestore  = 9
	wmClose    = 0x0010
)

var criticalProcesses = map[string]bool{
	"system":           true,
	"idle":             true,
	"smss":             true,
	"csrss":            true,
	"wininit":          true,
	"winlogon":         true,
	"services":         true,
	"lsass":            true,
	"svchost":          true,
	"dwm":              true,
	"fontdrvhost":      true,
	"msmpeng":          true,
	"securityhealthservice": true,
	"wininit.exe":      true,
	"csrss.exe":        true,
	"lsass.exe":        true,
	"services.exe":     true,
}

type ProcessInfo struct {
	PID         int     `json:"pid"`
	Name        string  `json:"name"`
	CPUSeconds  float64 `json:"cpu_seconds"`
	MemoryBytes int64   `json:"memory_bytes"`
	User        string  `json:"user,omitempty"`
	Path        string  `json:"path,omitempty"`
	WindowTitle string  `json:"window_title,omitempty"`
	Status      string  `json:"status"`
	Critical    bool    `json:"critical"`
}

type ApplicationInfo struct {
	Name        string `json:"name"`
	PID         int    `json:"pid,omitempty"`
	WindowTitle string `json:"window_title,omitempty"`
	Path        string `json:"path,omitempty"`
	Running     bool   `json:"running"`
	MemoryBytes int64  `json:"memory_bytes,omitempty"`
	CPUSeconds  float64 `json:"cpu_seconds,omitempty"`
}

type Request struct {
	ReqID     string          `json:"req_id"`
	SessionID string          `json:"session_id"`
	Op        string          `json:"op"`
	Params    json.RawMessage `json:"params,omitempty"`
}

type Response struct {
	ReqID     string `json:"req_id"`
	Op        string `json:"op"`
	OK        bool   `json:"ok"`
	ErrorCode string `json:"error_code,omitempty"`
	Error     string `json:"error,omitempty"`
	Data      any    `json:"data,omitempty"`
}

type Service struct {
	audit *audit.Logger
}

func NewService(aud *audit.Logger) *Service {
	return &Service{audit: aud}
}

func (s *Service) HandleMessage(peerID, expectedSessionID string, raw []byte) []byte {
	var req Request
	if err := json.Unmarshal(raw, &req); err != nil {
		return mustMarshal(Response{OK: false, ErrorCode: "bad_request", Error: "malformed JSON"})
	}
	if req.SessionID != expectedSessionID {
		s.auditLog("auth", peerID, "denied", "session_id mismatch")
		return mustMarshal(Response{ReqID: req.ReqID, Op: req.Op, OK: false, ErrorCode: "unauthorized", Error: "invalid session_id"})
	}

	data, code, err := s.dispatch(peerID, req)
	if err != nil {
		return mustMarshal(Response{
			ReqID:     req.ReqID,
			Op:        req.Op,
			OK:        false,
			ErrorCode: code,
			Error:     err.Error(),
		})
	}
	return mustMarshal(Response{
		ReqID: req.ReqID,
		Op:    req.Op,
		OK:    true,
		Data:  data,
	})
}

func (s *Service) dispatch(peerID string, req Request) (any, string, error) {
	switch req.Op {
	case "process_list":
		var p struct {
			Search   string `json:"search"`
			SortBy   string `json:"sort_by"`
			SortDesc bool   `json:"sort_desc"`
		}
		if len(req.Params) > 0 {
			_ = json.Unmarshal(req.Params, &p)
		}
		list, err := ListProcesses(p.Search, p.SortBy, p.SortDesc)
		return map[string]any{"processes": list}, "process_list_error", err

	case "process_inspect":
		var p struct {
			PID int `json:"pid"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, "bad_params", err
		}
		info, err := InspectProcess(p.PID)
		return info, "not_found", err

	case "process_terminate":
		var p struct {
			PID     int  `json:"pid"`
			Confirm bool `json:"confirm"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, "bad_params", err
		}
		err := TerminateProcess(p.PID, p.Confirm)
		s.auditLog("process_terminate", peerID, outcome(err), "pid="+strconv.Itoa(p.PID))
		return map[string]bool{"terminated": err == nil}, "terminate_error", err

	case "application_list":
		var p struct {
			RunningOnly      bool   `json:"running_only"`
			IncludeInstalled bool   `json:"include_installed"`
			Search           string `json:"search"`
		}
		if len(req.Params) > 0 {
			_ = json.Unmarshal(req.Params, &p)
		}
		list, err := ListApplications(p.RunningOnly, p.IncludeInstalled, p.Search)
		return map[string]any{"applications": list}, "app_list_error", err

	case "application_launch":
		var p struct {
			Target string   `json:"target"`
			Args   []string `json:"args"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, "bad_params", err
		}
		pid, err := LaunchApplication(p.Target, p.Args)
		s.auditLog("application_launch", peerID, outcome(err), p.Target)
		return map[string]any{"launched": err == nil, "pid": pid}, "launch_error", err

	case "application_close":
		var p struct {
			PID     int  `json:"pid"`
			Confirm bool `json:"confirm"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, "bad_params", err
		}
		if !p.Confirm {
			return nil, "confirm_required", fmt.Errorf("closing an application requires explicit confirmation")
		}
		err := ControlWindow(p.PID, "close")
		s.auditLog("application_close", peerID, outcome(err), "pid="+strconv.Itoa(p.PID))
		return map[string]bool{"closed": err == nil}, "window_error", err

	case "application_minimize":
		var p struct{ PID int `json:"pid"` }
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, "bad_params", err
		}
		err := ControlWindow(p.PID, "minimize")
		return map[string]bool{"ok": err == nil}, "window_error", err

	case "application_maximize":
		var p struct{ PID int `json:"pid"` }
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, "bad_params", err
		}
		err := ControlWindow(p.PID, "maximize")
		return map[string]bool{"ok": err == nil}, "window_error", err

	case "application_focus":
		var p struct{ PID int `json:"pid"` }
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, "bad_params", err
		}
		err := ControlWindow(p.PID, "focus")
		return map[string]bool{"ok": err == nil}, "window_error", err

	default:
		return nil, "unknown_op", fmt.Errorf("unsupported apps/process operation: %s", req.Op)
	}
}

func IsCriticalProcess(name string, pid int) bool {
	if pid <= 4 {
		return true
	}
	return criticalProcesses[strings.ToLower(strings.TrimSpace(name))]
}

func ListProcesses(search, sortBy string, sortDesc bool) ([]ProcessInfo, error) {
	script := `Get-Process | Select-Object Id,ProcessName,@{n='CPU';e={[double]($_.CPU)}},WorkingSet64,MainWindowTitle,Responding,Path | ConvertTo-Json -Compress`
	raw, err := runPSJSON(script)
	if err != nil {
		return nil, err
	}

	type psProc struct {
		Id              int     `json:"Id"`
		ProcessName     string  `json:"ProcessName"`
		CPU             float64 `json:"CPU"`
		WorkingSet64    int64   `json:"WorkingSet64"`
		MainWindowTitle string  `json:"MainWindowTitle"`
		Responding      bool    `json:"Responding"`
		Path            string  `json:"Path"`
	}

	var parsed []psProc
	if bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) {
		var single psProc
		if err := json.Unmarshal(raw, &single); err == nil {
			parsed = append(parsed, single)
		}
	} else {
		if err := json.Unmarshal(raw, &parsed); err != nil {
			return nil, fmt.Errorf("parse process list: %w", err)
		}
	}

	q := strings.ToLower(strings.TrimSpace(search))
	var out []ProcessInfo
	for _, pp := range parsed {
		if q != "" && !strings.Contains(strings.ToLower(pp.ProcessName), q) &&
			!strings.Contains(strings.ToLower(pp.MainWindowTitle), q) {
			continue
		}
		status := "responding"
		if !pp.Responding {
			status = "not_responding"
		}
		out = append(out, ProcessInfo{
			PID:         pp.Id,
			Name:        pp.ProcessName,
			CPUSeconds:  pp.CPU,
			MemoryBytes: pp.WorkingSet64,
			Path:        pp.Path,
			WindowTitle: pp.MainWindowTitle,
			Status:      status,
			Critical:    IsCriticalProcess(pp.ProcessName, pp.Id),
		})
	}

	sort.Slice(out, func(i, j int) bool {
		var less bool
		switch sortBy {
		case "pid":
			less = out[i].PID < out[j].PID
		case "cpu":
			less = out[i].CPUSeconds < out[j].CPUSeconds
		case "memory":
			less = out[i].MemoryBytes < out[j].MemoryBytes
		default:
			less = strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
		}
		if sortDesc {
			return !less
		}
		return less
	})
	return out, nil
}

func InspectProcess(pid int) (*ProcessInfo, error) {
	if pid <= 0 {
		return nil, fmt.Errorf("invalid pid")
	}
	procs, err := ListProcesses("", "pid", false)
	if err != nil {
		return nil, err
	}
	for _, p := range procs {
		if p.PID == pid {
			cp := p
			return &cp, nil
		}
	}
	return nil, fmt.Errorf("process %d not found", pid)
}

func TerminateProcess(pid int, confirm bool) error {
	if !confirm {
		return fmt.Errorf("terminating a process requires explicit confirmation")
	}
	if pid <= 4 {
		return fmt.Errorf("refusing to terminate protected system PID %d", pid)
	}
	if pid == os.Getpid() {
		return fmt.Errorf("refusing to terminate the PocketPC agent process")
	}
	info, err := InspectProcess(pid)
	if err == nil && info.Critical {
		return fmt.Errorf("refusing to terminate critical Windows process %s (%d)", info.Name, pid)
	}

	cmd := exec.Command("taskkill", "/F", "/PID", strconv.Itoa(pid))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("terminate failed: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func ListApplications(runningOnly, includeInstalled bool, search string) ([]ApplicationInfo, error) {
	q := strings.ToLower(strings.TrimSpace(search))
	var apps []ApplicationInfo

	// Running windowed applications
	procs, err := ListProcesses(search, "memory", true)
	if err == nil {
		for _, p := range procs {
			if p.WindowTitle == "" {
				continue
			}
			apps = append(apps, ApplicationInfo{
				Name:        p.Name,
				PID:         p.PID,
				WindowTitle: p.WindowTitle,
				Path:        p.Path,
				Running:     true,
				MemoryBytes: p.MemoryBytes,
				CPUSeconds:  p.CPUSeconds,
			})
		}
	}

	if includeInstalled && !runningOnly {
		script := `Get-ItemProperty HKLM:\Software\Microsoft\Windows\CurrentVersion\Uninstall\*,HKLM:\Software\Wow6432Node\Microsoft\Windows\CurrentVersion\Uninstall\*,HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\* -ErrorAction SilentlyContinue | Where-Object { $_.DisplayName } | Select-Object -Unique DisplayName,InstallLocation | Sort-Object DisplayName | Select-Object -First 200 | ConvertTo-Json -Compress`
		if raw, err := runPSJSON(script); err == nil && len(bytes.TrimSpace(raw)) > 0 {
			type regApp struct {
				DisplayName     string `json:"DisplayName"`
				InstallLocation string `json:"InstallLocation"`
			}
			var regList []regApp
			if bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) {
				var single regApp
				if err := json.Unmarshal(raw, &single); err == nil {
					regList = append(regList, single)
				}
			} else {
				_ = json.Unmarshal(raw, &regList)
			}
			for _, ra := range regList {
				if q != "" && !strings.Contains(strings.ToLower(ra.DisplayName), q) {
					continue
				}
				apps = append(apps, ApplicationInfo{
					Name:    ra.DisplayName,
					Path:    ra.InstallLocation,
					Running: false,
				})
			}
		}
	}

	return apps, nil
}

func LaunchApplication(target string, args []string) (int, error) {
	t := strings.TrimSpace(target)
	if t == "" || strings.ContainsRune(t, 0) {
		return 0, fmt.Errorf("invalid application target")
	}
	cmd := exec.Command(t, args...)
	if err := cmd.Start(); err != nil {
		return 0, fmt.Errorf("launch failed: %w", err)
	}
	pid := cmd.Process.Pid
	_ = cmd.Process.Release()
	return pid, nil
}

func ControlWindow(pid int, action string) error {
	if pid <= 0 {
		return fmt.Errorf("invalid pid")
	}
	hwnds := findWindowsByPID(uint32(pid))
	if len(hwnds) == 0 {
		return fmt.Errorf("no visible window found for pid %d", pid)
	}
	for _, hwnd := range hwnds {
		switch action {
		case "minimize":
			_, _, _ = procShowWindow.Call(hwnd, swMinimize)
		case "maximize":
			_, _, _ = procShowWindow.Call(hwnd, swMaximize)
		case "focus":
			_, _, _ = procShowWindow.Call(hwnd, swRestore)
			_, _, _ = procSetForegroundWindow.Call(hwnd)
		case "close":
			_, _, _ = procPostMessageW.Call(hwnd, wmClose, 0, 0)
		default:
			return fmt.Errorf("unsupported window action: %s", action)
		}
	}
	return nil
}

func findWindowsByPID(targetPID uint32) []uintptr {
	var found []uintptr
	cb := syscall.NewCallback(func(hwnd uintptr, lparam uintptr) uintptr {
		vis, _, _ := procIsWindowVisible.Call(hwnd)
		if vis == 0 {
			return 1
		}
		var pid uint32
		_, _, _ = procGetWindowThreadPID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid == targetPID {
			found = append(found, hwnd)
		}
		return 1
	})
	_, _, _ = procEnumWindows.Call(cb, 0)
	return found
}

func runPSJSON(script string) ([]byte, error) {
	cmd := exec.Command("powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("powershell query failed: %w", err)
	}
	return out.Bytes(), nil
}

func (s *Service) auditLog(action, peerID, out, detail string) {
	if s.audit != nil {
		s.audit.Log("apps", action, peerID, out, detail)
	}
}

func outcome(err error) string {
	if err != nil {
		return "denied_or_error"
	}
	return "ok"
}

func mustMarshal(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
