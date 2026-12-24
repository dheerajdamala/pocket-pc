//go:build windows

package monitoring

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

var criticalServices = map[string]bool{
	"rpcss":           true,
	"windefend":       true,
	"eventlog":        true,
	"schedule":        true,
	"dhcp":            true,
	"dnscache":        true,
	"mpssvc":          true,
	"plugplay":        true,
	"power":           true,
	"profsvc":         true,
	"samss":           true,
	"winmgmt":         true,
	"securityhealthservice": true,
	"audiosrv":        true,
	"dcomlaunch":      true,
}

type WinServiceInfo struct {
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
	Status      string `json:"status"`
	StartType   string `json:"start_type"`
	Critical    bool   `json:"critical"`
}

func IsCriticalService(name string) bool {
	return criticalServices[strings.ToLower(strings.TrimSpace(name))]
}

func ListServices(search string) ([]WinServiceInfo, error) {
	script := `Get-Service | Select-Object Name,DisplayName,@{n='Status';e={$_.Status.ToString()}},@{n='StartType';e={$_.StartType.ToString()}} | Sort-Object Name | ConvertTo-Json -Compress`
	raw, err := runPS(script)
	if err != nil {
		return nil, err
	}

	type rawSvc struct {
		Name        string `json:"Name"`
		DisplayName string `json:"DisplayName"`
		Status      string `json:"Status"`
		StartType   string `json:"StartType"`
	}
	var parsed []rawSvc
	trimmed := bytes.TrimSpace(raw)
	if bytes.HasPrefix(trimmed, []byte("{")) {
		var single rawSvc
		if err := json.Unmarshal(trimmed, &single); err == nil {
			parsed = append(parsed, single)
		}
	} else {
		if err := json.Unmarshal(trimmed, &parsed); err != nil {
			return nil, fmt.Errorf("parse services: %w", err)
		}
	}

	q := strings.ToLower(strings.TrimSpace(search))
	var out []WinServiceInfo
	for _, rs := range parsed {
		if q != "" && !strings.Contains(strings.ToLower(rs.Name), q) &&
			!strings.Contains(strings.ToLower(rs.DisplayName), q) {
			continue
		}
		out = append(out, WinServiceInfo{
			Name:        rs.Name,
			DisplayName: rs.DisplayName,
			Status:      rs.Status,
			StartType:   rs.StartType,
			Critical:    IsCriticalService(rs.Name),
		})
	}
	return out, nil
}

func ControlService(name, action string, confirm bool) error {
	if !confirm {
		return fmt.Errorf("service control requires explicit confirmation")
	}
	n := strings.TrimSpace(name)
	if n == "" || strings.ContainsAny(n, " ;|&`$()") {
		return fmt.Errorf("invalid service name")
	}
	a := strings.ToLower(strings.TrimSpace(action))
	if (a == "stop" || a == "restart") && IsCriticalService(n) {
		return fmt.Errorf("refusing to %s critical Windows service %s", a, n)
	}
	var cmdlet string
	switch a {
	case "start":
		cmdlet = "Start-Service"
	case "stop":
		cmdlet = "Stop-Service"
	case "restart":
		cmdlet = "Restart-Service"
	default:
		return fmt.Errorf("unsupported service action: %s", action)
	}
	_, err := runPS(fmt.Sprintf(`%s -Name '%s' -ErrorAction Stop`, cmdlet, n))
	return err
}
