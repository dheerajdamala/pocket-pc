//go:build windows

package apps

import (
	"encoding/json"
	"os"
	"testing"
)

func TestProcessAndApplicationGuards(t *testing.T) {
	svc := NewService(nil)

	// Unauthorized check
	badRaw := svc.HandleMessage("peer-1", "valid-sess", []byte(`{"req_id":"a0","session_id":"wrong","op":"process_list"}`))
	var badResp Response
	_ = json.Unmarshal(badRaw, &badResp)
	if badResp.OK || badResp.ErrorCode != "unauthorized" {
		t.Fatalf("expected unauthorized, got %+v", badResp)
	}

	// List processes on actual Windows host
	procs, err := ListProcesses("", "memory", true)
	if err != nil {
		t.Fatalf("ListProcesses: %v", err)
	}
	if len(procs) == 0 {
		t.Fatal("expected non-empty process list")
	}
	t.Logf("Enumerated %d live Windows processes (top: %s pid=%d mem=%d)", len(procs), procs[0].Name, procs[0].PID, procs[0].MemoryBytes)

	// Safeguard: unconfirmed terminate must fail
	if err := TerminateProcess(os.Getpid(), false); err == nil {
		t.Fatal("expected unconfirmed terminate to fail")
	}
	// Safeguard: critical system PID must fail even with confirm=true
	if err := TerminateProcess(4, true); err == nil {
		t.Fatal("expected terminating system PID 4 to fail")
	}
	// Safeguard: self-terminate must fail
	if err := TerminateProcess(os.Getpid(), true); err == nil {
		t.Fatal("expected terminating agent itself to fail")
	}
	if !IsCriticalProcess("lsass", 600) {
		t.Fatal("expected lsass to be marked critical")
	}

	// List running applications
	runningApps, err := ListApplications(true, false, "")
	if err != nil {
		t.Fatalf("ListApplications: %v", err)
	}
	t.Logf("Enumerated %d running windowed applications", len(runningApps))
}
