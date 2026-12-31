package chatdb

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestDecodeAttributedBodyRoundTrip(t *testing.T) {
	texts := []string{
		"Your verification code is 482913. Do not share it.",
		"short",
		strings.Repeat("x", 300),
		"Unicode ✓ code 482913",
	}
	for _, text := range texts {
		blob := EncodeAttributedBody(text)
		if got := DecodeAttributedBody(blob); got != text {
			t.Fatalf("round trip mismatch:\n got %q\nwant %q", got, text)
		}
	}
}

func TestDecodeAttributedBodyVariableObjectReference(t *testing.T) {
	// macOS writes the string marker as 01 ?? 84 01 2b, where ?? is an object
	// reference index that varies per archive. A real SMS body used 0x95; the
	// decoder matched the marker literally (0x94), so every real body decoded to
	// nothing while the round-trip fixture (which used 0x94) kept passing.
	text := "Your verification code is 482913"
	blob := EncodeAttributedBody(text)
	patched := bytes.Replace(blob, []byte{0x01, 0x94, 0x84, 0x01, 0x2b}, []byte{0x01, 0x95, 0x84, 0x01, 0x2b}, 1)
	if bytes.Equal(patched, blob) {
		t.Fatal("fixture did not contain the literal marker to patch")
	}
	if got := DecodeAttributedBody(patched); got != text {
		t.Fatalf("variable object-reference marker: got %q want %q", got, text)
	}
}

func TestDecodeAttributedBodyHandlesMultiSegment(t *testing.T) {
	first := EncodeAttributedBody("Your code is ")
	second := EncodeAttributedBody("482913")
	merged := append(append([]byte{}, first...), second[len(streamtypedHeader):]...)
	if got := DecodeAttributedBody(merged); !strings.Contains(got, "482913") {
		t.Fatalf("multi-segment decode lost the code: %q", got)
	}
}

func TestDecodeAttributedBodyFallbacks(t *testing.T) {
	if got := DecodeAttributedBody(nil); got != "" {
		t.Fatalf("empty blob: %q", got)
	}
	if got := DecodeAttributedBody([]byte("plain text body")); got != "plain text body" {
		t.Fatalf("raw utf-8 fallback: %q", got)
	}
	if got := DecodeAttributedBody([]byte{0x04, 0x0b, 's', 't', 'r', 'e', 'a', 'm', 't', 'y', 'p', 'e', 'd', 0xff, 0xfe}); got != "" {
		t.Fatalf("garbage typedstream: %q", got)
	}
	// The real trap: a blob whose plain text column is NULL but whose
	// attributedBody carries the body must decode, not return nothing.
	blob := EncodeAttributedBody("Your Google verification code is 482913")
	if !bytes.Contains(blob, []byte("streamtyped")) {
		t.Fatal("fixture is not a typedstream blob")
	}
	if DecodeAttributedBody(blob) == "" {
		t.Fatal("attributedBody-only row decoded to empty text")
	}
}

func TestReadTypedInt(t *testing.T) {
	cases := []struct {
		in    []byte
		value int
		width int
	}{
		{[]byte{0x05}, 5, 1},
		{[]byte{0x81, 0xff}, 255, 2},
		{[]byte{0x82, 0x00, 0x01}, 256, 3},
		{[]byte{}, 0, 0},
		{[]byte{0x90}, 0, 0},
	}
	for _, tc := range cases {
		value, width := readTypedInt(tc.in)
		if value != tc.value || width != tc.width {
			t.Errorf("readTypedInt(%v) = (%d,%d), want (%d,%d)", tc.in, value, width, tc.value, tc.width)
		}
	}
}

func TestCocoaToUnixMS(t *testing.T) {
	want := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC).UnixMilli()
	cocoaSeconds := (want - cocoaEpochOffsetMS) / 1000
	if got := cocoaToUnixMS(cocoaSeconds); got != want {
		t.Fatalf("seconds conversion: got %d want %d", got, want)
	}
	if got := cocoaToUnixMS(cocoaSeconds * 1_000_000_000); got != want {
		t.Fatalf("nanoseconds conversion: got %d want %d", got, want)
	}
	if got := cocoaToUnixMS(0); got != 0 {
		t.Fatalf("zero date should stay zero: %d", got)
	}
}

func TestDiagnoseRequiresDarwin(t *testing.T) {
	// On any non-darwin host the reader reports itself unavailable with a
	// clear reason rather than failing.
	d := Reader{}.Diagnose(t.Context())
	if d.ReaderAvailable {
		t.Skip("running on darwin; the non-darwin path is not exercised here")
	}
	if d.Detail == "" {
		t.Fatal("unavailable reader must explain why")
	}
}
