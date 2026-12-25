package wol

import (
	"fmt"
	"net"
)

// SendMagicPacket broadcasts a Wake-on-LAN magic packet (6x 0xFF + 16x MAC) to the given MAC address.
func SendMagicPacket(macStr, broadcastAddr string) error {
	mac, err := net.ParseMAC(macStr)
	if err != nil {
		return fmt.Errorf("invalid MAC address: %w", err)
	}
	if len(mac) != 6 {
		return fmt.Errorf("Wake-on-LAN requires a 6-byte Ethernet MAC address")
	}
	if broadcastAddr == "" {
		broadcastAddr = "255.255.255.255:9"
	}

	packet := make([]byte, 6+16*6)
	for i := 0; i < 6; i++ {
		packet[i] = 0xFF
	}
	for i := 0; i < 16; i++ {
		copy(packet[6+i*6:], mac)
	}

	addr, err := net.ResolveUDPAddr("udp4", broadcastAddr)
	if err != nil {
		return fmt.Errorf("resolve broadcast addr: %w", err)
	}
	conn, err := net.DialUDP("udp4", nil, addr)
	if err != nil {
		return fmt.Errorf("dial udp: %w", err)
	}
	defer conn.Close()

	_, err = conn.Write(packet)
	return err
}
