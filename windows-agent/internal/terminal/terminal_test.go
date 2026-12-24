//go:build windows

package terminal

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPowerShellAndCMDPersistentSessions(t *testing.T) {
	mgr := NewManager(DefaultPolicy(), nil)
	defer mgr.CloseAll()

	// Unauthorized session check
	badRaw := mgr.HandleMessage("peer-1", "valid-sess", []byte(`{"req_id":"r0","session_id":"wrong","op":"terminal_create"}`), nil)
	var badResp Response
	_ = json.Unmarshal(badRaw, &badResp)
	if badResp.OK || badResp.ErrorCode != "unauthorized" {
		t.Fatalf("expected unauthorized response, got %+v", badResp)
	}

	// 1. Persistent PowerShell session
	var psMu sync.Mutex
	var psBuf strings.Builder
	createPSRaw := mgr.HandleMessage("peer-1", "valid-sess", []byte(`{"req_id":"r1","session_id":"valid-sess","op":"terminal_create","params":{"shell":"powershell"}}`), func(ev OutputEvent) {
		psMu.Lock()
		psBuf.WriteString(ev.Data)
		psMu.Unlock()
	})
	var createPSResp struct {
		OK   bool        `json:"ok"`
		Data SessionInfo `json:"data"`
	}
	if err := json.Unmarshal(createPSRaw, &createPSResp); err != nil || !createPSResp.OK {
		t.Fatalf("create PowerShell failed: %s", string(createPSRaw))
	}
	psID := createPSResp.Data.TermID

	start := time.Now()
	in1, _ := json.Marshal(map[string]any{
		"req_id": "r2", "session_id": "valid-sess", "op": "terminal_input",
		"params": map[string]string{"term_id": psID, "data": "$pocketVal = 42; Write-Output \"STEP1=$pocketVal\"\n"},
	})
	mgr.HandleMessage("peer-1", "valid-sess", in1, nil)
	// Second command verifies state persisted in the SAME shell process
	in2, _ := json.Marshal(map[string]any{
		"req_id": "r3", "session_id": "valid-sess", "op": "terminal_input",
		"params": map[string]string{"term_id": psID, "data": "Write-Output \"PERSIST=$pocketVal\"\n"},
	})
	mgr.HandleMessage("peer-1", "valid-sess", in2, nil)

	waitForOutput(t, &psMu, &psBuf, "PERSIST=42", 8*time.Second)
	t.Logf("PowerShell persistent session round-trip latency: %v", time.Since(start))

	// 2. Concurrent CMD session
	var cmdMu sync.Mutex
	var cmdBuf strings.Builder
	createCMDRaw := mgr.HandleMessage("peer-1", "valid-sess", []byte(`{"req_id":"r4","session_id":"valid-sess","op":"terminal_create","params":{"shell":"cmd"}}`), func(ev OutputEvent) {
		cmdMu.Lock()
		cmdBuf.WriteString(ev.Data)
		cmdMu.Unlock()
	})
	var createCMDResp struct {
		OK   bool        `json:"ok"`
		Data SessionInfo `json:"data"`
	}
	if err := json.Unmarshal(createCMDRaw, &createCMDResp); err != nil || !createCMDResp.OK {
		t.Fatalf("create CMD failed: %s", string(createCMDRaw))
	}
	cmdID := createCMDResp.Data.TermID

	inCMD, _ := json.Marshal(map[string]any{
		"req_id": "r5", "session_id": "valid-sess", "op": "terminal_input",
		"params": map[string]string{"term_id": cmdID, "data": "echo CMD_OK_123\r\n"},
	})
	mgr.HandleMessage("peer-1", "valid-sess", inCMD, nil)
	waitForOutput(t, &cmdMu, &cmdBuf, "CMD_OK_123", 6*time.Second)

	// Close both cleanly
	closePS, _ := json.Marshal(map[string]any{"req_id": "r6", "session_id": "valid-sess", "op": "terminal_close", "params": map[string]string{"term_id": psID}})
	mgr.HandleMessage("peer-1", "valid-sess", closePS, nil)
	closeCMD, _ := json.Marshal(map[string]any{"req_id": "r7", "session_id": "valid-sess", "op": "terminal_close", "params": map[string]string{"term_id": cmdID}})
	mgr.HandleMessage("peer-1", "valid-sess", closeCMD, nil)
}

func waitForOutput(t *testing.T, mu *sync.Mutex, buf *strings.Builder, needle string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		mu.Lock()
		got := buf.String()
		mu.Unlock()
		if strings.Contains(got, needle) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	t.Fatalf("timed out waiting for %q; got output:\n%s", needle, buf.String())
}
