package stt

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"audio-tools/internal/ai/sttchain"
	sttmocks "audio-tools/internal/ai/sttchain/mocks"
	"audio-tools/internal/audioformat"
	"audio-tools/internal/logx"
	"audio-tools/internal/recordingjobs"
	"audio-tools/internal/recordinguploads"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
	"google.golang.org/protobuf/proto"
)

type recordingReadObserver struct {
	recordinguploads.Source
	sequentialBytes int64
	indexedBytes    int64
	firstDataOffset int64
	indexedChunks   map[int64]bool
}

func (s *recordingReadObserver) Read(p []byte) (int, error) {
	n, err := s.Source.Read(p)
	s.sequentialBytes += int64(n)
	return n, err
}

func (s *recordingReadObserver) ReadAt(p []byte, offset int64) (int, error) {
	n, err := s.Source.ReadAt(p, offset)
	if s.firstDataOffset == 0 && offset > 0 {
		s.firstDataOffset = offset
	}
	if s.indexedChunks == nil {
		s.indexedChunks = make(map[int64]bool)
	}
	if n != 0 {
		for chunk := offset / recordinguploads.ChunkBytes; chunk <= (offset+int64(n)-1)/recordinguploads.ChunkBytes; chunk++ {
			s.indexedChunks[chunk] = true
		}
	}
	s.indexedBytes += int64(n)
	return n, err
}

func TestSealedRecordingResumeReadsOnlyIndexedPCMSuffix(t *testing.T) {
	const secondBytes = audioformat.CanonicalSampleRate * audioformat.CanonicalBytesPerSample
	const committedSeconds = 300
	const totalSeconds = committedSeconds + 31
	const committedSamples = committedSeconds * audioformat.CanonicalSampleRate
	const committedBytes = committedSeconds * secondBytes
	pcm := make([]byte, totalSeconds*secondBytes)
	for pos := 0; pos < len(pcm); pos += audioformat.CanonicalBytesPerSample {
		binary.LittleEndian.PutUint16(pcm[pos:], uint16(1400+pos%17))
	}
	for cut := 60; cut <= committedSeconds; cut += 60 {
		clear(pcm[(cut-1)*secondBytes : (cut+1)*secondBytes])
	}
	wav := audioformat.WAVFromCanonicalPCM(pcm)
	withJunk := append(bytes.Clone(wav[:36]), []byte("JUNK\x04\x00\x00\x00pad!")...)
	withJunk = append(withJunk, wav[36:]...)
	binary.LittleEndian.PutUint32(withJunk[4:8], uint32(len(withJunk)-8))

	for _, tc := range []struct {
		name    string
		format  commonv1.AudioFormat
		media   []byte
		indexed bool
	}{
		{"canonical PCM", commonv1.AudioFormat_AUDIO_FORMAT_PCM_S16LE, pcm, true},
		{"canonical WAV", commonv1.AudioFormat_AUDIO_FORMAT_WAV, wav, true},
		{"noncanonical WAV", commonv1.AudioFormat_AUDIO_FORMAT_WAV, withJunk, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.format == commonv1.AudioFormat_AUDIO_FORMAT_WAV {
				if _, err := exec.LookPath("ffmpeg"); err != nil {
					t.Skip("FFmpeg is required for the normalized fallback control")
				}
			}
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			db, err := database.Open(ctx, database.Config{Driver: database.DriverSQLite, DSN: filepath.Join(t.TempDir(), "recordings.db"), MaxOpenConns: 1})
			require.NoError(t, err)
			t.Cleanup(func() { _ = db.Close() })
			require.NoError(t, database.EnsureSchemas(ctx, db.Primary(), database.SchemaProviderFunc(recordingjobs.Schema),
				database.SchemaProviderFunc(recordinguploads.Schema)))
			key := make([]byte, 32)
			repo, err := recordingjobs.NewSQLite(db, key)
			require.NoError(t, err)
			uploadRepo, err := recordinguploads.NewSQLite(db, key)
			require.NoError(t, err)
			uploads := recordinguploads.New(uploadRepo, schedule.System())

			const owner = "recording-resume-read-fixture"
			digest := sha256.Sum256(tc.media)
			upload, err := uploads.Begin(ctx, owner, uuid.NewString(), int64(len(tc.media)), digest[:])
			require.NoError(t, err)
			for sequence, offset := int32(0), 0; offset < len(tc.media); sequence, offset = sequence+1, offset+recordinguploads.ChunkBytes {
				data := tc.media[offset:min(offset+recordinguploads.ChunkBytes, len(tc.media))]
				hash := sha256.Sum256(data)
				_, err = uploads.Append(ctx, owner, upload.ID, sequence, data, hash[:])
				require.NoError(t, err)
			}
			_, err = uploads.Seal(ctx, owner, upload.ID)
			require.NoError(t, err)
			input := &sttv1.TranscribeRequest{Format: tc.format, SkipSpeakerVerification: true}
			payload, err := proto.Marshal(input)
			require.NoError(t, err)
			_, err = repo.Submit(ctx, recordingjobs.Submission{ID: uuid.NewString(), Owner: owner, RequestKey: uuid.NewString(),
				ModelID: "whisper-small", Checkpointed: true, UploadID: upload.ID, Request: payload}, time.Now())
			require.NoError(t, err)
			work, err := repo.Claim(ctx, time.Now(), time.Minute)
			require.NoError(t, err)

			runtime := recordingjobs.NewRuntime(ctx, repo)
			t.Cleanup(runtime.Close)
			provider := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{})
			labels := []string{"first", "second", "third", "fourth", "fifth"}
			provider.TranscribeFn = func(_ context.Context, req sttchain.Request) (*sttchain.Result, error) {
				call := provider.CallCount()
				switch {
				case call <= len(labels):
					start, end := (call-1)*60*secondBytes, call*60*secondBytes
					require.Equal(t, sha256.Sum256(pcm[start:end]), sha256.Sum256(req.Audio))
					return stagedWords(labels[call-1]), nil
				case call == len(labels)+1:
					return nil, errors.New("interrupted before final window was committed")
				case call == len(labels)+2:
					require.Equal(t, sha256.Sum256(pcm[committedBytes:]), sha256.Sum256(req.Audio))
					return stagedWords("suffix"), nil
				default:
					t.Fatalf("committed window reached the provider again")
					return nil, nil
				}
			}
			chain := sttchain.NewChain(sttchain.Options{EnableLocal: true, BatchModels: map[string]sttchain.Provider{"whisper-small": provider}})
			h := NewConnectHandler(Deps{Chain: chain, RecordingJobs: runtime, RecordingUploads: uploads, Logger: logx.Std{}, Clock: schedule.System()})
			_, failure := h.transcribeStagedRecording(ctx, work, input)
			require.Equal(t, "local_transcription_failed", failure)
			require.NoError(t, repo.Release(ctx, work, time.Now()))
			work, err = repo.Claim(ctx, time.Now(), time.Minute)
			require.NoError(t, err)
			require.EqualValues(t, 2, work.Attempt)
			require.EqualValues(t, committedSamples, work.Checkpoint.Samples)

			var reads recordingReadObserver
			var result []byte
			resumeStarted := time.Now()
			require.NoError(t, uploads.WithJobSource(ctx, owner, upload.ID, work.ID, func(meta recordinguploads.Metadata, source recordinguploads.Source) error {
				reads.Source = source
				result, failure = h.transcribeCheckpointedSource(ctx, work, input, &reads, &reads, meta.TotalBytes)
				return nil
			}))
			resumeElapsed := time.Since(resumeStarted)
			require.Empty(t, failure)
			require.NoError(t, repo.Finish(ctx, work, result, "", time.Now()))
			finished, err := repo.Get(ctx, owner, work.ID)
			require.NoError(t, err)
			require.Equal(t, recordingjobs.Completed, finished.Status)
			require.EqualValues(t, len(pcm)/audioformat.CanonicalBytesPerSample, finished.Checkpoint.Samples)
			var transcript sttv1.TranscribeResponse
			require.NoError(t, proto.Unmarshal(finished.Result, &transcript))
			require.Equal(t, strings.Join(append(labels, "suffix"), "\n"), transcript.GetText())
			require.Equal(t, float64(totalSeconds), transcript.GetDurationSeconds())
			require.Len(t, transcript.GetWordTimestamps(), len(labels)+1)
			last := transcript.GetWordTimestamps()[len(labels)]
			require.Equal(t, float64(committedSeconds+1), last.GetStartSeconds())
			require.Equal(t, float64(committedSeconds+2), last.GetEndSeconds())
			var chunks []int64
			for position := range reads.indexedChunks {
				chunks = append(chunks, position)
			}
			slices.Sort(chunks)
			t.Logf("sealed bytes=%d committed PCM bytes=%d resume sequential=%d indexed=%d first indexed data position=%d indexed storage chunks=%v suffix SHA-256=%x resume elapsed=%s",
				len(tc.media), committedBytes, reads.sequentialBytes, reads.indexedBytes, reads.firstDataOffset, chunks, sha256.Sum256(pcm[committedBytes:]), resumeElapsed)
			if tc.indexed {
				header := len(tc.media) - len(pcm)
				require.Zero(t, reads.sequentialBytes, "committed PCM prefix must not be read")
				require.EqualValues(t, header+committedBytes, reads.firstDataOffset)
				require.EqualValues(t, header+len(pcm)-committedBytes, reads.indexedBytes)
				if header == 0 {
					require.Equal(t, []int64{2}, chunks)
				} else {
					require.Equal(t, []int64{0, 2}, chunks, "the WAV header needs chunk zero, but complete intervening chunks stay untouched")
				}
			} else {
				require.EqualValues(t, len(tc.media), reads.sequentialBytes)
				require.EqualValues(t, len(audioformat.WAVFromCanonicalPCM(nil)), reads.indexedBytes)
				require.Zero(t, reads.firstDataOffset, "noncanonical WAV retains its full-source decode")
			}
		})
	}
}
