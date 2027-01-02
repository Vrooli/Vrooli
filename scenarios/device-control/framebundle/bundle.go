// Package framebundle is the bounded container a dispatched node returns for
// workspace frame observation: a small ordered batch of encoded frames with
// their geometry and capture time. It is independent of the API and CLI modules
// so both ends share one format without importing each other.
package framebundle

import (
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

const (
	// Version is the only bundle format this build writes or accepts.
	Version = 1
	// MaxFrames bounds one batch. A viewer requests small batches and re-asks.
	MaxFrames = 64
	// MaxFrameBytes bounds one encoded frame.
	MaxFrameBytes = 24 << 20
	// MaxBatchBytes bounds the uncompressed batch: all frames plus headers.
	MaxBatchBytes = 64 << 20
	// MaxPixels bounds width*height so input geometry stays addressable.
	MaxPixels = 24 * 1024 * 1024
	// MaxDimension bounds a single side of a frame.
	MaxDimension = 16384
)

var magic = []byte("VROOLI-FRAMEBUNDLE\n")

// Frame is one bounded encoded display frame.
type Frame struct {
	Width      int       `json:"width"`
	Height     int       `json:"height"`
	MediaType  string    `json:"media_type"`
	CapturedAt time.Time `json:"captured_at"`
	Bytes      []byte    `json:"-"`
}

// Validate reports whether one frame is safe to encode or publish.
func (f Frame) Validate() error {
	if f.Width < 1 || f.Height < 1 || f.Width > MaxDimension || f.Height > MaxDimension || f.Width > MaxPixels/f.Height {
		return fmt.Errorf("frame geometry %dx%d is outside bounds", f.Width, f.Height)
	}
	switch strings.ToLower(strings.TrimSpace(f.MediaType)) {
	case "image/png", "image/jpeg":
	default:
		return fmt.Errorf("frame media type %q is unsupported", f.MediaType)
	}
	if len(f.Bytes) == 0 || len(f.Bytes) > MaxFrameBytes {
		return fmt.Errorf("frame payload is empty or exceeds %d bytes", MaxFrameBytes)
	}
	return nil
}

type frameHeader struct {
	Width      int       `json:"width"`
	Height     int       `json:"height"`
	MediaType  string    `json:"media_type"`
	CapturedAt time.Time `json:"captured_at"`
	Size       int       `json:"size"`
}

// Write encodes an ordered frame batch as a compressed versioned stream.
func Write(w io.Writer, frames []Frame) error {
	if w == nil {
		return errors.New("frame bundle writer is required")
	}
	if len(frames) == 0 || len(frames) > MaxFrames {
		return fmt.Errorf("frame bundle requires 1 to %d frames", MaxFrames)
	}
	total := 0
	for index, frame := range frames {
		if err := frame.Validate(); err != nil {
			return fmt.Errorf("frame %d: %w", index, err)
		}
		total += len(frame.Bytes)
		if total > MaxBatchBytes {
			return fmt.Errorf("frame bundle exceeds %d bytes", MaxBatchBytes)
		}
	}
	gz := gzip.NewWriter(w)
	if _, err := gz.Write(magic); err != nil {
		return err
	}
	if err := binary.Write(gz, binary.BigEndian, uint32(Version)); err != nil {
		return err
	}
	if err := binary.Write(gz, binary.BigEndian, uint32(len(frames))); err != nil {
		return err
	}
	for _, frame := range frames {
		header, err := json.Marshal(frameHeader{
			Width: frame.Width, Height: frame.Height, MediaType: strings.ToLower(strings.TrimSpace(frame.MediaType)),
			CapturedAt: frame.CapturedAt.UTC(), Size: len(frame.Bytes),
		})
		if err != nil {
			return err
		}
		if err := binary.Write(gz, binary.BigEndian, uint32(len(header))); err != nil {
			return err
		}
		if _, err := gz.Write(header); err != nil {
			return err
		}
		if _, err := gz.Write(frame.Bytes); err != nil {
			return err
		}
	}
	return gz.Close()
}

// Read decodes and bounds a compressed frame batch. A truncated, oversized,
// unknown or trailing-payload bundle is refused before it is returned.
func Read(r io.Reader) ([]Frame, error) {
	if r == nil {
		return nil, errors.New("frame bundle reader is required")
	}
	gz, err := gzip.NewReader(r)
	if err != nil {
		return nil, fmt.Errorf("open frame bundle: %w", err)
	}
	defer gz.Close()
	limited := &io.LimitedReader{R: gz, N: MaxBatchBytes + 1}
	read := func(buf []byte) error {
		if _, err := io.ReadFull(limited, buf); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return errors.New("frame bundle is truncated")
			}
			return err
		}
		return nil
	}
	header := make([]byte, len(magic))
	if err := read(header); err != nil {
		return nil, err
	}
	if string(header) != string(magic) {
		return nil, errors.New("frame bundle magic is invalid")
	}
	var version, count uint32
	if err := binary.Read(limited, binary.BigEndian, &version); err != nil {
		return nil, errors.New("frame bundle is truncated")
	}
	if version != Version {
		return nil, fmt.Errorf("frame bundle version %d is unsupported", version)
	}
	if err := binary.Read(limited, binary.BigEndian, &count); err != nil {
		return nil, errors.New("frame bundle is truncated")
	}
	if count == 0 || count > MaxFrames {
		return nil, fmt.Errorf("frame bundle count %d is outside bounds", count)
	}
	frames := make([]Frame, 0, count)
	total := 0
	for index := uint32(0); index < count; index++ {
		var headerSize uint32
		if err := binary.Read(limited, binary.BigEndian, &headerSize); err != nil {
			return nil, errors.New("frame bundle is truncated")
		}
		if headerSize == 0 || headerSize > 4096 {
			return nil, fmt.Errorf("frame header size %d is outside bounds", headerSize)
		}
		raw := make([]byte, headerSize)
		if err := read(raw); err != nil {
			return nil, err
		}
		var meta frameHeader
		if err := json.Unmarshal(raw, &meta); err != nil {
			return nil, fmt.Errorf("frame header is invalid: %w", err)
		}
		if meta.Size < 1 || meta.Size > MaxFrameBytes || total+meta.Size > MaxBatchBytes {
			return nil, fmt.Errorf("frame payload size %d is outside bounds", meta.Size)
		}
		payload := make([]byte, meta.Size)
		if err := read(payload); err != nil {
			return nil, err
		}
		total += meta.Size
		frame := Frame{Width: meta.Width, Height: meta.Height, MediaType: meta.MediaType, CapturedAt: meta.CapturedAt, Bytes: payload}
		if err := frame.Validate(); err != nil {
			return nil, fmt.Errorf("frame %d: %w", index, err)
		}
		frames = append(frames, frame)
	}
	// Refuse an oversized or trailing payload rather than silently truncating it.
	var trailing [1]byte
	if _, err := gz.Read(trailing[:]); err == nil || !errors.Is(err, io.EOF) {
		if limited.N <= 0 {
			return nil, fmt.Errorf("frame bundle exceeds %d bytes", MaxBatchBytes)
		}
		if err == nil {
			return nil, errors.New("frame bundle contains trailing payload")
		}
		return nil, fmt.Errorf("read frame bundle: %w", err)
	}
	return frames, nil
}
