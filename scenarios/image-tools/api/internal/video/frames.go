package video

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"
	"strconv"
	"strings"
)

const (
	maxStreamFrames = 9000
	maxFrameBytes   = 16 << 20
)

// VisitFrames streams every decoded frame in display order. A failed decode,
// truncated stream, or clip over the review limit aborts the entire visit.
func (t Tools) VisitFrames(ctx context.Context, input string, visit func([]byte) error) error {
	_, err := t.visitFrames(ctx, input, "", visit)
	return err
}

func (t Tools) visitFrames(ctx context.Context, input, filter string, visit func([]byte) error) (int, error) {
	return t.decodeFrames(ctx, frameStreamArgs(input, filter), visit)
}

func frameStreamArgs(input, filter string) []string {
	args := []string{"-v", "error", "-nostdin", "-xerror", "-max_alloc", "67108864"}
	args = append(args, inputOptions...)
	args = append(args, "-i", input, "-map", "0:v:0", "-fps_mode", "passthrough")
	if filter != "" {
		args = append(args, "-vf", filter)
	}
	return args
}

func (t Tools) decodeFrames(ctx context.Context, args []string, visit func([]byte) error) (int, error) {
	args = append(args, "-c:v", "png", "-compression_level", "1")
	return t.streamFrames(ctx, args, func(stream io.Reader) (int, error) {
		return visitPNGStream(stream, visit)
	})
}

// decodePixelFrames transports uncompressed RGB instead of compressing every
// frame to PNG just to decode it in this process. PPM carries geometry for
// each frame, including when FFmpeg automatically rotates the source.
func (t Tools) decodePixelFrames(ctx context.Context, args []string, visit func(image.Image) error) (int, error) {
	return t.streamPixelFrames(ctx, args, func(next nextPixelFrame) (int, error) {
		return visitFrameStream(next, visit)
	})
}

type nextPixelFrame func() (image.Image, error)

func (t Tools) streamPixelFrames(ctx context.Context, args []string, consume func(nextPixelFrame) (int, error)) (int, error) {
	args = append(args, "-c:v", "ppm", "-pix_fmt", "rgb24")
	return t.streamFrames(ctx, args, func(stream io.Reader) (int, error) {
		reader := bufio.NewReader(stream)
		var packed []byte
		var pixels *image.NRGBA
		return consume(func() (image.Image, error) {
			var err error
			packed, pixels, err = readPixelFrame(reader, packed, pixels)
			return pixels, err
		})
	})
}

func (t Tools) streamFrames(ctx context.Context, args []string, consume func(io.Reader) (int, error)) (int, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	args = append(args, "-threads:v", "1", "-f", "image2pipe", "pipe:1")
	cmd := t.ffmpegCommand(ctx, args...)
	var diagnostic bytes.Buffer
	cmd.Stderr = &limitedBuffer{buffer: &diagnostic, remaining: 4096}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return 0, err
	}
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	count, frameErr := consume(out)
	if frameErr != nil {
		cancel()
	}
	waitErr := cmd.Wait()
	if frameErr != nil {
		return count, frameErr
	}
	if waitErr != nil {
		if ctx.Err() != nil {
			return count, ctx.Err()
		}
		return count, fmt.Errorf("decode clip: %w: %s", waitErr, diagnostic.String())
	}
	if count == 0 {
		return 0, errors.New("clip has no decodable frames")
	}
	return count, nil
}

func visitPNGStream(r io.Reader, visit func([]byte) error) (int, error) {
	return visitFrameStream(func() ([]byte, error) { return readPNG(r) }, visit)
}

func visitFrameStream[T any](read func() (T, error), visit func(T) error) (int, error) {
	for count := 0; ; count++ {
		frame, err := read()
		if errors.Is(err, io.EOF) {
			return count, nil
		}
		if err != nil {
			return count, fmt.Errorf("read clip frame %d: %w", count+1, err)
		}
		if count == maxStreamFrames {
			return count, fmt.Errorf("clip exceeds the %d frame streaming limit", maxStreamFrames)
		}
		if err := visit(frame); err != nil {
			return count, fmt.Errorf("process clip frame %d: %w", count+1, err)
		}
	}
}

// FFmpeg emits complete PNGs consecutively. Walk their length-delimited chunks
// without decoding and re-encoding the pixels in Go.
func readPNG(r io.Reader) ([]byte, error) {
	const signature = "\x89PNG\r\n\x1a\n"
	var header [8]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return nil, err
	}
	if string(header[:]) != signature {
		return nil, errors.New("invalid PNG signature")
	}
	var frame bytes.Buffer
	frame.Write(header[:])
	for {
		if _, err := io.ReadFull(r, header[:]); err != nil {
			return nil, fmt.Errorf("missing PNG chunk: %v", err)
		}
		size := int64(binary.BigEndian.Uint32(header[:4]))
		if int64(frame.Len())+size+12 > maxFrameBytes {
			return nil, errors.New("decoded frame exceeds PNG byte limit")
		}
		frame.Write(header[:])
		if _, err := io.CopyN(&frame, r, size+4); err != nil {
			return nil, fmt.Errorf("incomplete PNG chunk: %v", err)
		}
		if string(header[4:]) == "IEND" {
			if size != 0 {
				return nil, errors.New("invalid PNG terminator")
			}
			return frame.Bytes(), nil
		}
	}
}

// readPixelFrame reads the P6 framing emitted by FFmpeg's ppm encoder.
func readPixelFrame(r *bufio.Reader, packed []byte, pixels *image.NRGBA) ([]byte, *image.NRGBA, error) {
	magic, err := r.ReadSlice('\n')
	if errors.Is(err, io.EOF) && len(magic) == 0 {
		return nil, nil, io.EOF
	}
	if err != nil || string(magic) != "P6\n" {
		return nil, nil, errors.New("invalid PPM frame header")
	}
	dimensions, err := r.ReadSlice('\n')
	w, h, found := strings.Cut(strings.TrimSuffix(string(dimensions), "\n"), " ")
	width, wErr := strconv.Atoi(w)
	height, hErr := strconv.Atoi(h)
	if err != nil || !found || wErr != nil || hErr != nil || !validFrameGeometry(width, height) {
		return nil, nil, errors.New("invalid PPM frame geometry")
	}
	depth, err := r.ReadSlice('\n')
	if err != nil || string(depth) != "255\n" {
		return nil, nil, errors.New("invalid PPM frame depth")
	}
	size := width * height * 3
	if cap(packed) < size {
		packed = make([]byte, size)
	}
	packed = packed[:size]
	if _, err := io.ReadFull(r, packed); err != nil {
		return nil, nil, fmt.Errorf("incomplete PPM frame: %v", err)
	}
	if pixels == nil || pixels.Rect.Dx() != width || pixels.Rect.Dy() != height {
		pixels = image.NewNRGBA(image.Rect(0, 0, width, height))
	}
	for j, k := 0, 0; j < len(packed); j, k = j+3, k+4 {
		dst, src := pixels.Pix[k:k+4], packed[j:j+3]
		dst[0], dst[1], dst[2], dst[3] = src[0], src[1], src[2], 255
	}
	return packed, pixels, nil
}
