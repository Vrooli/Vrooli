package buildrepair

import "sync"

// DiagnosticBuffer keeps a bounded tail of compiler output while callers
// continue streaming the full output to their existing writers.
type DiagnosticBuffer struct {
	mu    sync.Mutex
	data  []byte
	limit int
}

func NewDiagnosticBuffer(limit int) *DiagnosticBuffer {
	return &DiagnosticBuffer{limit: limit}
}

func (b *DiagnosticBuffer) Write(data []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.limit <= 0 {
		return len(data), nil
	}
	if len(data) >= b.limit {
		b.data = append(b.data[:0], data[len(data)-b.limit:]...)
		return len(data), nil
	}
	if overflow := len(b.data) + len(data) - b.limit; overflow > 0 {
		copy(b.data, b.data[overflow:])
		b.data = b.data[:len(b.data)-overflow]
	}
	b.data = append(b.data, data...)
	return len(data), nil
}

func (b *DiagnosticBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.data)
}
