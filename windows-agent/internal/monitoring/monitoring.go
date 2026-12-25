//go:build windows

package monitoring

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/pocketpc/windows-agent/internal/audit"
	"github.com/pocketpc/windows-agent/internal/files"
)

var (
	kernel32               = syscall.NewLazyDLL("kernel32.dll")
	procGlobalMemoryStatus = kernel32.NewProc("GlobalMemoryStatusEx")
	procGetSystemTimes     = kernel32.NewProc("GetSystemTimes")
	procGetSystemPower     = kernel32.NewProc("GetSystemPowerStatus")
	procGetTickCount64     = kernel32.NewProc("GetTickCount64")
)

type memoryStatusEx struct {
	DwLength                uint32
	DwMemoryLoad            uint32
	UllTotalPhys            uint64
	UllAvailPhys            uint64
	UllTotalPageFile        uint64
	UllAvailPageFile        uint64
	UllTotalVirtual         uint64
	UllAvailVirtual         uint64
	UllAvailExtendedVirtual uint64
}

type fileTime struct {
	Low  uint32
	High uint32
}

func (ft fileTime) uint64() uint64 {
	return uint64(ft.High)<<32 | uint64(ft.Low)
}

type systemPowerStatus struct {
	ACLineStatus        byte
	BatteryFlag         byte
	BatteryLifePercent  byte
	SystemStatusFlag    byte
	BatteryLifeTime     uint32
	BatteryFullLifeTime uint32
}

type CPUInfo struct {
	Model          string  `json:"model"`
	Cores          int     `json:"cores"`
	Threads        int     `json:"threads"`
	UsagePercent   float64 `json:"usage_percent"`
}

type RAMInfo struct {
	TotalBytes     uint64  `json:"total_bytes"`
	UsedBytes      uint64  `json:"used_bytes"`
	AvailableBytes uint64  `json:"available_bytes"`
	UsagePercent   float64 `json:"usage_percent"`
	CommitTotal    uint64  `json:"commit_total_bytes"`
	CommitUsed     uint64  `json:"commit_used_bytes"`
}

type GPUInfo struct {
	Name            string `json:"name"`
	VRAMBytes       uint64 `json:"vram_bytes"`
	DriverVersion   string `json:"driver_version,omitempty"`
}

type BatteryInfo struct {
	Present          bool `json:"present"`
	Percent          int  `json:"percent"`
	Charging         bool `json:"charging"`
	ACPlugged        bool `json:"ac_plugged"`
	RemainingSeconds int  `json:"remaining_seconds,omitempty"`
}

type NetworkIfaceInfo struct {
	Name      string   `json:"name"`
	Addresses []string `json:"addresses"`
	Up        bool     `json:"up"`
}

type SystemInfo struct {
	ComputerName string `json:"computer_name"`
	OSVersion    string `json:"os_version"`
	Architecture string `json:"architecture"`
	UptimeSec    uint64 `json:"uptime_seconds"`
	User         string `json:"user"`
}

type Snapshot struct {
	Timestamp int64              `json:"timestamp"`
	Profile   string             `json:"profile"`
	KeepAwake bool               `json:"keep_awake"`
	CPU       CPUInfo            `json:"cpu"`
	RAM       RAMInfo            `json:"ram"`
	GPUs      []GPUInfo          `json:"gpus"`
	Storage   []files.DriveInfo  `json:"storage"`
	Network   []NetworkIfaceInfo `json:"network"`
	Battery   BatteryInfo        `json:"battery"`
	System    SystemInfo         `json:"system"`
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
	audit       *audit.Logger
	mu          sync.Mutex
	profile     string
	prevIdle    uint64
	prevKernel  uint64
	prevUser    uint64
	cpuModel    string
	osVersion   string
	gpus        []GPUInfo
	staticReady bool
	keepAwake   bool
}

func NewService(aud *audit.Logger) *Service {
	s := &Service{
		audit:   aud,
		profile: "balanced",
	}
	s.sampleCPUDelta()
	return s
}

func (s *Service) HandleMessage(peerID, expectedSessionID string, raw []byte) []byte {
	var req Request
	if err := json.Unmarshal(raw, &req); err != nil {
		return mustJSON(Response{OK: false, ErrorCode: "bad_request", Error: "malformed JSON"})
	}
	if req.SessionID != expectedSessionID {
		s.auditLog("auth", peerID, "denied", "session_id mismatch")
		return mustJSON(Response{ReqID: req.ReqID, Op: req.Op, OK: false, ErrorCode: "unauthorized", Error: "invalid session_id"})
	}

	data, code, err := s.dispatch(peerID, req)
	if err != nil {
		return mustJSON(Response{ReqID: req.ReqID, Op: req.Op, OK: false, ErrorCode: code, Error: err.Error()})
	}
	return mustJSON(Response{ReqID: req.ReqID, Op: req.Op, OK: true, Data: data})
}

func (s *Service) dispatch(peerID string, req Request) (any, string, error) {
	switch req.Op {
	case "system_set_keep_awake":
		var p struct {
			Enabled bool `json:"enabled"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, "bad_params", err
		}
		err := s.SetKeepAwake(p.Enabled)
		s.auditLog("keep_awake", peerID, outcome(err), fmt.Sprintf("enabled=%v", p.Enabled))
		return map[string]bool{"enabled": s.KeepAwake()}, "keep_awake_error", err

	case "system_snapshot":
		snap := s.Snapshot()
		return snap, "", nil

	case "system_set_profile":
		var p struct {
			Profile string `json:"profile"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, "bad_params", err
		}
		if err := s.SetProfile(p.Profile); err != nil {
			return nil, "bad_profile", err
		}
		return map[string]string{"profile": s.profile}, "", nil

	case "service_list":
		var p struct {
			Search string `json:"search"`
		}
		if len(req.Params) > 0 {
			_ = json.Unmarshal(req.Params, &p)
		}
		list, err := ListServices(p.Search)
		return map[string]any{"services": list}, "service_error", err

	case "service_control":
		var p struct {
			Name    string `json:"name"`
			Action  string `json:"action"` // start, stop, restart
			Confirm bool   `json:"confirm"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, "bad_params", err
		}
		err := ControlService(p.Name, p.Action, p.Confirm)
		s.auditLog("service_"+p.Action, peerID, outcome(err), p.Name)
		return map[string]bool{"ok": err == nil}, "service_control_error", err

	case "power_action":
		var p struct {
			Action   string `json:"action"` // lock, sleep, hibernate, restart, shutdown, cancel_shutdown
			Confirm  bool   `json:"confirm"`
			DelaySec int    `json:"delay_sec"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, "bad_params", err
		}
		err := ExecutePowerAction(p.Action, p.Confirm, p.DelaySec)
		s.auditLog("power_"+p.Action, peerID, outcome(err), fmt.Sprintf("delay=%d", p.DelaySec))
		return map[string]bool{"ok": err == nil}, "power_error", err

	default:
		return nil, "unknown_op", fmt.Errorf("unsupported system operation: %s", req.Op)
	}
}

func (s *Service) SetProfile(profile string) error {
	switch strings.ToLower(profile) {
	case "low_power", "balanced", "high_detail":
		s.mu.Lock()
		s.profile = strings.ToLower(profile)
		s.mu.Unlock()
		return nil
	default:
		return fmt.Errorf("invalid profile: %s", profile)
	}
}

func (s *Service) Snapshot() Snapshot {
	s.ensureStaticInfo()

	cpuPct := s.sampleCPUDelta()
	ram := getRAMInfo()
	bat := getBatteryInfo()
	drives, _ := files.ListDrives(nil)
	host, _ := os.Hostname()
	uptimeMs, _, _ := procGetTickCount64.Call()

	s.mu.Lock()
	model := s.cpuModel
	osVer := s.osVersion
	gpus := append([]GPUInfo(nil), s.gpus...)
	prof := s.profile
	s.mu.Unlock()

	return Snapshot{
		Timestamp: time.Now().Unix(),
		Profile:   prof,
		KeepAwake: s.KeepAwake(),
		CPU: CPUInfo{
			Model:        model,
			Cores:        runtime.NumCPU(),
			Threads:      runtime.NumCPU(),
			UsagePercent: cpuPct,
		},
		RAM:     ram,
		GPUs:    gpus,
		Storage: drives,
		Network: getNetworkInterfaces(),
		Battery: bat,
		System: SystemInfo{
			ComputerName: host,
			OSVersion:    osVer,
			Architecture: runtime.GOARCH,
			UptimeSec:    uint64(uptimeMs) / 1000,
			User:         os.Getenv("USERNAME"),
		},
	}
}

func (s *Service) sampleCPUDelta() float64 {
	var idle, kernel, user fileTime
	r1, _, _ := procGetSystemTimes.Call(
		uintptr(unsafe.Pointer(&idle)),
		uintptr(unsafe.Pointer(&kernel)),
		uintptr(unsafe.Pointer(&user)),
	)
	if r1 == 0 {
		return 0
	}
	iNow, kNow, uNow := idle.uint64(), kernel.uint64(), user.uint64()

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.prevKernel == 0 && s.prevUser == 0 {
		s.prevIdle, s.prevKernel, s.prevUser = iNow, kNow, uNow
		return 0
	}
	di := iNow - s.prevIdle
	dk := kNow - s.prevKernel
	du := uNow - s.prevUser
	s.prevIdle, s.prevKernel, s.prevUser = iNow, kNow, uNow

	total := dk + du
	if total == 0 || di > total {
		return 0
	}
	pct := float64(total-di) * 100.0 / float64(total)
	if pct < 0 {
		pct = 0
	} else if pct > 100 {
		pct = 100
	}
	return pct
}

func (s *Service) ensureStaticInfo() {
	s.mu.Lock()
	if s.staticReady {
		s.mu.Unlock()
		return
	}
	s.staticReady = true
	s.mu.Unlock()

	cpuOut, err := runPS(`(Get-CimInstance Win32_Processor | Select-Object -First 1 -ExpandProperty Name)`)
	if err == nil {
		s.mu.Lock()
		s.cpuModel = strings.TrimSpace(string(cpuOut))
		s.mu.Unlock()
	}

	osOut, err := runPS(`(Get-CimInstance Win32_OperatingSystem | Select-Object -ExpandProperty Caption)`)
	if err == nil {
		s.mu.Lock()
		s.osVersion = strings.TrimSpace(string(osOut))
		s.mu.Unlock()
	}

	gpuOut, err := runPS(`Get-CimInstance Win32_VideoController | Select-Object Name,AdapterRAM,DriverVersion | ConvertTo-Json -Compress`)
	if err == nil && len(bytes.TrimSpace(gpuOut)) > 0 {
		type rawGPU struct {
			Name          string `json:"Name"`
			AdapterRAM    uint64 `json:"AdapterRAM"`
			DriverVersion string `json:"DriverVersion"`
		}
		var rawList []rawGPU
		trimmed := bytes.TrimSpace(gpuOut)
		if bytes.HasPrefix(trimmed, []byte("{")) {
			var g rawGPU
			if json.Unmarshal(trimmed, &g) == nil {
				rawList = append(rawList, g)
			}
		} else {
			_ = json.Unmarshal(trimmed, &rawList)
		}
		var gpus []GPUInfo
		for _, rg := range rawList {
			gpus = append(gpus, GPUInfo{
				Name:          rg.Name,
				VRAMBytes:     rg.AdapterRAM,
				DriverVersion: rg.DriverVersion,
			})
		}
		s.mu.Lock()
		s.gpus = gpus
		s.mu.Unlock()
	}
}

func getRAMInfo() RAMInfo {
	var ms memoryStatusEx
	ms.DwLength = uint32(unsafe.Sizeof(ms))
	r1, _, _ := procGlobalMemoryStatus.Call(uintptr(unsafe.Pointer(&ms)))
	if r1 == 0 {
		return RAMInfo{}
	}
	used := ms.UllTotalPhys - ms.UllAvailPhys
	var commitUsed uint64
	if ms.UllTotalPageFile >= ms.UllAvailPageFile {
		commitUsed = ms.UllTotalPageFile - ms.UllAvailPageFile
	}
	return RAMInfo{
		TotalBytes:     ms.UllTotalPhys,
		UsedBytes:      used,
		AvailableBytes: ms.UllAvailPhys,
		UsagePercent:   float64(ms.DwMemoryLoad),
		CommitTotal:    ms.UllTotalPageFile,
		CommitUsed:     commitUsed,
	}
}

func getBatteryInfo() BatteryInfo {
	var sps systemPowerStatus
	r1, _, _ := procGetSystemPower.Call(uintptr(unsafe.Pointer(&sps)))
	if r1 == 0 {
		return BatteryInfo{Present: false}
	}
	present := (sps.BatteryFlag & 128) == 0 && sps.BatteryLifePercent != 255
	pct := 0
	if present {
		pct = int(sps.BatteryLifePercent)
	}
	rem := 0
	if sps.BatteryLifeTime != 0xFFFFFFFF {
		rem = int(sps.BatteryLifeTime)
	}
	return BatteryInfo{
		Present:          present,
		Percent:          pct,
		Charging:         (sps.BatteryFlag & 8) != 0,
		ACPlugged:        sps.ACLineStatus == 1,
		RemainingSeconds: rem,
	}
}

func getNetworkInterfaces() []NetworkIfaceInfo {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []NetworkIfaceInfo
	for _, iface := range ifaces {
		if iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := iface.Addrs()
		var ipStrs []string
		for _, a := range addrs {
			ipStrs = append(ipStrs, a.String())
		}
		if len(ipStrs) == 0 {
			continue
		}
		out = append(out, NetworkIfaceInfo{
			Name:      iface.Name,
			Addresses: ipStrs,
			Up:        iface.Flags&net.FlagUp != 0,
		})
	}
	return out
}

func runPS(script string) ([]byte, error) {
	cmd := exec.Command("powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func (s *Service) auditLog(action, peerID, out, detail string) {
	if s.audit != nil {
		s.audit.Log("system", action, peerID, out, detail)
	}
}

func outcome(err error) string {
	if err != nil {
		return "denied_or_error"
	}
	return "ok"
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
