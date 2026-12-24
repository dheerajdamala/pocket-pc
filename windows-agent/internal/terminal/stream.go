package terminal

import (
	"io"
	"sync/atomic"
)

// pipeOutput reads from r in bounded chunks and invokes onChunk until EOF or error.
func pipeOutput(r io.Reader, chunkSize int, closed *atomic.Bool, onChunk func(data string)) {
	if chunkSize <= 0 {
		chunkSize = 16 * 1024
	}
	buf := make([]byte, chunkSize)
	for {
		n, err := r.Read(buf)
		if n > 0 && !closed.Load() {
			onChunk(string(buf[:n]))
		}
		if err != nil {
			return
		}
	}
}
