package input

import (
	"testing"
)

func TestControlMessageValidation(t *testing.T) {
	validCases := [][]byte{
		[]byte(`{"type":"mouse_move","x":0.5,"y":0.25}`),
		[]byte(`{"type":"mouse_button","button":"left","action":"click","x":0.1,"y":0.9}`),
		[]byte(`{"type":"mouse_scroll","dx":0,"dy":-120}`),
		[]byte(`{"type":"key_event","action":"press","vk":65,"modifiers":["ctrl"]}`),
		[]byte(`{"type":"shortcut","combo":"ctrl+shift+esc"}`),
	}
	for _, raw := range validCases {
		if _, err := ParseAndValidate(raw); err != nil {
			t.Fatalf("expected valid message %s, got err: %v", string(raw), err)
		}
	}

	invalidCases := [][]byte{
		[]byte(`{}`),
		[]byte(`{"type":"mouse_move","x":1.5,"y":0.5}`),
		[]byte(`{"type":"mouse_button","button":"extra","action":"click","x":0.5,"y":0.5}`),
		[]byte(`{"type":"key_event","action":"press","vk":999}`),
		[]byte(`{"type":"shortcut","combo":"rm -rf /"}`),
	}
	for _, raw := range invalidCases {
		if _, err := ParseAndValidate(raw); err == nil {
			t.Fatalf("expected error for invalid message %s", string(raw))
		}
	}
}

func TestRateLimiter(t *testing.T) {
	rl := NewRateLimiter(10, 3)
	if !rl.Allow() || !rl.Allow() || !rl.Allow() {
		t.Fatal("expected initial burst of 3 to pass")
	}
	if rl.Allow() {
		t.Fatal("expected 4th immediate event to be throttled")
	}
}
