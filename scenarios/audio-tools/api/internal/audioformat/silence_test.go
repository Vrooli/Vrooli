package audioformat

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/require"
)

func TestIsExactWhisperSilenceIntegerSamples(t *testing.T) {
	engine := New(WithFfmpegProbe(func() bool { return false }))
	ctx := context.Background()
	wav := encodeWAV([]byte{0, 0, 0, 0})
	require.True(t, engine.IsExactWhisperSilence(ctx, CodecWAV, wav))
	require.False(t, engine.IsExactWhisperSilence(ctx, CodecWAV, wav[:len(wav)-1]))
	wav[len(wav)-1] = 1
	require.False(t, engine.IsExactWhisperSilence(ctx, CodecWAV, wav))
	require.True(t, engine.IsExactWhisperSilence(ctx, CodecPCMS16LE, []byte{0, 0}))
	require.False(t, engine.IsExactWhisperSilence(ctx, CodecPCMS16LE, []byte{1, 0}))
	require.False(t, engine.IsExactWhisperSilence(ctx, CodecPCMS16LE, []byte{0}))
	require.False(t, engine.IsExactWhisperSilence(ctx, CodecPCMS16LE, nil))

	wav = encodeWAV([]byte{0x80, 0x80})
	binary.LittleEndian.PutUint32(wav[28:32], CanonicalSampleRate)
	binary.LittleEndian.PutUint16(wav[32:34], 1)
	binary.LittleEndian.PutUint16(wav[34:36], 8)
	require.True(t, engine.IsExactWhisperSilence(ctx, CodecWAV, wav))
	wav[len(wav)-1] = 0
	require.False(t, engine.IsExactWhisperSilence(ctx, CodecWAV, wav))
}

func TestIsExactWhisperSilenceNativeContainerProbe(t *testing.T) {
	for _, tc := range []struct {
		name string
		pcm  []byte
		err  error
		want bool
	}{
		{name: "positive and negative zero", pcm: []byte{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 128}, want: true},
		{name: "subnormal nonzero", pcm: []byte{1, 0, 0, 0, 0, 0, 0, 0}},
		{name: "incomplete sample", pcm: make([]byte, 7)},
		{name: "empty decode"},
		{name: "partial decode with error", pcm: make([]byte, 8), err: errors.New("invalid audio")},
		{name: "output exceeds budget", pcm: make([]byte, maxSilenceProbeBytes+8)},
		{name: "stop on first nonzero block", pcm: append([]byte{1}, make([]byte, 2*streamReadChunk-1)...)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var output io.Reader = bytes.NewReader(tc.pcm)
			if tc.err != nil {
				output = io.MultiReader(output, iotest.ErrReader(tc.err))
			}
			runner := &silenceProbeRunner{process: &silenceProbeProcess{output: output}}
			engine := New(WithFfmpegProbe(func() bool { return true }), WithProcessRunner(runner))
			require.Equal(t, tc.want, engine.IsExactWhisperSilence(context.Background(), CodecFLAC, []byte("a FLAC upload")))
			require.Subset(t, runner.args, []string{"-xerror", "-protocol_whitelist", "pipe", "0:a", "pcm_f64le"})
			require.NotContains(t, runner.args, "-ar")
			require.NotContains(t, runner.args, "-ac")
			require.True(t, runner.process.closed)
			if tc.name == "stop on first nonzero block" {
				require.Equal(t, streamReadChunk, runner.process.read)
			}
		})
	}
}

type silenceProbeRunner struct {
	process *silenceProbeProcess
	args    []string
}

func (r *silenceProbeRunner) Start(_ context.Context, _ string, args []string) (Process, error) {
	r.args = args
	return r.process, nil
}

type silenceProbeProcess struct {
	output io.Reader
	read   int
	closed bool
}

func (p *silenceProbeProcess) Read(b []byte) (int, error) {
	n, err := p.output.Read(b)
	p.read += n
	return n, err
}

func (*silenceProbeProcess) Write(b []byte) (int, error) { return len(b), nil }
func (*silenceProbeProcess) CloseInput() error           { return nil }
func (p *silenceProbeProcess) Close() error {
	p.closed = true
	return nil
}
