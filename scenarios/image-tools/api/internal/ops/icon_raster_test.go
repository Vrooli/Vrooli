package ops

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestRasterIconKeepsWholeSourceInEveryRequestedSquare(t *testing.T) {
	src := solid(24, 12, color.RGBA{R: 255, A: 255})
	for _, format := range []string{FormatICO, FormatICNS} {
		res, err := Execute("icon_container", encodePNG(t, src), &Settings{Format: format, Sizes: []int{32, 64}})
		if err != nil {
			t.Fatal(err)
		}
		pos := 8
		for i, size := range []int{32, 64} {
			var data []byte
			if format == FormatICO {
				pos = int(binary.LittleEndian.Uint32(res.Bytes[18+i*16:]))
				data = res.Bytes[pos:]
			} else {
				data = res.Bytes[pos+8:]
				pos += int(binary.BigEndian.Uint32(res.Bytes[pos+4:]))
			}
			img, err := png.Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			if img.Bounds() != image.Rect(0, 0, size, size) {
				t.Errorf("%s size %d produced %v", format, size, img.Bounds())
				continue
			}
			if _, _, _, alpha := img.At(size/2, 0).RGBA(); alpha != 0 {
				t.Errorf("%s stretched raster", format)
			}
			if _, _, _, alpha := img.At(size-1, size/2).RGBA(); alpha == 0 {
				t.Errorf("%s lost right edge", format)
			}
		}
	}
}

func TestIconContainerRejectsUnrepresentableSizes(t *testing.T) {
	for _, p := range []Settings{
		{Format: FormatICO, Sizes: []int{512}},
		{Format: FormatICNS, Sizes: []int{16}},
		{Format: FormatICNS, Sizes: []int{32, 180}},
	} {
		if _, err := Execute("icon_container", encodePNG(t, testImage()), &p); err == nil {
			t.Errorf("accepted %s sizes %v", p.Format, p.Sizes)
		}
	}
}
