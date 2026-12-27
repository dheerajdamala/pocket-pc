//go:build windows

package camera

import "testing"

func TestParseVideoDevices(t *testing.T) {
	sample := `
[dshow @ 000001] "Integrated Camera" (video)
[dshow @ 000001]   Alternative name "@device_pnp_\\?\usb#vid_1234"
[dshow @ 000001] "Microphone Array (Realtek)" (audio)
[dshow @ 000001] "USB2.0 HD UVC WebCam" (video)
[dshow @ 000001] "Integrated Camera" (video)
`
	devs := ParseVideoDevices(sample)
	if len(devs) != 2 {
		t.Fatalf("expected 2 unique video devices, got %d: %v", len(devs), devs)
	}
	if devs[0] != "Integrated Camera" || devs[1] != "USB2.0 HD UVC WebCam" {
		t.Fatalf("unexpected devices: %v", devs)
	}
}
