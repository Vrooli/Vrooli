// Package mediabundle is the bounded container a node returns for one pull of
// a persistent workspace live-media session. A frame pull carries the latest
// encoded image (latest-frame semantics); an H.264 pull carries an ordered,
// gap-free run of assembled Annex B pictures so a viewer never receives
// inter-predicted pictures out of order or after a dropped predecessor.
package mediabundle

import (
	"bytes"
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
	// ModeFrames is a JPEG/PNG latest-frame session.
	ModeFrames = "frames"
	// ModeH264 is an Annex B H.264 picture-sequence session.
	ModeH264 = "h264"

	StatusIdle     = "idle"
	StatusFrames   = "frames"
	StatusPictures = "pictures"
	StatusStale    = "stale"

	// MaxFrames bounds an image-mode pull. Latest-frame semantics deliver one,
	// leaving room for a short burst without an unbounded queue.
	MaxFrames = 8
	// MaxPictures bounds one H.264 picture pull. A viewer keeps pulling.
	MaxPictures = 64
	// MaxFrameBytes bounds one encoded image.
	MaxFrameBytes = 24 << 20
	// MaxPictureBytes bounds one assembled H.264 picture.
	MaxPictureBytes = 8 << 20
	// MaxBatchBytes bounds the uncompressed bundle payload.
	MaxBatchBytes = 64 << 20
	// MaxHeaderBytes bounds the JSON header.
	MaxHeaderBytes = 64 << 10
	// MaxStreamRecordBytes bounds one length-prefixed bundle record on a
	// persistent media stream. Compression can only shrink the payload, so a
	// little framing slack above the batch and header bounds is sufficient.
	MaxStreamRecordBytes = MaxBatchBytes + MaxHeaderBytes + (1 << 20)
	// MaxPixels bounds width*height so input geometry stays addressable.
	MaxPixels = 24 * 1024 * 1024
	// MaxDimension bounds one side of a frame or picture.
	MaxDimension = 16384
)

var magic = []byte("VROOLI-MEDIABUNDLE\n")

// Frame is one image from a latest-frame session, tagged with its monotonic
// session sequence so a pull can wait for something newer than what it has.
type Frame struct {
	Seq        uint64    `json:"seq"`
	Width      int       `json:"width"`
	Height     int       `json:"height"`
	MediaType  string    `json:"media_type"`
	CapturedAt time.Time `json:"captured_at"`
	Bytes      []byte    `json:"-"`
}

// Validate reports whether one image frame is safe to encode or publish.
func (f Frame) Validate() error {
	if f.Seq == 0 {
		return errors.New("frame sequence is required")
	}
	if err := validateGeometry(f.Width, f.Height); err != nil {
		return err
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

// Picture is one assembled Annex B H.264 picture with its session sequence.
type Picture struct {
	Seq        uint64    `json:"seq"`
	Keyframe   bool      `json:"keyframe"`
	Width      int       `json:"width"`
	Height     int       `json:"height"`
	CapturedAt time.Time `json:"captured_at"`
	AnnexB     []byte    `json:"-"`
}

// Validate reports whether one H.264 picture is safe to encode or publish.
func (p Picture) Validate() error {
	if p.Seq == 0 {
		return errors.New("picture sequence is required")
	}
	if err := validateGeometry(p.Width, p.Height); err != nil {
		return err
	}
	if len(p.AnnexB) == 0 || len(p.AnnexB) > MaxPictureBytes {
		return fmt.Errorf("picture payload is empty or exceeds %d bytes", MaxPictureBytes)
	}
	return nil
}

func validateGeometry(width, height int) error {
	if width < 1 || height < 1 || width > MaxDimension || height > MaxDimension || width > MaxPixels/height {
		return fmt.Errorf("geometry %dx%d is outside bounds", width, height)
	}
	return nil
}

// Bundle is one pull result. Status idle has no payload; status stale reports
// that the requested H.264 continuation is no longer buffered and the viewer
// must restart from a fresh keyframe.
type Bundle struct {
	SessionID string    `json:"session_id"`
	Mode      string    `json:"mode"`
	Status    string    `json:"status"`
	NextSeq   uint64    `json:"next_seq"`
	Frames    []Frame   `json:"frames,omitempty"`
	Pictures  []Picture `json:"pictures,omitempty"`
}

type frameHeader struct {
	Seq        uint64    `json:"seq"`
	Width      int       `json:"width"`
	Height     int       `json:"height"`
	MediaType  string    `json:"media_type"`
	CapturedAt time.Time `json:"captured_at"`
	Size       int       `json:"size"`
}

type pictureHeader struct {
	Seq        uint64    `json:"seq"`
	Keyframe   bool      `json:"keyframe"`
	Width      int       `json:"width"`
	Height     int       `json:"height"`
	CapturedAt time.Time `json:"captured_at"`
	Size       int       `json:"size"`
}

// Validate reports whether the bundle is internally consistent and bounded.
func (b Bundle) Validate() error {
	if strings.TrimSpace(b.SessionID) == "" || len(b.SessionID) > 128 || strings.ContainsAny(b.SessionID, "\r\n\t ") {
		return errors.New("media bundle session id is invalid")
	}
	if b.Mode != ModeFrames && b.Mode != ModeH264 {
		return fmt.Errorf("media bundle mode %q is unsupported", b.Mode)
	}
	switch b.Status {
	case StatusIdle, StatusStale:
		if len(b.Frames) > 0 || len(b.Pictures) > 0 {
			return fmt.Errorf("%s media bundle must not carry payload", b.Status)
		}
		if b.Status == StatusStale && b.Mode != ModeH264 {
			return errors.New("only an H.264 session can report a stale continuation")
		}
	case StatusFrames:
		if b.Mode != ModeFrames || len(b.Pictures) > 0 {
			return errors.New("frame media bundle has inconsistent mode")
		}
		if len(b.Frames) == 0 || len(b.Frames) > MaxFrames {
			return fmt.Errorf("frame media bundle requires 1 to %d frames", MaxFrames)
		}
		total := 0
		var previous uint64
		for index, frame := range b.Frames {
			if err := frame.Validate(); err != nil {
				return fmt.Errorf("frame %d: %w", index, err)
			}
			if index > 0 && frame.Seq <= previous {
				return errors.New("frame sequences must increase")
			}
			previous = frame.Seq
			total += len(frame.Bytes)
			if total > MaxBatchBytes {
				return fmt.Errorf("media bundle exceeds %d bytes", MaxBatchBytes)
			}
		}
	case StatusPictures:
		if b.Mode != ModeH264 || len(b.Frames) > 0 {
			return errors.New("picture media bundle has inconsistent mode")
		}
		if len(b.Pictures) == 0 || len(b.Pictures) > MaxPictures {
			return fmt.Errorf("picture media bundle requires 1 to %d pictures", MaxPictures)
		}
		total := 0
		var previous uint64
		for index, picture := range b.Pictures {
			if err := picture.Validate(); err != nil {
				return fmt.Errorf("picture %d: %w", index, err)
			}
			if index > 0 && picture.Seq <= previous {
				return errors.New("picture sequences must increase")
			}
			previous = picture.Seq
			total += len(picture.AnnexB)
			if total > MaxBatchBytes {
				return fmt.Errorf("media bundle exceeds %d bytes", MaxBatchBytes)
			}
		}
	default:
		return fmt.Errorf("media bundle status %q is unsupported", b.Status)
	}
	return nil
}

type writtenHeader struct {
	SessionID string          `json:"session_id"`
	Mode      string          `json:"mode"`
	Status    string          `json:"status"`
	NextSeq   uint64          `json:"next_seq"`
	Frames    []frameHeader   `json:"frames,omitempty"`
	Pictures  []pictureHeader `json:"pictures,omitempty"`
}

// Write encodes one validated media bundle as a compressed versioned stream.
func Write(w io.Writer, bundle Bundle) error {
	if w == nil {
		return errors.New("media bundle writer is required")
	}
	if err := bundle.Validate(); err != nil {
		return err
	}
	header := writtenHeader{SessionID: bundle.SessionID, Mode: bundle.Mode, Status: bundle.Status, NextSeq: bundle.NextSeq}
	for _, frame := range bundle.Frames {
		header.Frames = append(header.Frames, frameHeader{Seq: frame.Seq, Width: frame.Width, Height: frame.Height, MediaType: strings.ToLower(strings.TrimSpace(frame.MediaType)), CapturedAt: frame.CapturedAt.UTC(), Size: len(frame.Bytes)})
	}
	for _, picture := range bundle.Pictures {
		header.Pictures = append(header.Pictures, pictureHeader{Seq: picture.Seq, Keyframe: picture.Keyframe, Width: picture.Width, Height: picture.Height, CapturedAt: picture.CapturedAt.UTC(), Size: len(picture.AnnexB)})
	}
	raw, err := json.Marshal(header)
	if err != nil {
		return err
	}
	if len(raw) == 0 || len(raw) > MaxHeaderBytes {
		return fmt.Errorf("media bundle header exceeds %d bytes", MaxHeaderBytes)
	}
	gz := gzip.NewWriter(w)
	if _, err := gz.Write(magic); err != nil {
		return err
	}
	if err := binary.Write(gz, binary.BigEndian, uint32(Version)); err != nil {
		return err
	}
	if err := binary.Write(gz, binary.BigEndian, uint32(len(raw))); err != nil {
		return err
	}
	if _, err := gz.Write(raw); err != nil {
		return err
	}
	for _, frame := range bundle.Frames {
		if _, err := gz.Write(frame.Bytes); err != nil {
			return err
		}
	}
	for _, picture := range bundle.Pictures {
		if _, err := gz.Write(picture.AnnexB); err != nil {
			return err
		}
	}
	return gz.Close()
}

// Read decodes and bounds one media bundle. A truncated, oversized, unknown or
// trailing payload is refused before it is returned.
func Read(r io.Reader) (Bundle, error) {
	if r == nil {
		return Bundle{}, errors.New("media bundle reader is required")
	}
	gz, err := gzip.NewReader(r)
	if err != nil {
		return Bundle{}, fmt.Errorf("open media bundle: %w", err)
	}
	defer gz.Close()
	limited := &io.LimitedReader{R: gz, N: MaxBatchBytes + MaxHeaderBytes + 1}
	read := func(buf []byte) error {
		if _, err := io.ReadFull(limited, buf); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return errors.New("media bundle is truncated")
			}
			return err
		}
		return nil
	}
	seenMagic := make([]byte, len(magic))
	if err := read(seenMagic); err != nil {
		return Bundle{}, err
	}
	if string(seenMagic) != string(magic) {
		return Bundle{}, errors.New("media bundle magic is invalid")
	}
	var version, headerSize uint32
	if err := binary.Read(limited, binary.BigEndian, &version); err != nil {
		return Bundle{}, errors.New("media bundle is truncated")
	}
	if version != Version {
		return Bundle{}, fmt.Errorf("media bundle version %d is unsupported", version)
	}
	if err := binary.Read(limited, binary.BigEndian, &headerSize); err != nil {
		return Bundle{}, errors.New("media bundle is truncated")
	}
	if headerSize == 0 || headerSize > MaxHeaderBytes {
		return Bundle{}, fmt.Errorf("media bundle header size %d is outside bounds", headerSize)
	}
	raw := make([]byte, headerSize)
	if err := read(raw); err != nil {
		return Bundle{}, err
	}
	var header writtenHeader
	if err := json.Unmarshal(raw, &header); err != nil {
		return Bundle{}, fmt.Errorf("media bundle header is invalid: %w", err)
	}
	if len(header.Frames) > MaxFrames || len(header.Pictures) > MaxPictures {
		return Bundle{}, errors.New("media bundle item count is outside bounds")
	}
	bundle := Bundle{SessionID: header.SessionID, Mode: header.Mode, Status: header.Status, NextSeq: header.NextSeq}
	total := 0
	for index, meta := range header.Frames {
		if meta.Size < 1 || meta.Size > MaxFrameBytes || total+meta.Size > MaxBatchBytes {
			return Bundle{}, fmt.Errorf("frame %d payload size %d is outside bounds", index, meta.Size)
		}
		payload := make([]byte, meta.Size)
		if err := read(payload); err != nil {
			return Bundle{}, err
		}
		total += meta.Size
		bundle.Frames = append(bundle.Frames, Frame{Seq: meta.Seq, Width: meta.Width, Height: meta.Height, MediaType: meta.MediaType, CapturedAt: meta.CapturedAt, Bytes: payload})
	}
	for index, meta := range header.Pictures {
		if meta.Size < 1 || meta.Size > MaxPictureBytes || total+meta.Size > MaxBatchBytes {
			return Bundle{}, fmt.Errorf("picture %d payload size %d is outside bounds", index, meta.Size)
		}
		payload := make([]byte, meta.Size)
		if err := read(payload); err != nil {
			return Bundle{}, err
		}
		total += meta.Size
		bundle.Pictures = append(bundle.Pictures, Picture{Seq: meta.Seq, Keyframe: meta.Keyframe, Width: meta.Width, Height: meta.Height, CapturedAt: meta.CapturedAt, AnnexB: payload})
	}
	var trailing [1]byte
	if _, err := gz.Read(trailing[:]); err == nil || !errors.Is(err, io.EOF) {
		if limited.N <= 0 {
			return Bundle{}, fmt.Errorf("media bundle exceeds bounds")
		}
		if err == nil {
			return Bundle{}, errors.New("media bundle contains trailing payload")
		}
		return Bundle{}, fmt.Errorf("read media bundle: %w", err)
	}
	if err := bundle.Validate(); err != nil {
		return Bundle{}, err
	}
	return bundle, nil
}

// WriteRecord writes one bundle as a length-prefixed record for a persistent
// byte stream. The prefix lets a reader find bundle boundaries without parsing
// compressed bytes and keeps each record bounded by MaxStreamRecordBytes.
func WriteRecord(w io.Writer, bundle Bundle) error {
	if w == nil {
		return errors.New("media stream writer is required")
	}
	var payload bytes.Buffer
	if err := Write(&payload, bundle); err != nil {
		return err
	}
	if payload.Len() == 0 || payload.Len() > MaxStreamRecordBytes {
		return fmt.Errorf("media stream record exceeds %d bytes", MaxStreamRecordBytes)
	}
	var header [4]byte
	binary.BigEndian.PutUint32(header[:], uint32(payload.Len())) // #nosec G115 -- bounded by MaxStreamRecordBytes.
	if _, err := w.Write(header[:]); err != nil {
		return err
	}
	_, err := w.Write(payload.Bytes())
	return err
}

// ReadRecord reads exactly one length-prefixed bundle from a persistent media
// stream. A clean EOF at a record boundary is returned as io.EOF; a truncated
// header or body is refused as unexpected EOF.
func ReadRecord(r io.Reader) (Bundle, error) {
	if r == nil {
		return Bundle{}, errors.New("media stream reader is required")
	}
	var header [4]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		if errors.Is(err, io.EOF) {
			return Bundle{}, io.EOF
		}
		return Bundle{}, fmt.Errorf("read media stream record header: %w", err)
	}
	size := binary.BigEndian.Uint32(header[:])
	if size == 0 || size > MaxStreamRecordBytes {
		return Bundle{}, fmt.Errorf("media stream record size %d is outside bounds", size)
	}
	payload := make([]byte, int(size))
	if _, err := io.ReadFull(r, payload); err != nil {
		return Bundle{}, fmt.Errorf("read media stream record body: %w", err)
	}
	bundle, err := Read(bytes.NewReader(payload))
	if err != nil {
		return Bundle{}, fmt.Errorf("decode media stream record: %w", err)
	}
	return bundle, nil
}
