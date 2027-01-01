package audio

import (
	"bytes"
	"testing"
)

func buildOggPage(payloads ...[]byte) []byte {
	var segs []byte
	var body []byte
	for _, p := range payloads {
		rem := len(p)
		for rem >= 255 {
			segs = append(segs, 255)
			rem -= 255
		}
		segs = append(segs, byte(rem))
		body = append(body, p...)
	}
	hdr := make([]byte, 27)
	copy(hdr[0:4], "OggS")
	hdr[26] = byte(len(segs))
	out := make([]byte, 0, len(hdr)+len(segs)+len(body))
	out = append(out, hdr...)
	out = append(out, segs...)
	out = append(out, body...)
	return out
}

func TestReadOggOpusPackets(t *testing.T) {
	var stream bytes.Buffer
	stream.Write(buildOggPage([]byte("OpusHead\x01\x02")))
	stream.Write(buildOggPage([]byte("OpusTags\x00\x00")))
	longPkt := bytes.Repeat([]byte{0xAA}, 300)
	stream.Write(buildOggPage([]byte{0x01, 0x02, 0x03}, longPkt))

	var got [][]byte
	if err := readOggOpusPackets(&stream, func(pkt []byte) {
		got = append(got, pkt)
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 audio packets (headers skipped), got %d", len(got))
	}
	if len(got[0]) != 3 || got[0][0] != 0x01 {
		t.Fatalf("unexpected first packet: %v", got[0])
	}
	if len(got[1]) != 300 || got[1][0] != 0xAA {
		t.Fatalf("unexpected second (multi-segment) packet len=%d", len(got[1]))
	}
}
