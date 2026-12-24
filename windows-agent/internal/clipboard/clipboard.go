//go:build windows

package clipboard

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"github.com/pocketpc/windows-agent/internal/audit"
)

var (
	user32           = syscall.NewLazyDLL("user32.dll")
	kernel32         = syscall.NewLazyDLL("kernel32.dll")
	procOpenClip     = user32.NewProc("OpenClipboard")
	procCloseClip    = user32.NewProc("CloseClipboard")
	procEmptyClip    = user32.NewProc("EmptyClipboard")
	procGetClipData  = user32.NewProc("GetClipboardData")
	procSetClipData  = user32.NewProc("SetClipboardData")
	procGlobalAlloc  = kernel32.NewProc("GlobalAlloc")
	procGlobalLock   = kernel32.NewProc("GlobalLock")
	procGlobalUnlock = kernel32.NewProc("GlobalUnlock")
	procGlobalFree   = kernel32.NewProc("GlobalFree")
	procGlobalSize   = kernel32.NewProc("GlobalSize")
)

const (
	cfUnicodeText = 13
	gmemMoveable  = 0x0002
	maxTextBytes  = 256 * 1024
)

type Service struct {
	mu       sync.Mutex
	enabled  bool
	lastHash string
	audit    *audit.Logger
}

func NewService(enabled bool, aud *audit.Logger) *Service {
	return &Service{enabled: enabled, audit: aud}
}

func (s *Service) SetEnabled(enabled bool) {
	s.mu.Lock()
	s.enabled = enabled
	s.mu.Unlock()
}

func (s *Service) IsEnabled() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.enabled
}

func (s *Service) HandleMessage(peerID, expectedSessionID string, raw []byte) []byte {
	var req struct {
		ReqID     string          `json:"req_id"`
		SessionID string          `json:"session_id"`
		Op        string          `json:"op"`
		Params    json.RawMessage `json:"params,omitempty"`
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		return mustJSON(map[string]any{"ok": false, "error_code": "bad_request", "error": "malformed JSON"})
	}
	if req.SessionID != expectedSessionID {
		return mustJSON(map[string]any{"req_id": req.ReqID, "op": req.Op, "ok": false, "error_code": "unauthorized", "error": "invalid session_id"})
	}

	switch req.Op {
	case "clipboard_set_enabled":
		var p struct {
			Enabled bool `json:"enabled"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return mustJSON(map[string]any{"req_id": req.ReqID, "op": req.Op, "ok": false, "error": err.Error()})
		}
		s.SetEnabled(p.Enabled)
		if s.audit != nil {
			s.audit.Log("clipboard", "permission_changed", peerID, "ok", fmt.Sprintf("enabled=%v", p.Enabled))
		}
		return mustJSON(map[string]any{"req_id": req.ReqID, "op": req.Op, "ok": true, "data": map[string]bool{"enabled": p.Enabled}})

	case "clipboard_get":
		if !s.IsEnabled() {
			return mustJSON(map[string]any{"req_id": req.ReqID, "op": req.Op, "ok": false, "error_code": "permission_denied", "error": "clipboard sync disabled by policy"})
		}
		text, err := GetText()
		if err != nil {
			return mustJSON(map[string]any{"req_id": req.ReqID, "op": req.Op, "ok": false, "error_code": "clipboard_error", "error": err.Error()})
		}
		h := hashText(text)
		s.mu.Lock()
		changed := h != s.lastHash
		s.lastHash = h
		s.mu.Unlock()
		return mustJSON(map[string]any{"req_id": req.ReqID, "op": req.Op, "ok": true, "data": map[string]any{"text": text, "hash": h, "changed": changed}})

	case "clipboard_set":
		if !s.IsEnabled() {
			return mustJSON(map[string]any{"req_id": req.ReqID, "op": req.Op, "ok": false, "error_code": "permission_denied", "error": "clipboard sync disabled by policy"})
		}
		var p struct {
			Text string `json:"text"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return mustJSON(map[string]any{"req_id": req.ReqID, "op": req.Op, "ok": false, "error": err.Error()})
		}
		if len(p.Text) > maxTextBytes {
			return mustJSON(map[string]any{"req_id": req.ReqID, "op": req.Op, "ok": false, "error_code": "too_large", "error": "clipboard text exceeds 256 KiB limit"})
		}
		h := hashText(p.Text)
		s.mu.Lock()
		if h == s.lastHash {
			s.mu.Unlock()
			return mustJSON(map[string]any{"req_id": req.ReqID, "op": req.Op, "ok": true, "data": map[string]any{"skipped": true, "hash": h}})
		}
		s.lastHash = h
		s.mu.Unlock()

		if err := SetText(p.Text); err != nil {
			return mustJSON(map[string]any{"req_id": req.ReqID, "op": req.Op, "ok": false, "error_code": "clipboard_error", "error": err.Error()})
		}
		return mustJSON(map[string]any{"req_id": req.ReqID, "op": req.Op, "ok": true, "data": map[string]any{"hash": h}})

	default:
		return mustJSON(map[string]any{"req_id": req.ReqID, "op": req.Op, "ok": false, "error_code": "unknown_op", "error": "unsupported clipboard op"})
	}
}

func GetText() (string, error) {
	r1, _, err := procOpenClip.Call(0)
	if r1 == 0 {
		return "", fmt.Errorf("OpenClipboard failed: %w", err)
	}
	defer procCloseClip.Call()

	h, _, _ := procGetClipData.Call(cfUnicodeText)
	if h == 0 {
		return "", nil
	}
	sz, _, _ := procGlobalSize.Call(h)
	if sz == 0 || sz > maxTextBytes*2 {
		return "", nil
	}
	ptr, _, _ := procGlobalLock.Call(h)
	if ptr == 0 {
		return "", fmt.Errorf("GlobalLock failed")
	}
	defer procGlobalUnlock.Call(h)

	n := int(sz / 2)
	u16 := unsafe.Slice((*uint16)(unsafe.Pointer(ptr)), n)
	end := len(u16)
	for i, c := range u16 {
		if c == 0 {
			end = i
			break
		}
	}
	return string(utf16.Decode(u16[:end])), nil
}

func SetText(text string) error {
	r1, _, err := procOpenClip.Call(0)
	if r1 == 0 {
		return fmt.Errorf("OpenClipboard failed: %w", err)
	}
	defer procCloseClip.Call()

	procEmptyClip.Call()
	u16 := utf16.Encode([]rune(text + "\x00"))
	byteLen := len(u16) * 2
	hMem, _, err := procGlobalAlloc.Call(gmemMoveable, uintptr(byteLen))
	if hMem == 0 {
		return fmt.Errorf("GlobalAlloc failed: %w", err)
	}
	ptr, _, _ := procGlobalLock.Call(hMem)
	if ptr == 0 {
		return fmt.Errorf("GlobalLock failed")
	}
	dst := unsafe.Slice((*uint16)(unsafe.Pointer(ptr)), len(u16))
	copy(dst, u16)
	procGlobalUnlock.Call(hMem)

	rSet, _, err := procSetClipData.Call(cfUnicodeText, hMem)
	if rSet == 0 {
		procGlobalFree.Call(hMem)
		return fmt.Errorf("SetClipboardData failed: %w", err)
	}
	return nil
}

func hashText(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
