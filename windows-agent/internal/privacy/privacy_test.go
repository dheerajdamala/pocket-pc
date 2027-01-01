//go:build windows

package privacy

import "testing"

func TestOverlayDefaultsDisabledAndSafeClose(t *testing.T) {
	o := New()
	if o.IsEnabled() {
		t.Fatalf("expected privacy overlay disabled by default")
	}
	// Closing/disabling while inactive must be a safe no-op
	o.Disable()
	o.Close()
	if o.IsEnabled() {
		t.Fatalf("expected privacy overlay still disabled")
	}
}
