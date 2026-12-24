//go:build windows

package monitoring

import (
	"encoding/json"
	"testing"
)

func TestSystemSnapshotAndSafetyGuards(t *testing.T) {
	svc := NewService(nil)

	// Unauthorized session check
	badRaw := svc.HandleMessage("peer-1", "valid-sess", []byte(`{"req_id":"m0","session_id":"wrong","op":"system_snapshot"}`))
	var badResp Response
	_ = json.Unmarshal(badRaw, &badResp)
	if badResp.OK || badResp.ErrorCode != "unauthorized" {
		t.Fatalf("expected unauthorized, got %+v", badResp)
	}

	snap := svc.Snapshot()
	if snap.RAM.TotalBytes == 0 {
		t.Fatal("expected non-zero RAM total bytes")
	}
	if snap.CPU.Cores <= 0 {
		t.Fatal("expected positive CPU core count")
	}
	t.Logf("Host=%s OS=%q CPU=%q (%d cores, %.1f%%) RAM=%.1f%% GPUs=%d Battery=%d%% (AC=%v) Uptime=%ds",
		snap.System.ComputerName, snap.System.OSVersion, snap.CPU.Model, snap.CPU.Cores,
		snap.CPU.UsagePercent, snap.RAM.UsagePercent, len(snap.GPUs),
		snap.Battery.Percent, snap.Battery.ACPlugged, snap.System.UptimeSec)

	// Power confirmation safeguards
	if err := ExecutePowerAction("shutdown", false, 0); err == nil {
		t.Fatal("expected unconfirmed shutdown to be rejected")
	}
	if err := ExecutePowerAction("restart", false, 0); err == nil {
		t.Fatal("expected unconfirmed restart to be rejected")
	}

	// Service protection safeguards
	if err := ControlService("WinDefend", "stop", true); err == nil {
		t.Fatal("expected stopping critical service WinDefend to be rejected")
	}
	if err := ControlService("Spooler", "restart", false); err == nil {
		t.Fatal("expected unconfirmed service restart to be rejected")
	}
}
