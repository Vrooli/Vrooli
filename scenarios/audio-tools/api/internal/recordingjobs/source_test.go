package recordingjobs

import (
	"bytes"
	"context"
	"testing"

	"audio-tools/internal/audioformat"
	afmocks "audio-tools/testsupport/audioformat/mocks"
	"github.com/stretchr/testify/require"
)

func TestCheckpointSourceRefusesSeekBeforeDecoderAndRejectsEmptyPCM(t *testing.T) {
	process := &afmocks.FakeProcessRunner{}
	engine := audioformat.New(audioformat.WithProcessRunner(process), audioformat.WithFfmpegProbe(func() bool { return true }))
	visit := func(Window) error {
		t.Error("an invalid source reached the checkpoint visitor")
		return nil
	}
	// The File tab can label an M4A upload as WAV. Read the content for the
	// layout decision even when a non-PCM format was supplied.
	tailIndex := []byte("\x00\x00\x00\x10ftypM4A \x00\x00\x02\x00\x00\x00\x00\x08mdat")
	err := DecodeWindows(context.Background(), engine, audioformat.CodecWAV, bytes.NewReader(tailIndex), visit)
	require.ErrorIs(t, err, audioformat.ErrSourceRequiresSeek)
	require.Empty(t, process.Calls)

	err = DecodeWindows(context.Background(), engine, audioformat.CodecPCMS16LE, bytes.NewReader(nil), visit)
	require.ErrorIs(t, err, ErrEmptyRecording)
}
