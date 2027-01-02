package pipeline

import (
	"io"
	"net"
	"net/http"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
)

type receivedAudio struct {
	requests int
	unread   bool
	failure  error
}

func (d *receivedAudio) Do(req *http.Request) (*http.Response, error) {
	d.requests++
	if d.unread {
		return nil, d.failure
	}
	if _, err := io.Copy(io.Discard, req.Body); err != nil {
		return nil, err
	}
	return nil, d.failure
}

func TestWhisperNeverResendsAmbiguousAudio(t *testing.T) {
	for _, failure := range []error{
		&net.OpError{Op: "read", Net: "unix", Err: syscall.ECONNRESET},
		&net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED},
		&net.OpError{Op: "write", Net: "tcp", Err: syscall.ENETUNREACH},
		syscall.ECONNRESET,
		syscall.ECONNREFUSED,
		io.ErrUnexpectedEOF,
	} {
		t.Run(failure.Error(), func(t *testing.T) {
			doer := &receivedAudio{failure: failure}
			s := newRecoveryService(doer)
			ens := &fakeEnsurer{}
			s.SetBackendEnsurer(ens, "whisper")
			s.SetAutoEnsure(true)

			out, err := s.Transcribe(t.Context(), pcmAudio, "pcm_s16le", "en", "private", true)
			require.Equal(t, 1, doer.requests)
			require.Zero(t, ens.calls)
			require.ErrorIs(t, err, failure)
			require.Empty(t, out)
		})
	}
}

func TestWhisperDialPermissionNeverStartsWorker(t *testing.T) {
	doer := &receivedAudio{unread: true, failure: &net.OpError{Op: "dial", Net: "tcp", Err: syscall.EACCES}}
	s := newRecoveryService(doer)
	ens := &fakeEnsurer{}
	s.SetBackendEnsurer(ens, "whisper")
	s.SetAutoEnsure(true)
	_, err := s.Transcribe(t.Context(), pcmAudio, "pcm_s16le", "en", "private", true)
	require.Zero(t, ens.calls)
	require.Equal(t, 1, doer.requests)
	require.ErrorIs(t, err, syscall.EACCES)
}
