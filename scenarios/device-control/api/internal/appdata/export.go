package appdata

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

const (
	DefaultExportBytes = 1 << 20
	MaxExportBytes     = 4 << 20
)

var (
	// ErrInvalidOffset is returned when an export requests a start offset past
	// the end of the file.
	ErrInvalidOffset = errors.New("invalid app-data export offset")
	// ErrExportChanged is returned when the exported file changes size while a
	// chunk is being read.
	ErrExportChanged = errors.New("app-data file changed during export")
)

// ExportChunk is one resumable bounded chunk of a regular file below an
// application's declared storage roots. Data holds at most the requested chunk
// size; NextOffset is the offset to request next and EOF reports that the chunk
// reached the reported file size. SHA256 is the hex digest of Data only, so a
// caller assembling a stream can hash each chunk or hash the concatenation.
type ExportChunk struct {
	Path       string
	Offset     uint64
	NextOffset uint64
	SizeBytes  uint64
	Data       []byte
	EOF        bool
	SHA256     string
}

// NormalizeExportBounds applies the export chunk defaults and maximum.
func NormalizeExportBounds(maxBytes int) (int, error) {
	if maxBytes == 0 {
		maxBytes = DefaultExportBytes
	}
	if maxBytes < 0 || maxBytes > MaxExportBytes {
		return 0, fmt.Errorf("app-data export chunk limit must be between 0 and %d bytes", MaxExportBytes)
	}
	return maxBytes, nil
}

// ExportChunk reads one bounded chunk from offset of a regular file below the
// application's declared storage roots. The path is resolved inside the root,
// symlinks escaping the root and non-regular files are refused, and a file
// changing size while the chunk is read fails rather than returning torn bytes.
func ExportFileChunk(ctx context.Context, roots []string, relative string, offset uint64, maxBytes int) (ExportChunk, error) {
	relative, err := ValidateRelative(strings.TrimSpace(relative))
	if err != nil {
		return ExportChunk{}, err
	}
	if relative == "" {
		return ExportChunk{}, ErrInvalidPath
	}
	maxBytes, err = NormalizeExportBounds(maxBytes)
	if err != nil {
		return ExportChunk{}, err
	}
	if err := ctx.Err(); err != nil {
		return ExportChunk{}, err
	}
	resolved, err := resolveRegular(roots, relative)
	if err != nil {
		return ExportChunk{}, err
	}
	file, err := os.Open(resolved)
	if err != nil {
		return ExportChunk{}, err
	}
	defer file.Close()
	before, err := file.Stat()
	if err != nil {
		return ExportChunk{}, err
	}
	if !before.Mode().IsRegular() {
		return ExportChunk{}, ErrNotRegular
	}
	size := uint64(before.Size())
	if offset > size {
		return ExportChunk{}, fmt.Errorf("%w: offset %d is past size %d", ErrInvalidOffset, offset, size)
	}
	remaining := size - offset
	want := uint64(maxBytes)
	if remaining < want {
		want = remaining
	}
	data := make([]byte, want)
	if want > 0 {
		if _, err := file.ReadAt(data, int64(offset)); err != nil && !errors.Is(err, io.EOF) {
			return ExportChunk{}, err
		}
	}
	after, err := file.Stat()
	if err != nil {
		return ExportChunk{}, err
	}
	if uint64(after.Size()) != size {
		return ExportChunk{}, ErrExportChanged
	}
	if err := ctx.Err(); err != nil {
		return ExportChunk{}, err
	}
	sum := sha256.Sum256(data)
	next := offset + want
	return ExportChunk{
		Path: resolved, Offset: offset, NextOffset: next, SizeBytes: size,
		Data: data, EOF: next >= size, SHA256: hex.EncodeToString(sum[:]),
	}, nil
}
