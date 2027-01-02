package ai

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestValidatePrintPNGRequiresPlacedSizeAnd300DPI(t *testing.T) {
	data := printPNGFixture(t, 300, 600, 11812)
	width, height, dpi, err := validatePrintPNG(data, 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if width != 300 || height != 600 || dpi < 300 {
		t.Fatalf("got %d × %d at %.2f dpi", width, height, dpi)
	}
	if _, _, _, err := validatePrintPNG(data, 1.01, 2); err == nil {
		t.Fatal("accepted pixels that do not match the placed size")
	}
	if _, _, _, err := validatePrintPNG(printPNGFixture(t, 300, 600, 11811), 1, 2); err == nil {
		t.Fatal("accepted a PNG below 300 dpi")
	}
}

func TestResolvedPrintParamsExposeOperationValues(t *testing.T) {
	got := resolvedPrintParams(map[string]string{"resolved_dpi": "300", "resolved_width_px": "2475", "format": "png"})
	want := map[string]string{"dpi": "300", "width_px": "2475"}
	if len(got) != len(want) {
		t.Fatalf("resolved params = %#v, want %#v", got, want)
	}
	for key, value := range want {
		if got[key] != value {
			t.Fatalf("resolved params[%q] = %q, want %q", key, got[key], value)
		}
	}
}

func printPNGFixture(t *testing.T, width, height int, pixelsPerMeter uint32) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	img.SetNRGBA(0, 0, color.NRGBA{R: 0, A: 255})
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, img); err != nil {
		t.Fatal(err)
	}
	raw := encoded.Bytes()
	var out bytes.Buffer
	out.Write(raw[:33]) // PNG signature and IHDR chunk.
	chunk := make([]byte, 9)
	binary.BigEndian.PutUint32(chunk[0:4], pixelsPerMeter)
	binary.BigEndian.PutUint32(chunk[4:8], pixelsPerMeter)
	chunk[8] = 1
	binary.Write(&out, binary.BigEndian, uint32(len(chunk)))
	out.WriteString("pHYs")
	out.Write(chunk)
	crc := crc32.ChecksumIEEE(append([]byte("pHYs"), chunk...))
	binary.Write(&out, binary.BigEndian, crc)
	out.Write(raw[33:])
	return out.Bytes()
}
