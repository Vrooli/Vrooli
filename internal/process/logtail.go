package process

import (
	"bytes"
	"errors"
	"fmt"
	"os"
)

const (
	logTailReadChunkBytes = 32 << 10
	maxLogTailInt         = int64(^uint(0) >> 1)
)

var (
	// ErrLogTailTooLarge means the requested tail could not be returned within
	// the caller's byte window. Callers describe their own recovery guidance.
	ErrLogTailTooLarge = errors.New("requested log tail exceeds snapshot limits")
	// ErrLogTailNotRegular rejects devices, sockets and pipes as log snapshots.
	ErrLogTailNotRegular = errors.New("log snapshot requires a regular file")
)

// ReadLogTail returns the last lines from one regular file. A positive
// maxBytes bounds the backward read window, with one preceding boundary byte
// allowed so a partial first line can be rejected. Callers that expose a hard
// output cap enforce it after their transport normalization. With no byte
// limit, the reader scans backward only until it has enough lines; a short log
// or a long requested tail can require reading the whole file. The returned
// bytes preserve the file's newline and carriage-return bytes.
func ReadLogTail(path string, lines int, maxBytes int64) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, ErrLogTailNotRegular
	}
	file, err := os.OpenFile(path, os.O_RDONLY|logTailOpenFlags, 0)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err = file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, ErrLogTailNotRegular
	}

	size := info.Size()
	var data []byte
	var truncated bool
	if lines <= 0 {
		if maxBytes > 0 && size > maxBytes {
			return nil, ErrLogTailTooLarge
		}
		data, err = readLogRange(file, 0, size)
		if err != nil {
			return nil, err
		}
		return data, nil
	}
	if maxBytes > 0 {
		offset := int64(0)
		if size > maxBytes && size-maxBytes > 1 {
			offset = size - maxBytes - 1
		}
		data, err = readLogRange(file, offset, size-offset)
		if err != nil {
			return nil, err
		}
		truncated = offset > 0
	} else {
		data, truncated, err = readLogSuffix(file, size, lines)
		if err != nil {
			return nil, err
		}
	}
	if truncated {
		boundary := bytes.IndexByte(data, '\n')
		if boundary < 0 {
			return nil, ErrLogTailTooLarge
		}
		data = data[boundary+1:]
	}
	parts := bytes.Split(data, []byte{'\n'})
	if len(parts) > 0 && len(parts[len(parts)-1]) == 0 {
		parts = parts[:len(parts)-1]
	}
	if truncated && len(parts) < lines {
		return nil, ErrLogTailTooLarge
	}
	if len(parts) > lines {
		data = bytes.Join(parts[len(parts)-lines:], []byte{'\n'})
		data = append(data, '\n')
	}
	return data, nil
}

func readLogSuffix(file *os.File, size int64, lines int) ([]byte, bool, error) {
	chunks := make([][]byte, 0, 1)
	start := size
	lineBreaks := 0
	for start > 0 && lineBreaks <= lines {
		chunkStart := start - logTailReadChunkBytes
		if chunkStart < 0 {
			chunkStart = 0
		}
		chunk, err := readLogRange(file, chunkStart, start-chunkStart)
		if err != nil {
			return nil, false, err
		}
		chunks = append(chunks, chunk)
		lineBreaks += bytes.Count(chunk, []byte{'\n'})
		start = chunkStart
	}
	if size-start > maxLogTailInt {
		return nil, false, ErrLogTailTooLarge
	}
	data := make([]byte, 0, int(size-start))
	for index := len(chunks) - 1; index >= 0; index-- {
		data = append(data, chunks[index]...)
	}
	return data, start > 0, nil
}

func readLogRange(file *os.File, offset, size int64) ([]byte, error) {
	if size > maxLogTailInt {
		return nil, ErrLogTailTooLarge
	}
	data := make([]byte, int(size))
	if len(data) == 0 {
		return data, nil
	}
	if _, err := file.ReadAt(data, offset); err != nil {
		return nil, fmt.Errorf("read log snapshot: %w", err)
	}
	return data, nil
}
