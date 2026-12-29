package sttchain

import (
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	voice "audio-tools/internal/stt/pipeline"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/vrooli/packages/capacity/activityedge"
)

func TestManagedWhisperPinsAudioBeforeDispatch(t *testing.T) {
	// The nested coverage suite can set TMPDIR beyond the Unix socket path limit.
	dir, err := os.MkdirTemp("/tmp", "turn-")
	require.NoError(t, err)
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, activityedge.WhisperInferenceOwnerFile)
	binding, err := cliutil.ObserveProcessBinding(os.Getpid())
	require.NoError(t, err)
	owner := activityedge.WhisperInferenceOwner{
		Owner: binding, Edge: binding, Bridge: binding, Worker: binding, Port: 18090,
		Generation: strings.Repeat("a", 64), ModelArtifact: "small-model",
		ModelSHA256: strings.Repeat("b", 64), RuntimeSHA256: strings.Repeat("c", 64),
	}
	socket, err := net.Listen("unix", filepath.Join(dir, "activity-edge.control.sock"))
	require.NoError(t, err)
	var calls, pinned atomic.Int32
	edge := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get(activityedge.WhisperExpectedOwnerHeader) != "" {
			pinned.Add(1)
		}
		current, err := activityedge.ReadWhisperInferenceOwner(path)
		if err != nil {
			t.Error(err)
			return
		}
		w.Header().Set(activityedge.WhisperGenerationHeader, current.Generation)
		w.Header().Set(activityedge.WhisperModelDigestHeader, current.ModelSHA256)
		w.Header().Set(activityedge.WhisperRuntimeDigestHeader, current.RuntimeSHA256)
		if r.PostFormValue("initial_prompt") == "history" {
			_, _ = io.WriteString(w, `{"text":""}`)
		} else {
			_, _ = io.WriteString(w, `{"text":"usable words"}`)
		}
	})}
	go func() { _ = edge.Serve(socket) }()
	defer edge.Close()
	service := voice.NewWhisperTranscriber(nil, "http://localhost/asr", http.DefaultClient, nil)
	service.SetManagedInferenceClient(activityedge.NewWhisperInferenceClient(dir))
	turn := managedWhisperTurn{Provider: NewLocalProvider(service), identity: owner.Identity()}
	base := "vocabulary"
	request := Request{Audio: []byte{1, 0, 2, 0}, Format: "pcm_s16le", InitialPrompt: "history", PromptWithoutHistory: &base}
	other := owner
	other.Generation = strings.Repeat("d", 64)
	require.NoError(t, activityedge.WriteWhisperInferenceOwner(path, other))
	result, err := turn.Transcribe(t.Context(), request)
	require.ErrorIs(t, err, activityedge.ErrWhisperLaunchMismatch)
	require.ErrorIs(t, err, activityedge.ErrWhisperInferenceIdentity)
	require.Nil(t, result)
	require.Zero(t, calls.Load(), "replacement received the previous launch's speech")
	require.NoError(t, activityedge.WriteWhisperInferenceOwner(path, owner))
	result, err = turn.Transcribe(t.Context(), request)
	require.NoError(t, err)
	require.Equal(t, "usable words", result.Text)
	require.EqualValues(t, 2, calls.Load())
	require.EqualValues(t, 2, pinned.Load())
	// Even unpinned unary callers can bind the shorter-prompt pass to
	// the first result. There is one additional pin across the two calls.
	result, err = turn.Provider.Transcribe(t.Context(), request)
	require.NoError(t, err)
	require.Equal(t, "usable words", result.Text)
	require.EqualValues(t, 4, calls.Load())
	require.EqualValues(t, 3, pinned.Load())
}
