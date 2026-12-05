package audioformat

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func testM4A(t testing.TB, codec string) (string, []byte) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is required for the M4A decode canary")
	}
	path := filepath.Join(t.TempDir(), codec+".m4a")
	ffmpegFixture(t, "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000:duration=2.125",
		"-c:a", codec, path)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return path, data
}

func ffmpegFixture(t testing.TB, args ...string) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ffmpeg", append([]string{"-nostdin", "-hide_banner", "-loglevel", "error"}, args...)...)
	result, err := cmd.CombinedOutput()
	require.NoError(t, err, "ffmpeg fixture: %s", result)
	return result
}

func FuzzM4AAdmission(f *testing.F) {
	_, seed := testM4A(f, "aac")
	f.Add(seed, int64(len(seed)))
	f.Add(seed[:len(seed)-1], int64(len(seed)-1))
	f.Add(seed, int64(len(seed)+8))
	f.Add([]byte("\x00\x00\x00\x10ftypM4A \x00\x00\x02\x00"), int64(16))
	f.Fuzz(func(t *testing.T, source []byte, declared int64) {
		if len(source) > 64<<10 {
			t.Skip()
		}
		_, before := inspectPCMDecodeSource(bytes.NewReader(source))
		prepared, err := PreparePCMDecodeSource(bytes.NewReader(source), bytes.NewReader(source), declared)
		if err != nil {
			require.Nil(t, prepared)
			return
		}
		result, err := io.ReadAll(io.LimitReader(prepared, int64(len(source)+1)))
		require.NoError(t, err)
		if before == ErrSourceRequiresSeek {
			require.EqualValues(t, declared, len(result))
			_, err := inspectPCMDecodeSource(bytes.NewReader(result))
			require.NoError(t, err)
		} else {
			require.True(t, bytes.Equal(source, result))
		}
	})
}

func TestBoundedM4ANormalizationProducesPCMIdenticalToNativeFile(t *testing.T) {
	for _, codec := range []string{"aac", "alac"} {
		t.Run(codec, func(t *testing.T) {
			path, standard := testM4A(t, codec)
			nativePCM := ffmpegFixture(t, "-i", path, "-f", "s16le", "-ar", "16000", "-ac", "1", "pipe:1")
			var top []string
			require.NoError(t, scanMOVBoxes(bytes.NewReader(standard), int64(len(standard)), func(box movBox) error {
				top = append(top, box.kind)
				return nil
			}))
			require.Equal(t, []string{"ftyp", "free", "mdat", "moov"}, top)
			_, err := PreparePCMDecodeSource(bytes.NewReader(standard), nil, 0)
			require.ErrorIs(t, err, ErrSourceRequiresSeek)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			got, err := New().NormalizeBounded(ctx, CodecAAC, standard, 1<<20)
			require.NoError(t, err)
			require.NotEmpty(t, got)
			require.Equal(t, len(nativePCM), len(got))
			want := sha256.Sum256(nativePCM)
			require.Equal(t, want, sha256.Sum256(got))
			t.Logf("canonical samples=%d sha256=%x", len(got)/2, want)
		})
	}
}

func TestRelocationRejectsMalformedOrUnsupportedNativeMetadata(t *testing.T) {
	path, native := testM4A(t, "aac")
	rename := func(data []byte, kind, replacement string) {
		offset := bytes.LastIndex(data, []byte(kind))
		require.GreaterOrEqual(t, offset, 4, kind)
		copy(data[offset:offset+4], replacement)
	}
	tests := map[string]struct {
		mutate func([]byte) []byte
		want   error
	}{
		"external reference": {func(data []byte) []byte {
			offset := bytes.LastIndex(data, []byte("url "))
			require.Greater(t, offset, 0)
			data[offset+7] = 0
			return data
		}, ErrSourceRequiresSeek},
		"invalid sample reference": {func(data []byte) []byte {
			offset := bytes.LastIndex(data, []byte("mp4a"))
			require.Greater(t, offset, 0)
			data[offset+11] = 2
			return data
		}, ErrSourceRequiresSeek},
		"hidden track in user metadata": {func(data []byte) []byte {
			rename(data, "ilst", "trak")
			return data
		}, ErrSourceRequiresSeek},
		"encrypted track": {func(data []byte) []byte {
			rename(data, "mp4a", "enca")
			return data
		}, ErrSourceRequiresSeek},
		"unsupported track handler": {func(data []byte) []byte {
			rename(data, "soun", "vide")
			return data
		}, ErrSourceRequiresSeek},
		"offset inside metadata": {func(data []byte) []byte {
			offset := bytes.LastIndex(data, []byte("stco"))
			require.Greater(t, offset, 0)
			binary.BigEndian.PutUint32(data[offset+12:], uint32(len(data)-1))
			return data
		}, errInvalidMediaLayout},
		"sample overflows media payload": {func(data []byte) []byte {
			offset := bytes.LastIndex(data, []byte("stsz"))
			require.Greater(t, offset, 0)
			binary.BigEndian.PutUint32(data[offset+16:], uint32(len(data)))
			return data
		}, errInvalidMediaLayout},
		"truncated tail index": {func(data []byte) []byte {
			return data[:len(data)-1]
		}, errInvalidMediaLayout},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			data := tt.mutate(bytes.Clone(native))
			output, err := PreparePCMDecodeSource(bytes.NewReader(data), bytes.NewReader(data), int64(len(data)))
			require.ErrorIs(t, err, tt.want)
			require.Nil(t, output)
		})
	}
	t.Run("two actual audio tracks", func(t *testing.T) {
		multiple := filepath.Join(t.TempDir(), "multiple.m4a")
		ffmpegFixture(t, "-i", path, "-map", "0:a", "-map", "0:a", "-c", "copy", multiple)
		data, err := os.ReadFile(multiple)
		require.NoError(t, err)
		output, err := PreparePCMDecodeSource(bytes.NewReader(data), bytes.NewReader(data), int64(len(data)))
		require.ErrorIs(t, err, ErrSourceRequiresSeek)
		require.Nil(t, output)
	})
}

func TestM4APreparePreservesOrdinaryStreamingSources(t *testing.T) {
	path, _ := testM4A(t, "aac")
	faststartPath := filepath.Join(t.TempDir(), "faststart.m4a")
	ffmpegFixture(t, "-i", path, "-c", "copy", "-movflags", "+faststart", faststartPath)
	faststart, err := os.ReadFile(faststartPath)
	require.NoError(t, err)
	for _, source := range [][]byte{faststart, []byte("RIFFabcdefghijklWAVE"), []byte{1, 0, 2, 0}} {
		prepared, err := PreparePCMDecodeSource(bytes.NewReader(source), nil, 0)
		require.NoError(t, err)
		data, err := io.ReadAll(prepared)
		require.NoError(t, err)
		require.Equal(t, source, data)
	}
}

func TestRewriteAudioChunkTablesChecks64BitOffsetsAndOverlap(t *testing.T) {
	wordTable := func(values ...uint32) []byte {
		data := make([]byte, len(values)*4)
		for i, v := range values {
			binary.BigEndian.PutUint32(data[i*4:], v)
		}
		return data
	}
	offsets := make([]byte, 24)
	binary.BigEndian.PutUint32(offsets[4:8], 2)
	media := movBox{start: 100, end: 129, header: 8}
	table := map[string][]byte{
		"co64": offsets,
		"stts": wordTable(0, 1, 3, 1024),
		"stsc": wordTable(0, 2, 1, 2, 1, 2, 1, 1),
		"stsz": wordTable(0, 0, 3, 5, 7, 9),
	}
	binary.BigEndian.PutUint64(offsets[8:16], 108)
	binary.BigEndian.PutUint64(offsets[16:], 120)
	require.NoError(t, rewriteChunkOffsets(table, media, 400))
	require.EqualValues(t, 508, binary.BigEndian.Uint64(offsets[8:16]))
	require.EqualValues(t, 520, binary.BigEndian.Uint64(offsets[16:]))
	binary.BigEndian.PutUint64(offsets[8:16], 108)
	binary.BigEndian.PutUint64(offsets[16:], 119)
	require.ErrorIs(t, rewriteChunkOffsets(table, media, 400), errInvalidMediaLayout)
	binary.BigEndian.PutUint64(offsets[8:16], 108)
	binary.BigEndian.PutUint64(offsets[16:], 121)
	media.end++
	require.ErrorIs(t, rewriteChunkOffsets(table, media, 400), errInvalidMediaLayout)
	binary.BigEndian.PutUint64(offsets[8:16], 108)
	binary.BigEndian.PutUint64(offsets[16:], 120)
	require.ErrorIs(t, rewriteChunkOffsets(table, media, 400), errInvalidMediaLayout)
}

func FuzzM4AChunkTables(f *testing.F) {
	offsets := []byte{0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0, 108}
	mapping := []byte{0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0, 1, 0, 0, 0, 1, 0, 0, 0, 1}
	sizes := []byte{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0, 16}
	timing := []byte{0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0, 1, 0, 0, 4, 0}
	f.Add(offsets, mapping, sizes, timing, false)
	f.Add(offsets[:10], mapping, sizes, timing, true)
	f.Fuzz(func(t *testing.T, offsets, mapping, sizes, timing []byte, wide bool) {
		if len(offsets)+len(mapping)+len(sizes)+len(timing) > 1024 {
			t.Skip()
		}
		kind, width := "stco", 4
		if wide {
			kind, width = "co64", 8
		}
		relocated := bytes.Clone(offsets)
		table := map[string][]byte{kind: relocated, "stsc": mapping, "stsz": sizes, "stts": timing}
		if rewriteChunkOffsets(table, movBox{start: 100, end: 124, header: 8}, 400) != nil {
			return
		}
		require.Equal(t, offsets[:8], relocated[:8])
		for position := 8; position < len(offsets); position += width {
			if wide {
				require.Equal(t, binary.BigEndian.Uint64(offsets[position:])+400, binary.BigEndian.Uint64(relocated[position:]))
			} else {
				require.Equal(t, binary.BigEndian.Uint32(offsets[position:])+400, binary.BigEndian.Uint32(relocated[position:]))
			}
		}
	})
}
