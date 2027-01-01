package audio

import (
	"bytes"
	"io"
)

// readOggOpusPackets reads an Ogg stream produced by ffmpeg (-c:a libopus -f ogg)
// and invokes onPacket with each raw Opus audio frame (skipping OpusHead/OpusTags headers).
func readOggOpusPackets(r io.Reader, onPacket func(pkt []byte)) error {
	hdr := make([]byte, 27)
	var current []byte

	for {
		if _, err := io.ReadFull(r, hdr); err != nil {
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				return nil
			}
			return err
		}
		if string(hdr[0:4]) != "OggS" {
			// Resync to next OggS capture pattern if needed
			continue
		}
		numSegs := int(hdr[26])
		segTable := make([]byte, numSegs)
		if _, err := io.ReadFull(r, segTable); err != nil {
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				return nil
			}
			return err
		}
		bodyLen := 0
		for _, s := range segTable {
			bodyLen += int(s)
		}
		body := make([]byte, bodyLen)
		if _, err := io.ReadFull(r, body); err != nil {
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				return nil
			}
			return err
		}

		pos := 0
		for _, seg := range segTable {
			s := int(seg)
			if pos+s > len(body) {
				break
			}
			current = append(current, body[pos:pos+s]...)
			pos += s
			if s < 255 {
				// End of Ogg packet
				if len(current) > 0 && !bytes.HasPrefix(current, []byte("OpusHead")) && !bytes.HasPrefix(current, []byte("OpusTags")) {
					pkt := make([]byte, len(current))
					copy(pkt, current)
					if onPacket != nil {
						onPacket(pkt)
					}
				}
				current = current[:0]
			}
		}
	}
}
