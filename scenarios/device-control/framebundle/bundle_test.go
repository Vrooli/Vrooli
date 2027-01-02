package framebundle

import (
	"bytes"
	"testing"
	"time"
)

func sampleFrame(width, height int, media string, payload []byte) Frame {
	return Frame{Width: width, Height: height, MediaType: media, CapturedAt: time.Unix(1700000000, 123000).UTC(), Bytes: payload}
}

func TestFrameBundleRoundTripAndDeterministicOrder(t *testing.T) {
	frames := []Frame{
		sampleFrame(2, 3, "image/png", []byte("first")),
		sampleFrame(4, 5, "image/jpeg", []byte("second")),
	}
	var first, second bytes.Buffer
	if err := Write(&first, frames); err != nil {
		t.Fatal(err)
	}
	if err := Write(&second, frames); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first.Bytes(), second.Bytes()) {
		t.Fatal("equal frame batches should encode deterministically")
	}
	got, err := Read(bytes.NewReader(first.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Width != 2 || got[0].MediaType != "image/png" || string(got[0].Bytes) != "first" ||
		got[1].Width != 4 || got[1].MediaType != "image/jpeg" || string(got[1].Bytes) != "second" || !got[1].CapturedAt.Equal(frames[1].CapturedAt) {
		t.Fatalf("frames = %+v", got)
	}
}

func TestFrameBundleRejectsInvalidBoundsAndTrailingData(t *testing.T) {
	for name, frames := range map[string][]Frame{
		"empty":         nil,
		"bad geometry":  {sampleFrame(0, 1, "image/png", []byte("x"))},
		"bad media":     {sampleFrame(1, 1, "image/gif", []byte("x"))},
		"empty payload": {sampleFrame(1, 1, "image/png", nil)},
		"too many": func() []Frame {
			out := make([]Frame, 0, MaxFrames+1)
			for i := 0; i < MaxFrames+1; i++ {
				out = append(out, sampleFrame(1, 1, "image/png", []byte("x")))
			}
			return out
		}(),
	} {
		t.Run(name, func(t *testing.T) {
			if err := Write(&bytes.Buffer{}, frames); err == nil {
				t.Fatalf("invalid frame batch %q should be rejected", name)
			}
		})
	}
	var buf bytes.Buffer
	if err := Write(&buf, []Frame{sampleFrame(1, 1, "image/png", []byte("x"))}); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(bytes.NewReader(buf.Bytes()[:buf.Len()/2])); err == nil {
		t.Fatal("truncated bundle must be rejected")
	}
	// A valid compressed stream followed by a second member is trailing data.
	var trailing bytes.Buffer
	trailing.Write(buf.Bytes())
	trailing.Write(buf.Bytes())
	if _, err := Read(bytes.NewReader(trailing.Bytes())); err == nil {
		t.Fatal("trailing compressed member must be rejected")
	}
}
