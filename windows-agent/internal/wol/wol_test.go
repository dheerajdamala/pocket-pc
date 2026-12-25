package wol

import "testing"

func TestMagicPacketRejectsInvalidMAC(t *testing.T) {
	if err := SendMagicPacket("not-a-mac", ""); err == nil {
		t.Fatal("expected invalid MAC to return error")
	}
}
