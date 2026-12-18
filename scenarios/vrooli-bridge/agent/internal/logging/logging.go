// Package logging owns the agent's bounded, agent-written log file for hosts
// whose native service supervisor does not capture stdout/stderr.
package logging

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
)

// DefaultMaxBytes bounds an agent-owned service log so a long-running node
// cannot fill its state directory with startup or reconnect messages.
const DefaultMaxBytes int64 = 1 << 20

// OpenBounded creates path (owner-only) and returns a writer that keeps the
// file at or below maxBytes. When the next write would exceed the bound the
// file is truncated and restarted, preferring recent diagnostics over old
// history. The returned closer is safe to call once.
func OpenBounded(path string, maxBytes int64) (io.WriteCloser, error) {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBytes
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create log directory: %w", err)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open agent log %s: %w", path, err)
	}
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("set agent log permissions: %w", err)
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("inspect agent log: %w", err)
	}
	return &boundedFile{file: file, maxBytes: maxBytes, size: info.Size()}, nil
}

type boundedFile struct {
	file     *os.File
	maxBytes int64
	size     int64
	mu       sync.Mutex
}

// Write implements io.Writer. It always reports the original payload as
// written when the file operation succeeds (matching os.File semantics for
// callers such as log.Logger) while physically bounding the file.
func (b *boundedFile) Write(p []byte) (int, error) {
	original := len(p)
	if original == 0 {
		return 0, nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	payload := p
	if int64(len(payload)) > b.maxBytes {
		payload = payload[int64(len(payload))-b.maxBytes:]
	}
	if b.size > 0 && b.size+int64(len(payload)) > b.maxBytes {
		if err := b.file.Truncate(0); err != nil {
			return 0, fmt.Errorf("truncate bounded log: %w", err)
		}
		if _, err := b.file.Seek(0, io.SeekEnd); err != nil {
			return 0, fmt.Errorf("rewind bounded log: %w", err)
		}
		b.size = 0
	}
	if _, err := b.file.Write(payload); err != nil {
		return 0, err
	}
	b.size += int64(len(payload))
	return original, nil
}

func (b *boundedFile) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.file.Close()
}
