package androidvideo

import (
	"bytes"
	"errors"
	"io"
	"testing"
)

type oneByteReader struct{ io.Reader }

func (r oneByteReader) Read(p []byte) (int, error) { return r.Reader.Read(p[:1]) }

func TestAnnexBReaderBoundaries(t *testing.T) {
	input := []byte{0, 0, 0, 1, 0x67, 0x42, 0, 0, 3, 1, 0, 0, 1, 0x65, 0x80, 0, 0, 1, 0x41, 0x80}
	r := NewAnnexBReader(oneByteReader{bytes.NewReader(input)}, 32)
	for _, want := range [][]byte{{0x67, 0x42, 0, 0, 3, 1}, {0x65, 0x80}, {0x41, 0x80}} {
		got, err := r.Next()
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("got %x, %v; want %x", got, err, want)
		}
	}
	if _, err := r.Next(); !errors.Is(err, io.EOF) {
		t.Fatalf("end: %v", err)
	}
}

func TestAnnexBReaderRejectsMalformedAndOversized(t *testing.T) {
	for _, input := range [][]byte{
		{4, 0, 0, 1, 0x65}, {0, 0, 1}, {0, 0, 1, 0, 0, 1}, {0, 0, 1, 0x65, 1, 2, 3, 4},
	} {
		r := NewAnnexBReader(bytes.NewReader(input), 4)
		if _, err := r.Next(); !errors.Is(err, ErrInvalidAnnexB) {
			t.Fatalf("input %x: %v", input, err)
		}
	}
}
