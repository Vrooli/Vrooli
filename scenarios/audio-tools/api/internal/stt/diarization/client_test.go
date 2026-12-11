package diarization

import (
	"context"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNemotronClientStreamsWAVAndReturnsAnonymousTurns(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/v1/audio/diarizations", r.URL.Path)
		mediaType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		require.NoError(t, err)
		require.Equal(t, "multipart/form-data", mediaType)
		reader := multipart.NewReader(r.Body, params["boundary"])
		part, err := reader.NextPart()
		require.NoError(t, err)
		require.Equal(t, "file", part.FormName())
		require.Equal(t, "recording.wav", part.FileName())
		payload, err := io.ReadAll(part)
		require.NoError(t, err)
		require.Equal(t, "RIFF test audio", string(payload))
		_, _ = io.WriteString(w, `{"segments":[{"start":0.2,"end":1.1,"speaker":1},{"start":0.8,"end":1.4,"speaker":2}]}`)
	}))
	defer server.Close()

	client := NewNemotronClient(server.URL)
	turns, err := client.Diarize(context.Background(), strings.NewReader("RIFF test audio"), "recording.wav")
	require.NoError(t, err)
	require.Equal(t, []Turn{{Start: 0.2, End: 1.1, Speaker: 1}, {Start: 0.8, End: 1.4, Speaker: 2}}, turns)
}

func TestNemotronClientRejectsInvalidTurnsAndUnavailableServer(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
		wantError  error
	}{
		{name: "invalid geometry", body: `{"segments":[{"start":1,"end":0.5,"speaker":1}]}`, status: http.StatusOK},
		{name: "invalid speaker", body: `{"segments":[{"start":0,"end":1,"speaker":9}]}`, status: http.StatusOK},
		{name: "multiple JSON values", body: `{"segments":[]} {"segments":[]}`, status: http.StatusOK},
		{name: "missing segments", body: `{}`, status: http.StatusOK},
		{name: "null segments", body: `{"segments":null}`, status: http.StatusOK},
		{name: "missing capability", body: "{}", status: http.StatusNotFound, wantError: ErrUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()
			_, err := NewNemotronClient(server.URL).Diarize(context.Background(), strings.NewReader("audio"), "recording.wav")
			if tc.wantError != nil {
				require.ErrorIs(t, err, tc.wantError)
			} else {
				require.Error(t, err)
			}
		})
	}
}

func TestNemotronClientRejectsOversizedResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"segments":[]}`+strings.Repeat(" ", maxDiarizationResponseBytes))
	}))
	defer server.Close()
	_, err := NewNemotronClient(server.URL).Diarize(context.Background(), strings.NewReader("audio"), "recording.wav")
	require.ErrorContains(t, err, "exceeds 4 MiB")
}

func TestNemotronClientRejectsUnsafeEndpoint(t *testing.T) {
	client := NewNemotronClient("file:///tmp/audio")
	_, err := client.Diarize(context.Background(), strings.NewReader("audio"), "recording.wav")
	require.ErrorIs(t, err, ErrUnavailable)
}
