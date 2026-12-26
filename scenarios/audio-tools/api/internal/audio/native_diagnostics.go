package audio

const nativeDiagnosticLimit = 32 << 10

// nativeDiagnostics keeps the end of a native process's stderr, including
// diagnostics and loudnorm's final measurement. os/exec supplies one writer
// goroutine per stderr stream and reads the buffer only after it joins.
type nativeDiagnostics struct {
	buffer    []byte
	length    int
	next      int
	truncated bool
}

func (d *nativeDiagnostics) Write(p []byte) (int, error) {
	size := len(p)
	if size == 0 {
		return 0, nil
	}
	if d.buffer == nil {
		d.buffer = make([]byte, nativeDiagnosticLimit)
	}
	if size >= nativeDiagnosticLimit {
		d.truncated = d.length > 0 || size > nativeDiagnosticLimit
		copy(d.buffer, p[size-nativeDiagnosticLimit:])
		d.length, d.next = nativeDiagnosticLimit, 0
		return size, nil
	}
	n := copy(d.buffer[d.length:], p)
	d.length += n
	p = p[n:]
	if len(p) > 0 {
		d.truncated = true
		n = copy(d.buffer[d.next:], p)
		copy(d.buffer, p[n:])
		d.next = (d.next + len(p)) % nativeDiagnosticLimit
	}
	return size, nil
}

func (d *nativeDiagnostics) Bytes() []byte {
	if d.next == 0 {
		return d.buffer[:d.length]
	}
	tail := make([]byte, 0, d.length)
	tail = append(tail, d.buffer[d.next:]...)
	return append(tail, d.buffer[:d.next]...)
}

func (d *nativeDiagnostics) String() string {
	tail := string(d.Bytes())
	if d.truncated {
		return "[earlier native diagnostics omitted]\n" + tail
	}
	return tail
}
