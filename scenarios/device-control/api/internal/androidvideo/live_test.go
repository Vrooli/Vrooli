package androidvideo

import (
	"errors"
	"io"
	"testing"
	"time"
)

var (
	liveSPS = []byte{0, 0, 0, 1, 0x67, 0x42, 0x00, 0x1f}
	livePPS = []byte{0, 0, 0, 1, 0x68, 0xce, 0x3c, 0x80}
	liveIDR = []byte{0, 0, 0, 1, 0x65, 0x88, 0x84, 0x00, 0x21}
	liveP   = []byte{0, 0, 0, 1, 0x41, 0x9a, 0x24, 0x6c}
)

func join(parts ...[]byte) (out []byte) {
	for _, part := range parts {
		out = append(out, part...)
	}
	return
}

// An idle display sends one picture and then nothing. That picture, and the
// last one after any change, is released once the recorder goes quiet.
func TestLiveReaderReleasesThePictureAnIdleDisplayNeverFollows(t *testing.T) {
	source, recorder := io.Pipe()
	reader, release := NewLiveAnnexBReader(source, 1<<20, 40*time.Millisecond)
	defer release()
	defer recorder.Close()
	assembler := NewAccessUnitAssembler(1 << 20)
	read := func() (*AccessUnit, error, time.Duration) {
		started := time.Now()
		unit, err := assembler.ReadPicture(reader)
		return unit, err, time.Since(started)
	}

	go func() { _, _ = recorder.Write(join(liveSPS, livePPS, liveIDR)) }()
	unit, err, waited := read()
	if err != nil || !unit.Keyframe || string(unit.AnnexB) != string(join(liveSPS, livePPS, liveIDR)) {
		t.Fatalf("first picture of an idle display: %v %+v", err, unit)
	}
	if waited < 30*time.Millisecond || waited > time.Second {
		t.Fatalf("released after %s, want about the quiet period", waited)
	}

	// While the display changes, the next picture ends the one before it at
	// once. Only the last waits for the quiet period.
	go func() { _, _ = recorder.Write(join(liveP, liveP)) }()
	if unit, err, waited = read(); err != nil || unit.Keyframe || string(unit.AnnexB) != string(liveP) || waited > 30*time.Millisecond {
		t.Fatalf("picture during a change: %v %+v after %s", err, unit, waited)
	}
	if unit, err, _ = read(); err != nil || string(unit.AnnexB) != string(liveP) {
		t.Fatalf("last picture after a change: %v %+v", err, unit)
	}

	// Trailing zero bytes are padding, or the opening of the next start code.
	go func() {
		_, _ = recorder.Write(join(liveP, []byte{0, 0}))
		time.Sleep(120 * time.Millisecond)
		_, _ = recorder.Write(join([]byte{0, 1, 0x41, 0x9a, 0x30}))
	}()
	if unit, err, _ = read(); err != nil || string(unit.AnnexB) != string(liveP) {
		t.Fatalf("padded picture: %v %+v", err, unit)
	}
	if unit, err, _ = read(); err != nil || string(unit.AnnexB) != string([]byte{0, 0, 0, 1, 0x41, 0x9a, 0x30}) {
		t.Fatalf("picture after a split start code: %v %+v", err, unit)
	}
}

// A stall in the middle of a picture can release it short. The bytes that
// follow are refused, so the stream ends instead of decoding a spliced frame.
func TestLiveReaderRefusesBytesThatContinueAReleasedPicture(t *testing.T) {
	source, recorder := io.Pipe()
	reader, release := NewLiveAnnexBReader(source, 1<<20, 30*time.Millisecond)
	defer release()
	defer recorder.Close()
	assembler := NewAccessUnitAssembler(1 << 20)
	go func() {
		_, _ = recorder.Write(join(liveSPS, livePPS, liveIDR[:6]))
		time.Sleep(120 * time.Millisecond)
		_, _ = recorder.Write(liveIDR[6:])
	}()
	if unit, err := assembler.ReadPicture(reader); err != nil || !unit.Keyframe {
		t.Fatalf("stalled picture: %v %+v", err, unit)
	}
	if _, err := assembler.ReadPicture(reader); !errors.Is(err, ErrInvalidAnnexB) {
		t.Fatalf("continuation was accepted: %v", err)
	}
}

func TestLiveReaderEndsWithItsSource(t *testing.T) {
	source, recorder := io.Pipe()
	reader, release := NewLiveAnnexBReader(source, 1<<20, 20*time.Millisecond)
	defer release()
	go func() {
		_, _ = recorder.Write(join(liveSPS, livePPS))
		time.Sleep(60 * time.Millisecond)
		_ = recorder.CloseWithError(io.ErrClosedPipe)
	}()
	assembler := NewAccessUnitAssembler(1 << 20)
	for range 2 {
		if _, err := assembler.ReadPicture(reader); !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("a closed recorder read as %v", err)
		}
	}
}
