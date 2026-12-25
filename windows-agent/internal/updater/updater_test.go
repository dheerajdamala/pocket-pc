package updater

import "testing"

func TestIsNewer(t *testing.T) {
	if !IsNewer("1.0.1", "1.0.0") {
		t.Fatal("expected 1.0.1 > 1.0.0")
	}
	if !IsNewer("v1.2.0", "1.0.9") {
		t.Fatal("expected v1.2.0 > 1.0.9")
	}
	if IsNewer("1.0.0", "1.0.0") {
		t.Fatal("expected 1.0.0 == 1.0.0")
	}
	if IsNewer("0.9.9", "1.0.0") {
		t.Fatal("expected 0.9.9 < 1.0.0")
	}
}
