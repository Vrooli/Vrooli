package pipeline

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"audio-tools/internal/capabilities"
	"audio-tools/testsupport/testutil/mocks"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/vrooli/packages/capacity/activityedge"
)

// Use the production owner checks, including listener and Unix peer binding.
// The fake worker only reads the request and returns a failed or stale result.
func TestManagedWhisperLossAfterAdmission(t *testing.T) {
	// The nested coverage suite can set TMPDIR beyond the Unix socket path limit.
	dir, err := os.MkdirTemp("/tmp", "asr-")
	require.NoError(t, err)
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, activityedge.WhisperInferenceOwnerFile)
	worker, err := net.Listen("tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	defer worker.Close()
	binding, err := cliutil.ObserveProcessBinding(os.Getpid())
	require.NoError(t, err)
	owner := activityedge.WhisperInferenceOwner{
		Owner: binding, Edge: binding, Bridge: binding, Worker: binding, Port: worker.Addr().(*net.TCPAddr).Port,
		Generation: strings.Repeat("a", 64), ModelArtifact: "small-model",
		ModelSHA256: strings.Repeat("b", 64), RuntimeSHA256: strings.Repeat("c", 64),
	}
	for _, tc := range []struct {
		name     string
		want     error
		reason   string
		requests int32
	}{
		{"socket", os.ErrNotExist, "dial", 0},
		{"missing", activityedge.ErrWhisperInferenceIdentity, "managed_identity", 0},
		{"changed", activityedge.ErrWhisperInferenceIdentity, "managed_identity", 1},
		{"busy", activityedge.ErrWhisperRetryLater, "managed_retry_later", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.NoError(t, activityedge.WriteWhisperInferenceOwner(path, owner))
			socket, err := net.Listen("unix", filepath.Join(dir, "activity-edge.control.sock"))
			require.NoError(t, err)
			var requests atomic.Int32
			edge := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				_, _ = io.Copy(io.Discard, r.Body)
				if tc.name == "busy" {
					w.Header().Set("Retry-After", "2")
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				replacement := owner
				replacement.Generation = strings.Repeat("d", 64)
				if err := activityedge.WriteWhisperInferenceOwner(path, replacement); err != nil {
					t.Error(err)
				}
				w.Header().Set(activityedge.WhisperGenerationHeader, owner.Generation)
				w.Header().Set(activityedge.WhisperModelDigestHeader, owner.ModelSHA256)
				w.Header().Set(activityedge.WhisperRuntimeDigestHeader, owner.RuntimeSHA256)
				_, _ = io.WriteString(w, `{"text":"unverified"}`)
			})}
			go func() { _ = edge.Serve(socket) }()
			defer edge.Close()

			log := mocks.NewFakeLogger()
			previous := SetPackageLogger(log)
			defer SetPackageLogger(previous)
			checker := &constrainedWhisper{}
			caps := capabilities.NewRegistry([]capabilities.Def{{ID: "whisper-stt", Name: "Whisper"}}, map[string]capabilities.Checker{"whisper-stt": checker}, time.Hour)
			direct := &flakeyDoer{}
			s := NewWhisperTranscriber(caps, "http://localhost/asr", direct, nil)
			s.SetManagedInferenceClient(activityedge.NewWhisperInferenceClient(dir))
			ens := &fakeEnsurer{}
			s.SetBackendEnsurer(ens, "whisper")
			s.SetAutoEnsure(true)
			require.True(t, s.WhisperAvailable(t.Context()))
			require.NotNil(t, s.LiveWhisperIdentity())
			if tc.name == "socket" {
				require.NoError(t, os.Remove(filepath.Join(dir, "activity-edge.control.sock")))
			}
			if tc.name == "missing" {
				require.NoError(t, os.Remove(path))
			}
			out, err := s.Transcribe(t.Context(), pcmAudio, "pcm_s16le", "en", "secret", true)
			require.ErrorIs(t, err, tc.want)
			require.Empty(t, out)
			require.Equal(t, tc.requests, requests.Load())
			require.Zero(t, direct.calls.Load())
			require.Zero(t, ens.calls)
			require.NotContains(t, err.Error(), "secret")
			require.False(t, containsEntry(log.Entries(), "secret"))
			require.False(t, containsEntry(log.Entries(), "unverified"))

			// Even if the original listener returns, re-prove silent ASR.
			require.NoError(t, activityedge.WriteWhisperInferenceOwner(path, owner))
			require.True(t, s.WhisperAvailable(t.Context()))
			require.Equal(t, 2, checker.calls)
			require.True(t, containsEntry(log.Entries(), fmt.Sprintf("reason=%s body_started=%t", tc.reason, tc.requests > 0)))
		})
	}
}
