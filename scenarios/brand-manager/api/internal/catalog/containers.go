package catalog

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
)

// A structurally sound legacy encoding is a request for visual verification.
// Only malformed data should cause a release failure.
type iconStatus uint8

const (
	invalidIcon iconStatus = iota
	reviewIcon
	decodedIcon
)

// Bound cumulative work across entries, including repeated references to the
// same compressed image. A standard complete desktop set fits comfortably.
type pixelBudget int64

const containerBudget pixelBudget = 4096 * 4096

func (b *pixelBudget) checkPNG(raw []byte, size image.Point) iconStatus {
	if *b < 0 {
		return reviewIcon
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width != size.X || cfg.Height != size.Y {
		return invalidIcon
	}
	*b -= pixelBudget(size.X * size.Y)
	if *b < 0 {
		return reviewIcon
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil || !hasVisiblePixel(img) {
		return invalidIcon
	}
	return decodedIcon
}

func inspectICO(b []byte) iconStatus {
	if len(b) < 6 || !bytes.HasPrefix(b, []byte{0, 0, 1, 0}) {
		return invalidIcon
	}
	count := int(binary.LittleEndian.Uint16(b[4:]))
	end := 6 + 16*count
	if count == 0 || end > len(b) {
		return invalidIcon
	}
	// Even a tiny PNG has a fixed per-frame decoding cost.
	if count > 256 {
		return reviewIcon
	}
	status, budget := decodedIcon, containerBudget
	for offset := 6; offset < end; offset += 16 {
		entry := b[offset : offset+16]
		size := int64(binary.LittleEndian.Uint32(entry[8:]))
		start := int64(binary.LittleEndian.Uint32(entry[12:]))
		if size < 12 || start < int64(end) || start+size > int64(len(b)) {
			return invalidIcon
		}
		dims := image.Pt(icoEdge(entry[0]), icoEdge(entry[1]))
		status = min(status, budget.checkWindowsFrame(b[start:start+size], dims))
	}
	return status
}

func (b *pixelBudget) checkWindowsFrame(frame []byte, dims image.Point) iconStatus {
	if bytes.HasPrefix(frame, []byte("\x89PNG")) {
		return b.checkPNG(frame, dims)
	}
	return b.inspectBitmap(frame, dims)
}

func icoEdge(n byte) int {
	if n == 0 {
		return 256
	}
	return int(n)
}

// Uncompressed 32-bit Windows icon pixels follow the 40-byte info header.
// Height includes the optional monochrome mask. Older and compressed variants
// have other palette and mask conventions and need a native viewer.
func (b *pixelBudget) inspectBitmap(frame []byte, dims image.Point) iconStatus {
	le := binary.LittleEndian
	header := le.Uint32(frame)
	if header < 12 || int64(header) > int64(len(frame)) {
		return invalidIcon
	}
	if header != 40 {
		return reviewIcon
	}
	w, h := int(le.Uint32(frame[4:])), int(le.Uint32(frame[8:]))
	if w != dims.X || h != dims.Y*2 || le.Uint16(frame[12:]) != 1 {
		return invalidIcon
	}
	if le.Uint16(frame[14:]) != 32 || le.Uint32(frame[16:]) != 0 || le.Uint32(frame[32:]) != 0 {
		return reviewIcon
	}
	return b.inspectBGRA(frame[40:], w*dims.Y)
}

func (b *pixelBudget) inspectBGRA(raw []byte, pixels int) iconStatus {
	if len(raw) < 4*pixels {
		return invalidIcon
	}
	*b -= pixelBudget(pixels)
	if *b < 0 {
		return reviewIcon
	}
	for i := 3; i < 4*pixels; i += 4 {
		if raw[i] != 0 {
			return decodedIcon
		}
	}
	// Some encoders store no alpha and rely entirely on the AND mask.
	return reviewIcon
}

// Modern ICNS image types emitted by Image Tools or Apple icon exporters.
// A container also carries non-image chunks such as the table of contents.
var icnsEdges = map[string]int{
	"icp4": 16, "icp5": 32, "icp6": 64,
	"ic07": 128, "ic08": 256, "ic09": 512, "ic10": 1024,
	"ic11": 32, "ic12": 64, "ic13": 256, "ic14": 512,
}

func hasICNSHeader(b []byte) bool {
	return len(b) >= 16 && bytes.HasPrefix(b, []byte("icns")) && int64(binary.BigEndian.Uint32(b[4:])) == int64(len(b))
}

func inspectICNS(b []byte) iconStatus {
	if !hasICNSHeader(b) {
		return invalidIcon
	}
	status, budget := decodedIcon, containerBudget
	frames := 0
	for b = b[8:]; len(b) > 0; {
		if len(b) < 8 {
			return invalidIcon
		}
		size := int64(binary.BigEndian.Uint32(b[4:]))
		if size < 8 || size > int64(len(b)) {
			return invalidIcon
		}
		key, frame := string(b[:4]), b[8:size]
		b = b[size:]
		switch key {
		case "TOC ", "icnV", "name", "info":
			continue
		}
		frames++
		if frames > 256 {
			return min(status, reviewIcon)
		}
		status = min(status, budget.checkMacFrame(key, frame))
	}
	if frames == 0 {
		return invalidIcon
	}
	return status
}

func (b *pixelBudget) checkMacFrame(key string, frame []byte) iconStatus {
	edge, known := icnsEdges[key]
	if !known {
		return reviewIcon
	}
	// JPEG 2000 codestream and JP2 file signatures.
	if bytes.HasPrefix(frame, []byte{0xff, 0x4f, 0xff, 0x51}) || bytes.HasPrefix(frame, []byte("\x00\x00\x00\x0cjP  \r\n\x87\n")) {
		return reviewIcon
	}
	return b.checkPNG(frame, image.Pt(edge, edge))
}
