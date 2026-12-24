//go:build windows

package audio

import (
	"encoding/json"
	"testing"
)

func TestAudioPermissionMuteAndVolume(t *testing.T) {
	svc := NewService(nil, nil)
	defer svc.Stop()

	// Unauthorized session rejected
	badRaw := svc.HandleMessage("peer-1", "sess-1", []byte(`{"req_id":"a0","session_id":"wrong","op":"audio_status"}`))
	var badResp map[string]any
	_ = json.Unmarshal(badRaw, &badResp)
	if badResp["ok"] != false || badResp["error_code"] != "unauthorized" {
		t.Fatalf("expected unauthorized, got %+v", badResp)
	}

	// Capture must fail while permission disabled
	if err := svc.StartCapture("", nil); err == nil {
		t.Fatal("expected StartCapture to fail when permission disabled")
	}

	st := svc.Status()
	t.Logf("Audio devices detected on host: %v", st.Devices)

	// Enable, mute, and clamp volume
	svc.HandleMessage("peer-1", "sess-1", []byte(`{"req_id":"a1","session_id":"sess-1","op":"audio_set_enabled","params":{"enabled":true}}`))
	svc.HandleMessage("peer-1", "sess-1", []byte(`{"req_id":"a2","session_id":"sess-1","op":"audio_set_mute","params":{"muted":true}}`))
	svc.HandleMessage("peer-1", "sess-1", []byte(`{"req_id":"a3","session_id":"sess-1","op":"audio_set_volume","params":{"volume":1.5}}`))

	st = svc.Status()
	if !st.Enabled || !st.Muted || st.Volume != 1.0 {
		t.Fatalf("unexpected audio status: %+v", st)
	}
}
