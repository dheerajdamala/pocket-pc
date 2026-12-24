//go:build windows

package clipboard

import (
	"encoding/json"
	"testing"
)

func TestClipboardPermissionAndLoopPrevention(t *testing.T) {
	svc := NewService(false, nil)

	// Denied when permission disabled
	raw := svc.HandleMessage("peer-1", "sess-1", []byte(`{"req_id":"c1","session_id":"sess-1","op":"clipboard_get"}`))
	var resp map[string]any
	_ = json.Unmarshal(raw, &resp)
	if resp["ok"] != false || resp["error_code"] != "permission_denied" {
		t.Fatalf("expected permission_denied when disabled, got %+v", resp)
	}

	// Enable explicitly
	svc.HandleMessage("peer-1", "sess-1", []byte(`{"req_id":"c2","session_id":"sess-1","op":"clipboard_set_enabled","params":{"enabled":true}}`))
	if !svc.IsEnabled() {
		t.Fatal("expected clipboard to be enabled")
	}

	// Write text and verify deduplication
	setRaw := svc.HandleMessage("peer-1", "sess-1", []byte(`{"req_id":"c3","session_id":"sess-1","op":"clipboard_set","params":{"text":"pocketpc-clip-test"}}`))
	_ = json.Unmarshal(setRaw, &resp)
	if resp["ok"] != true {
		t.Fatalf("clipboard_set failed: %+v", resp)
	}

	// Second identical write must be skipped (anti-loop)
	setRaw2 := svc.HandleMessage("peer-1", "sess-1", []byte(`{"req_id":"c4","session_id":"sess-1","op":"clipboard_set","params":{"text":"pocketpc-clip-test"}}`))
	var resp2 struct {
		OK   bool `json:"ok"`
		Data struct {
			Skipped bool `json:"skipped"`
		} `json:"data"`
	}
	_ = json.Unmarshal(setRaw2, &resp2)
	if !resp2.OK || !resp2.Data.Skipped {
		t.Fatalf("expected duplicate clipboard_set to be skipped, got %s", string(setRaw2))
	}
}
