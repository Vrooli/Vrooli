package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func captureStdout(t *testing.T, run func() error) (string, error) {
	t.Helper()
	old := os.Stdout
	reader, writer, err := os.Pipe()
	require.NoError(t, err)
	os.Stdout = writer
	defer func() { os.Stdout = old }()
	runErr := run()
	require.NoError(t, writer.Close())
	os.Stdout = old
	data, err := io.ReadAll(reader)
	require.NoError(t, err)
	require.NoError(t, reader.Close())
	return string(data), runErr
}

func TestTrainingWatchConsumesLiveStreamWithCursorReconnect(t *testing.T) {
	t.Setenv("PROSE_STUDIO_API_TOKEN", "watch-token")
	t.Setenv("PROSE_STUDIO_API_BASE", "")
	var mu sync.Mutex
	var cursors []string
	statusReads := 0
	var headersOK = true
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/health") {
			fmt.Fprint(w, `{"status":"healthy"}`)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer watch-token" ||
			r.Header.Get("X-Vrooli-Invocation-Scenario") != "prose-studio" ||
			r.Header.Get("X-Vrooli-Invocation-Command") == "" {
			headersOK = false
		}
		switch r.URL.Path {
		case "/api/v1/models/jobs/job":
			statusReads++
			if statusReads < 3 {
				fmt.Fprint(w, `{"job_id":"job","state":"running"}`)
				return
			}
			fmt.Fprint(w, `{"job_id":"job","state":"qualified","artifact":"clean"}`)
		case "/api/v1/models/jobs/job/events":
			cursor := r.URL.Query().Get("cursor")
			cursors = append(cursors, cursor)
			w.Header().Set("Content-Type", "text/event-stream")
			flush := w.(http.Flusher)
			if len(cursors) == 1 {
				if cursor != "" {
					t.Errorf("first watch cursor = %q", cursor)
				}
				fmt.Fprint(w, "id: 0.0\ndata: {\"type\":\"snapshot\",\"job_id\":\"job\",\"state\":\"running\",\"job\":{\"attempt\":1}}\n\n")
				fmt.Fprint(w, "id: 1.0\ndata: {\"type\":\"event\",\"job_id\":\"job\",\"state\":\"running\",\"event_index\":0}\n\n")
				fmt.Fprint(w, "id: 1.1\ndata: {\"type\":\"progress\",\"job_id\":\"job\",\"state\":\"running\",\"progress_index\":0,\"progress\":{\"kind\":\"step\",\"percent\":50,\"step_id\":\"train\",\"message\":\"private text\"}}\n\n")
				flush.Flush()
				return
			}
			if cursor != "1.1" {
				t.Errorf("reconnect cursor = %q", cursor)
			}
			fmt.Fprint(w, "id: 1.1\ndata: {\"type\":\"snapshot\",\"job_id\":\"job\",\"state\":\"running\"}\n\n")
			fmt.Fprint(w, "id: 1.1\ndata: {\"type\":\"progress\",\"job_id\":\"job\",\"state\":\"running\",\"progress_index\":0,\"progress\":{\"kind\":\"step\",\"percent\":50}}\n\n")
			fmt.Fprint(w, "id: 1.2\ndata: {\"type\":\"event\",\"job_id\":\"job\",\"state\":\"qualified\",\"event_index\":1}\n\n")
			flush.Flush()
		default:
			http.Error(w, "unexpected path", 404)
		}
	}))
	defer server.Close()
	output, err := captureStdout(t, func() error {
		app, err := NewApp()
		if err != nil {
			return err
		}
		return app.Run([]string{"--api-base", server.URL, "training", "watch", "job", "--wait", "30s"})
	})
	require.NoError(t, err)
	require.True(t, headersOK)
	require.Equal(t, []string{"", "1.1"}, cursors)
	require.Equal(t, 1, strings.Count(output, `"percent":50`))
	require.Contains(t, output, `"type":"disconnected"`)
	require.Contains(t, output, `"state":"qualified"`)
	require.Contains(t, output, `"artifact":"clean"`)
	require.NotContains(t, output, "private text")
}
