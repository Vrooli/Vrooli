package pipeline

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"audio-tools/internal/httpc"

	"github.com/stretchr/testify/require"
)

func TestOrdinaryRecordingUsesWorkerDeadlineAndPropagatesCancellation(t *testing.T) {
	arrived := make(chan string, 8)
	canceled := make(chan string, 8)
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		prompt := req.URL.Query().Get("initial_prompt")
		if _, err := io.Copy(io.Discard, req.Body); err != nil {
			return
		}
		if prompt == "cancellation-probe" {
			arrived <- prompt
		}
		select {
		case <-req.Context().Done():
			if prompt == "cancellation-probe" {
				canceled <- prompt
			}
		case <-time.After(200 * time.Millisecond):
			_, _ = fmt.Fprint(w, `{"text":"delayed local transcript"}`)
		}
	}))
	defer remote.Close()
	shared := &http.Client{Timeout: 50 * time.Millisecond}
	svc := NewWhisperTranscriber(nil, remote.URL+"/asr?output=json", shared, nil)
	svc.SetOrdinaryRecordingHTTPClient(httpc.DeadlineBoundDoer())
	// The same pinned Whisper URL serves both purposes. The fixture uses a
	// short shared deadline to avoid making these controls wait two minutes.
	audio := []byte{0, 0, 1, 0}
	transcribe := func(ctx context.Context, language, prompt string) (TranscriptionResult, error) {
		return svc.Transcribe(ctx, audio, "pcm_s16le", language, prompt, false)
	}
	bounded, stop := context.WithTimeout(context.Background(), 2*time.Second)
	defer stop()
	for _, fixture := range []struct {
		ctx      context.Context
		language string
	}{
		{bounded, "interactive"},
		{WithOrdinaryRecording(context.Background()), "missing-deadline"},
	} {
		_, err := transcribe(fixture.ctx, fixture.language, "")
		var backend *STTBackendError
		require.ErrorAs(t, err, &backend)
		require.Equal(t, STTBackendStateDegraded, backend.EffectiveState())
	}
	result, err := transcribe(WithOrdinaryRecording(bounded), "en-US", "")
	require.NoError(t, err)
	require.Equal(t, "delayed local transcript", result.Text)

	// Let a marked request reach the upstream before canceling it. This
	// control catches both detached work and a lost cancellation reason.
	operation, cancel := context.WithCancel(WithOrdinaryRecording(bounded))
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := transcribe(operation, "en-US", "cancellation-probe")
		done <- err
	}()
	select {
	case name := <-arrived:
		require.Equal(t, "cancellation-probe", name)
	case <-bounded.Done():
		t.Fatal("ordinary request never reached the upstream")
	}
	cancel()
	select {
	case err := <-done:
		require.ErrorIs(t, err, context.Canceled)
	case <-bounded.Done():
		t.Fatal("ordinary request did not return after cancellation")
	}
	select {
	case name := <-canceled:
		require.Equal(t, "cancellation-probe", name)
	case <-bounded.Done():
		t.Fatal("upstream did not observe ordinary request cancellation")
	}

	deadline, cancelDeadline := context.WithTimeout(WithOrdinaryRecording(bounded), 75*time.Millisecond)
	defer cancelDeadline()
	_, err = transcribe(deadline, "en-US", "")
	require.ErrorIs(t, err, context.DeadlineExceeded)
}
