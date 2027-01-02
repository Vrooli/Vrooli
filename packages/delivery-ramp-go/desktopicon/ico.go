package desktopicon

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"sort"
)

// WindowsICOSizes are the explicit resolutions carried by generated Windows
// icons. Smaller entries are BMP DIBs; 256 is PNG-compressed, following the
// ICO convention understood by Windows shell, Explorer and NSIS.
var WindowsICOSizes = []int{16, 24, 32, 48, 64, 128, 256}

// EncodeICO encodes square images keyed by their exact pixel size into one
// multi-resolution Windows ICO. Sizes below 256 are 32-bit bottom-up BMP DIBs
// with an AND mask; 256 uses an embedded PNG.
func EncodeICO(images map[int]image.Image) ([]byte, error) {
	if len(images) == 0 {
		return nil, fmt.Errorf("encode ICO: no sizes supplied")
	}
	sizes := make([]int, 0, len(images))
	for size, img := range images {
		if img == nil {
			return nil, fmt.Errorf("encode ICO: missing %dx%d image", size, size)
		}
		bounds := img.Bounds()
		if size < 1 || size > 256 || bounds.Dx() != size || bounds.Dy() != size {
			return nil, fmt.Errorf("encode ICO: %dx%d entry has %dx%d pixels", size, size, bounds.Dx(), bounds.Dy())
		}
		sizes = append(sizes, size)
	}
	sort.Ints(sizes)

	type entry struct {
		size int
		data []byte
	}
	entries := make([]entry, 0, len(sizes))
	for _, size := range sizes {
		img := images[size]
		var data []byte
		var err error
		if size == 256 {
			var buf bytes.Buffer
			if err = png.Encode(&buf, img); err != nil {
				return nil, fmt.Errorf("encode ICO %dx%d PNG: %w", size, size, err)
			}
			data = buf.Bytes()
		} else {
			data = encodeDIB(img, size)
		}
		entries = append(entries, entry{size: size, data: data})
	}

	headerSize := 6 + 16*len(entries)
	out := make([]byte, headerSize)
	le := binary.LittleEndian
	le.PutUint16(out[0:], 0) // reserved
	le.PutUint16(out[2:], 1) // type: icon
	le.PutUint16(out[4:], uint16(len(entries)))
	offset := uint32(headerSize)
	for i, item := range entries {
		pos := 6 + i*16
		dimension := byte(item.size)
		if item.size == 256 {
			dimension = 0 // 0 denotes 256 in an ICO directory entry.
		}
		out[pos] = dimension
		out[pos+1] = dimension
		out[pos+2] = 0 // palette colors
		out[pos+3] = 0 // reserved
		le.PutUint16(out[pos+4:], 1)
		le.PutUint16(out[pos+6:], 32)
		le.PutUint32(out[pos+8:], uint32(len(item.data)))
		le.PutUint32(out[pos+12:], offset)
		out = append(out, item.data...)
		offset += uint32(len(item.data))
	}
	return out, nil
}

// encodeDIB renders one 32-bit BI_RGB icon bitmap: bottom-up BGRA pixels
// followed by a 1-bit AND mask whose set bits mark fully transparent pixels.
func encodeDIB(img image.Image, size int) []byte {
	xorStride := size * 4
	andStride := ((size + 31) / 32) * 4
	pixels := make([]byte, xorStride*size+andStride*size)
	bounds := img.Bounds()
	for y := 0; y < size; y++ {
		row := pixels[(size-1-y)*xorStride:]
		mask := pixels[xorStride*size+(size-1-y)*andStride:]
		for x := 0; x < size; x++ {
			c := color.NRGBAModel.Convert(img.At(bounds.Min.X+x, bounds.Min.Y+y)).(color.NRGBA)
			off := x * 4
			row[off] = c.B
			row[off+1] = c.G
			row[off+2] = c.R
			row[off+3] = c.A
			if c.A == 0 {
				mask[x/8] |= 1 << uint(7-x%8)
			}
		}
	}
	header := make([]byte, 40)
	le := binary.LittleEndian
	le.PutUint32(header[0:], 40)
	le.PutUint32(header[4:], uint32(size))
	le.PutUint32(header[8:], uint32(size*2))
	le.PutUint16(header[12:], 1)
	le.PutUint16(header[14:], 32)
	le.PutUint32(header[16:], 0) // BI_RGB, uncompressed
	le.PutUint32(header[20:], uint32(len(pixels)))
	return append(header, pixels...)
}
