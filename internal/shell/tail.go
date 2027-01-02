package shell

import (
	"bytes"
	"strings"
	"sync"
)

// Tail is a writer that remembers only the end of what a command printed, where
// its reason usually stands. Both outputs of a command may write to one.
type Tail struct {
	Limit int // in bytes

	mu   sync.Mutex
	kept []byte
}

func (t *Tail) Write(text []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.kept = append(t.kept, text[max(0, len(text)-t.Limit):]...)
	if over := len(t.kept) - t.Limit; over > 0 {
		t.kept = append(t.kept[:0], t.kept[over:]...)
	}
	return len(text), nil
}

// Bytes is a copy of what was kept, without a letter that was cut in half.
func (t *Tail) Bytes() []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	return bytes.ToValidUTF8(bytes.Clone(t.kept), nil)
}

func (t *Tail) String() string { return string(t.Bytes()) }

// LastLines are the last lines that say something, at most count, in one line.
func (t *Tail) LastLines(count int) string {
	var said []string
	for line := range strings.Lines(t.String()) {
		if line = strings.TrimSpace(line); line != "" {
			said = append(said, line)
		}
	}
	return strings.Join(said[max(0, len(said)-count):], "; ")
}
