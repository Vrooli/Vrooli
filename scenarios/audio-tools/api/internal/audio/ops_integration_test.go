package audio

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

// Real-ffmpeg regression tests for the behaviors the fake Runner cannot
// observe: actual seek/cut semantics, fade placement, filter-graph labels,
// and muxer choice. They skip on hosts without ffmpeg/ffprobe, matching
// TestTranscode_Success.

func requireRealFFmpeg(t *testing.T) {
	t.Helper()
	if !ffmpegOnPath() {
		t.Skip("ffmpeg not available")
	}
	if !hasFfprobe() {
		t.Skip("ffprobe not available")
	}
}

// sineWAV builds a mono 16-bit PCM WAV with a 440 Hz tone.
func sineWAV(t testing.TB, seconds float64, sampleRate int) []byte {
	t.Helper()
	const frequency = 440.0
	samples := int(seconds * float64(sampleRate))
	data := make([]byte, samples*2)
	for i := 0; i < samples; i++ {
		v := int16(12000 * math.Sin(2*math.Pi*frequency*float64(i)/float64(sampleRate)))
		binary.LittleEndian.PutUint16(data[i*2:], uint16(v))
	}

	var buf bytes.Buffer
	write := func(v any) {
		if err := binary.Write(&buf, binary.LittleEndian, v); err != nil {
			t.Fatalf("build wav: %v", err)
		}
	}
	buf.WriteString("RIFF")
	write(uint32(36 + len(data)))
	buf.WriteString("WAVE")
	buf.WriteString("fmt ")
	write(uint32(16))
	write(uint16(1)) // PCM
	write(uint16(1)) // mono
	write(uint32(sampleRate))
	write(uint32(sampleRate * 2)) // byte rate
	write(uint16(2))              // block align
	write(uint16(16))             // bits per sample
	buf.WriteString("data")
	write(uint32(len(data)))
	buf.Write(data)
	return buf.Bytes()
}

// wavSamples extracts the PCM payload from a RIFF/WAVE byte stream.
func wavSamples(t *testing.T, wav []byte) []int16 {
	t.Helper()
	if len(wav) < 12 || string(wav[0:4]) != "RIFF" || string(wav[8:12]) != "WAVE" {
		t.Fatalf("not a RIFF/WAVE payload (len=%d)", len(wav))
	}
	offset := 12
	for offset+8 <= len(wav) {
		id := string(wav[offset : offset+4])
		size := int(binary.LittleEndian.Uint32(wav[offset+4:]))
		body := offset + 8
		if id == "data" {
			end := body + size
			if end > len(wav) {
				end = len(wav)
			}
			raw := wav[body:end]
			out := make([]int16, len(raw)/2)
			for i := range out {
				out[i] = int16(binary.LittleEndian.Uint16(raw[i*2:]))
			}
			return out
		}
		offset = body + size + (size & 1) // chunks are word-aligned
	}
	t.Fatalf("no data chunk in wav")
	return nil
}

func rms16(samples []int16) float64 {
	if len(samples) == 0 {
		return 0
	}
	var sum float64
	for _, s := range samples {
		sum += float64(s) * float64(s)
	}
	return math.Sqrt(sum / float64(len(samples)))
}

func probeDuration(t *testing.T, audio []byte) float64 {
	t.Helper()
	meta, err := Probe(context.Background(), audio)
	if err != nil {
		t.Fatalf("probe duration: %v", err)
	}
	return meta.DurationSeconds
}

// Nonzero pipe cuts must preserve the requested PCM range and finish the WAV.
func TestIntegrationTrimUsesAbsoluteEnd(t *testing.T) {
	requireRealFFmpeg(t)
	src := sineWAV(t, 4, 8000)

	out, err := Trim(context.Background(), src, "wav", 0.31, 1.02, "")
	if err != nil {
		t.Fatalf("Trim: %v", err)
	}
	if binary.LittleEndian.Uint32(out[4:8]) != uint32(len(out)-8) {
		t.Fatal("trimmed WAV has an unfinished RIFF length")
	}
	got := wavSamples(t, out)
	want := wavSamples(t, src)[2480:8160]
	if len(got) != len(want) {
		t.Fatalf("trimmed %d samples, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("trimmed sample %d = %d, want %d", i, got[i], want[i])
		}
	}
}

// TestIntegrationFadeOutFadesTheTail is the regression for the misplaced
// fade-out, which previously silenced everything after the fade window.
func TestIntegrationFadeOutFadesTheTail(t *testing.T) {
	requireRealFFmpeg(t)
	src := sineWAV(t, 2, 8000)

	out, err := Fade(context.Background(), src, "wav", 0, 0.5, "")
	if err != nil {
		t.Fatalf("Fade: %v", err)
	}
	samples := wavSamples(t, out)
	rate := 8000
	head := rms16(samples[:rate/10]) // first 100ms: unfaded start
	if head < 1000 {
		t.Fatalf("head RMS %.1f, expected an unfaded start", head)
	}
	// The middle must still be at full level: the old bug silenced
	// everything after the 0.5s fade window.
	middle := rms16(samples[rate*3/4 : rate*5/4])
	if middle < head*0.8 {
		t.Fatalf("middle RMS %.1f collapsed (head %.1f): fade-out is silencing the body", middle, head)
	}
	// And the final 50ms must be attenuated by the fade.
	tail := rms16(samples[len(samples)-rate/20:])
	if tail > middle/2 {
		t.Fatalf("tail RMS %.1f is not faded out (middle %.1f)", tail, middle)
	}
}

func TestIntegrationFadeOutUsesDecodedEndpoint(t *testing.T) {
	requireRealFFmpeg(t)
	const rate = 16000
	ctx := context.Background()
	wav := sineWAV(t, 1.731, rate)
	mp3Path := filepath.Join(t.TempDir(), "tone.mp3")
	cmd := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-i", "pipe:0", mp3Path)
	cmd.Stdin = bytes.NewReader(wav)
	if log, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("encode fixture MP3: %v: %s", err, log)
	}
	mp3, err := os.ReadFile(mp3Path)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := TranscodeWithInput(ctx, mp3, "mp3", "wav", rate, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		input  []byte
		dry    []byte
		fade   float64
		frames int
	}{
		{"mp3", mp3, decoded, 0.40129, 6421},
		{"wav", wav, wav, 3, len(wavSamples(t, wav)) - 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := Fade(ctx, tc.input, tc.name, 0, tc.fade, "wav")
			if err != nil {
				t.Fatal(err)
			}
			dry, got := wavSamples(t, tc.dry), wavSamples(t, out)
			if len(dry) != len(got) {
				t.Fatalf("decoded frames = %d, faded frames = %d", len(dry), len(got))
			}
			last := len(dry) - 1
			for i, sample := range got {
				gain := min(1.0, float64(last-i)/float64(tc.frames))
				if want := float64(dry[i]) * gain; math.Abs(float64(sample)-want) > 1.1 {
					t.Fatalf("sample %d = %d, want approximately %.2f", i, sample, want)
				}
			}
			if got[last] != 0 {
				t.Fatalf("final sample = %d, want zero", got[last])
			}
		})
	}
}

func TestIntegrationFadeOutRejectsSampleClockReset(t *testing.T) {
	requireRealFFmpeg(t)
	ctx := context.Background()
	var input []byte
	for _, rate := range []int{16000, 48000} {
		aac, err := TranscodeWithInput(ctx, sineWAV(t, 0.25, rate), "wav", "aac", rate, 1, 0)
		if err != nil {
			t.Fatal(err)
		}
		input = append(input, aac...)
	}
	out, err := Fade(ctx, input, "aac", 0, 0.2, "wav")
	if !errors.Is(err, ErrInvalidArgument) || len(out) != 0 {
		t.Fatalf("fade with a midstream sample rate change returned %d bytes and %v", len(out), err)
	}
}

// TestIntegrationMergeConcatAndCrossfade exercises both filter graphs on
// real ffmpeg; the crossfade case asserts the graph's final label is
// actually mapped.
func TestIntegrationMergeConcatAndCrossfade(t *testing.T) {
	requireRealFFmpeg(t)
	a := sineWAV(t, 1, 8000)
	b := sineWAV(t, 1, 8000)

	concat, err := Merge(context.Background(), [][]byte{a, b}, []string{"wav", "wav"}, "wav", 0)
	if err != nil {
		t.Fatalf("concat merge: %v", err)
	}
	if got := probeDuration(t, concat); math.Abs(got-2) > 0.15 {
		t.Fatalf("concat duration = %.3fs, want ~2.0s", got)
	}

	crossfaded, err := Merge(context.Background(), [][]byte{a, b}, []string{"wav", "wav"}, "wav", 0.5)
	if err != nil {
		t.Fatalf("crossfade merge: %v", err)
	}
	if got := probeDuration(t, crossfaded); math.Abs(got-1.5) > 0.2 {
		t.Fatalf("crossfade duration = %.3fs, want ~1.5s", got)
	}
}

// TestIntegrationAACTranscodeProducesADTS is the regression for the
// "-f aac" muxer bug: ffmpeg has no aac muxer, so every AAC output
// request used to fail.
func TestIntegrationAACTranscodeProducesADTS(t *testing.T) {
	requireRealFFmpeg(t)
	src := sineWAV(t, 0.5, 44100)

	out, err := TranscodeOpts(context.Background(), src, "aac", 0, 0, 0)
	if err != nil {
		t.Fatalf("TranscodeOpts(aac): %v", err)
	}
	if len(out) < 2 {
		t.Fatalf("aac output too short: %d bytes", len(out))
	}
	// ADTS sync word: 12 bits set, layer 00.
	if out[0] != 0xFF || out[1]&0xF0 != 0xF0 {
		t.Fatalf("output is not ADTS (first bytes % x)", out[:2])
	}
	// AAC priming/padding makes the measured duration slightly longer
	// than the source; the point of the assertion is that a real stream
	// was produced at roughly the requested length.
	if got := probeDuration(t, out); got < 0.4 || got > 0.8 {
		t.Fatalf("aac duration = %.3fs, want roughly 0.5s", got)
	}
}

// TestIntegrationSplitProducesExpectedChunks verifies chunk count, starts,
// and per-chunk content on real ffmpeg.
func TestIntegrationSplitProducesExpectedChunks(t *testing.T) {
	requireRealFFmpeg(t)
	src := sineWAV(t, 2, 8000)

	chunks, err := Split(context.Background(), src, "wav", 0.75, nil, "wav")
	if err != nil {
		t.Fatalf("Split: %v", err)
	}
	if len(chunks) != 3 {
		t.Fatalf("chunk count = %d, want 3", len(chunks))
	}
	wantStarts := []float64{0, 0.75, 1.5}
	for i, want := range wantStarts {
		if math.Abs(chunks[i].Start-want) > 1e-9 {
			t.Fatalf("chunk %d start = %v, want %v", i, chunks[i].Start, want)
		}
		if len(chunks[i].Audio) == 0 {
			t.Fatalf("chunk %d has no audio", i)
		}
		end := want + chunks[i].Duration
		if i == len(chunks)-1 {
			end = 0
		}
		trimmed, err := Trim(context.Background(), src, "wav", want, end, "wav")
		if err != nil {
			t.Fatalf("reference Trim for chunk %d: %v", i, err)
		}
		gotSamples, wantSamples := wavSamples(t, chunks[i].Audio), wavSamples(t, trimmed)
		if len(gotSamples) != len(wantSamples) {
			t.Fatalf("chunk %d has %d PCM samples, independent trim has %d", i, len(gotSamples), len(wantSamples))
		}
		for sampleIndex := range gotSamples {
			if gotSamples[sampleIndex] != wantSamples[sampleIndex] {
				t.Fatalf("chunk %d PCM sample %d differs: batch=%d trim=%d", i, sampleIndex, gotSamples[sampleIndex], wantSamples[sampleIndex])
			}
		}
	}
	if chunks[0].Duration != 0.75 || chunks[1].Duration != 0.75 {
		t.Fatalf("chunk durations = %v/%v, want 0.75/0.75", chunks[0].Duration, chunks[1].Duration)
	}
	if math.Abs(chunks[2].Duration-0.5) > 1e-6 {
		t.Fatalf("last chunk duration = %v, want 0.5 (input duration - start)", chunks[2].Duration)
	}
	if got := probeDuration(t, chunks[0].Audio); math.Abs(got-0.75) > 1e-6 {
		t.Fatalf("first chunk duration = %.3fs, want ~0.75s", got)
	}
}

func TestIntegrationSplitBatchMatchesTrimForMP3(t *testing.T) {
	requireRealFFmpeg(t)
	pcm := sineWAV(t, 5.5, 8000)
	mp3, err := runFfmpeg(context.Background(), pcm, "-i", "pipe:0", "-f", "mp3", "pipe:1")
	if err != nil {
		t.Fatalf("encode MP3 fixture: %v", err)
	}
	chunks, err := Split(context.Background(), mp3, "mp3", 2, nil, "mp3")
	if err != nil {
		t.Fatalf("batch Split: %v", err)
	}
	if len(chunks) != 3 {
		t.Fatalf("chunk count = %d, want 3", len(chunks))
	}
	for i, chunk := range chunks {
		start := float64(i * 2)
		want, err := Trim(context.Background(), mp3, "mp3", start, start+2, "mp3")
		if err != nil {
			t.Fatalf("reference Trim(%g,%g): %v", start, start+2, err)
		}
		gotDuration := probeDuration(t, chunk.Audio)
		wantDuration := probeDuration(t, want)
		if math.Abs(gotDuration-wantDuration) > 1e-6 {
			t.Fatalf("chunk %d duration = %.6f, independent trim = %.6f", i, gotDuration, wantDuration)
		}
	}
}

func TestIntegrationSplitMarkersShareDecoderAndPreservePCM(t *testing.T) {
	requireRealFFmpeg(t)
	if runtime.GOOS == "windows" {
		t.Skip("the portable Windows route trims one chunk at a time")
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	log := filepath.Join(bin, "invocations")
	shim := "#!/bin/sh\nprintf '%s\\n' ffmpeg >> \"$SPLIT_TEST_INVOCATIONS\"\nexec \"$SPLIT_TEST_FFMPEG\" \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "ffmpeg"), []byte(shim), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SPLIT_TEST_INVOCATIONS", log)
	t.Setenv("SPLIT_TEST_FFMPEG", ffmpeg)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	const rate = 8000
	src := sineWAV(t, 4, rate)
	// Distinct samples make a swapped or repeated window observable.
	const dataOffset = 44
	for i := 0; i < 4*rate; i++ {
		binary.LittleEndian.PutUint16(src[dataOffset+2*i:], uint16(i))
	}
	markers := make([]float64, maxBatchedSplitChunks+1)
	for i := range markers {
		markers[i] = float64(i+1) / 10
	}
	chunks, err := Split(context.Background(), src, "wav", 0, markers, "wav")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := len(chunks), len(markers)+1; got != want {
		t.Fatalf("split returned %d chunks, want %d", got, want)
	}
	invocations, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if got := bytes.Count(invocations, []byte("ffmpeg\n")); got != 2 {
		t.Fatalf("split started %d FFmpeg processes, want two bounded groups", got)
	}

	var joined []int16
	var firstGroupBytes int
	for i, chunk := range chunks {
		wantStart := float64(i) / 10
		wantEnd := math.Min(float64(i+1)/10, 4)
		if i == len(chunks)-1 {
			wantEnd = 4
		}
		if chunk.Start != wantStart || math.Abs(chunk.Duration-(wantEnd-wantStart)) > 1e-9 {
			t.Fatalf("chunk %d spans %.6f + %.6f seconds, want %.6f to %.6f", i, chunk.Start, chunk.Duration, wantStart, wantEnd)
		}
		joined = append(joined, wavSamples(t, chunk.Audio)...)
		if i < maxBatchedSplitChunks {
			firstGroupBytes += len(chunk.Audio)
		}
	}
	if !slices.Equal(joined, wavSamples(t, src)) {
		t.Fatal("ordered outputs must reconstruct the exact source samples")
	}
	ctx := WithOutputLimit(context.Background(), firstGroupBytes+1)
	if partial, err := Split(ctx, src, "wav", 0, markers, "wav"); partial != nil || !errors.Is(err, ErrOutputLimit) {
		t.Fatalf("the next group must share the output allowance, got %d chunks, error %v", len(partial), err)
	}
}

func TestIntegrationSplitFractionalWindowsPartitionSourceSamples(t *testing.T) {
	requireRealFFmpeg(t)
	const rate = 16000
	src := sineWAV(t, 24, rate)
	source := wavSamples(t, src)
	originalRunner := DefaultRunner
	t.Cleanup(func() { DefaultRunner = originalRunner })
	for _, route := range []struct {
		name   string
		runner Runner
	}{{"native", execRunner{}}, {"portable", stdoutOnlyExecRunner{}}} {
		t.Run(route.name, func(t *testing.T) {
			DefaultRunner = route.runner
			for _, plan := range []struct {
				name     string
				interval float64
				cuts     []float64
			}{
				{"explicit", 0, []float64{0.3334, 3.01105, 8.14276, 18.63059}},
				{"uniform", 3.01105, nil},
			} {
				t.Run(plan.name, func(t *testing.T) {
					chunks, err := Split(context.Background(), src, "wav", plan.interval, plan.cuts, "wav")
					if err != nil {
						t.Fatal(err)
					}
					ends := append([]float64(nil), plan.cuts...)
					if plan.interval > 0 {
						for end := plan.interval; end < 24; end += plan.interval {
							ends = append(ends, end)
						}
					}
					ends = append(ends, 24)
					if len(chunks) != len(ends) {
						t.Fatalf("received %d outputs for %d windows", len(chunks), len(ends))
					}
					first := 0
					for i, end := range ends {
						last := int(math.Round(end * rate))
						got := wavSamples(t, chunks[i].Audio)
						if !slices.Equal(got, source[first:last]) {
							t.Fatalf("chunk %d has %d samples, want exact source window [%d,%d)", i, len(got), first, last)
						}
						if chunks[i].Start != float64(first)/rate || chunks[i].Duration != float64(last-first)/rate {
							t.Fatalf("chunk %d time = %g + %g; want frame window [%d,%d)", i, chunks[i].Start, chunks[i].Duration, first, last)
						}
						first = last
					}
				})
			}
		})
	}
}

type stdoutOnlyExecRunner struct{}

func (stdoutOnlyExecRunner) Run(ctx context.Context, name string, stdin []byte, args ...string) ([]byte, error) {
	return (execRunner{}).Run(ctx, name, stdin, args...)
}

// BenchmarkSplitUniformRoutes compares the bounded one-process pipe graph
// with the portable per-chunk trim route on WAV and MP3.
func BenchmarkSplitUniformRoutes(b *testing.B) {
	if !ffmpegOnPath() || !hasFfprobe() {
		b.Skip("ffmpeg/ffprobe not available")
	}
	originalRunner := DefaultRunner
	defer func() { DefaultRunner = originalRunner }()
	DefaultRunner = execRunner{}
	wav := sineWAV(b, 11.5, 8000)
	mp3, err := runFfmpeg(context.Background(), wav, "-i", "pipe:0", "-f", "mp3", "pipe:1")
	if err != nil {
		b.Fatal(err)
	}
	for _, fixture := range []struct {
		name   string
		data   []byte
		format string
	}{{"wav", wav, "wav"}, {"mp3", mp3, "mp3"}} {
		for _, route := range []struct {
			name   string
			runner Runner
		}{{"batch", execRunner{}}, {"per_chunk_trim", stdoutOnlyExecRunner{}}} {
			fixture, route := fixture, route
			b.Run(fixture.name+"/"+route.name, func(b *testing.B) {
				DefaultRunner = route.runner
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if _, err := Split(WithOutputLimit(context.Background(), 1<<20), fixture.data, fixture.format, 2, nil, fixture.format); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

func TestIntegrationTrimBeyondEndFails(t *testing.T) {
	if !ffmpegOnPath() || !HasFfprobe() {
		t.Skip("ffmpeg/ffprobe not available")
	}
	src := sineWAV(t, 1, 8000)
	if _, err := Trim(context.Background(), src, "wav", 5, 0, "wav"); err == nil {
		t.Fatal("trimming past the input duration must fail, not return a header-only clip")
	}
}

func TestIntegrationCrossfadeWithUnpublishedFLACDuration(t *testing.T) {
	requireRealFFmpeg(t)
	ctx := context.Background()
	left := sineWAV(t, 2.4, 16000)
	right := sineWAV(t, 1.2, 16000)
	flac, err := TranscodeWithInput(ctx, right, "wav", "flac", 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	meta, err := Probe(ctx, flac)
	if err != nil || meta.DurationSeconds != 0 {
		t.Fatalf("fixture requires unpublished FLAC duration: metadata=%+v error=%v", meta, err)
	}
	for _, fade := range []float64{1.2, 1.3, 0.000001} {
		_, err := Merge(ctx, [][]byte{left, flac}, []string{"wav", "flac"}, "wav", fade)
		if !errors.Is(err, ErrInvalidArgument) {
			t.Fatalf("crossfade %g accepted or misclassified: %v", fade, err)
		}
	}
	got, err := Merge(ctx, [][]byte{left, flac}, []string{"wav", "flac"}, "wav", .2)
	if err != nil {
		t.Fatal(err)
	}
	if duration := probeDuration(t, got); math.Abs(duration-3.4) > 0.0001 {
		t.Fatalf("crossfade duration = %.6f, want 3.4s", duration)
	}

	short := sineWAV(t, 1.024, 16000)
	shortFLAC, err := TranscodeWithInput(ctx, short, "wav", "flac", 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	got, err = Merge(ctx, [][]byte{shortFLAC, shortFLAC, shortFLAC}, []string{"flac", "flac", "flac"}, "wav", .2)
	if err != nil {
		t.Fatal(err)
	}
	if samples := len(wavSamples(t, got)); samples != 3*16384-2*3200 {
		t.Fatalf("mixed short FLAC retained %d samples, want %d", samples, 3*16384-2*3200)
	}
}
