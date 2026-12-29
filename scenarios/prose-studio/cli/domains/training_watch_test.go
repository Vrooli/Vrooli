package domains

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func sseLine(data string) string { return "id: 0.0\ndata: " + data + "\n\n" }

func TestWatchStreamReconnectDeduplicatesByCursor(t *testing.T) {
	old := watchRetryDelay
	watchRetryDelay = time.Millisecond
	t.Cleanup(func() { watchRetryDelay = old })
	var buf bytes.Buffer
	calls := 0
	send := func(method, path string, body any, suffix string) ([]byte, error) {
		calls++
		if calls == 1 {
			return []byte(`{"job_id":"job","state":"running"}`), nil
		}
		return []byte(`{"job_id":"job","state":"qualified"}`), nil
	}
	stream := func(_ context.Context, cursor string, out io.Writer) error {
		if cursor == "" {
			_, _ = io.WriteString(out, sseLine(`{"type":"snapshot","job_id":"job","state":"running"}`))
			_, _ = io.WriteString(out, sseLine(`{"type":"progress","job_id":"job","state":"running","progress_index":0,"progress":{"kind":"step","percent":25}}`))
			return errors.New("connection dropped")
		}
		require.Equal(t, "0.1", cursor)
		_, _ = io.WriteString(out, "id: 0.1\ndata: {\"type\":\"snapshot\",\"job_id\":\"job\",\"state\":\"running\"}\n\n")
		_, _ = io.WriteString(out, "id: 0.1\ndata: {\"type\":\"progress\",\"job_id\":\"job\",\"state\":\"running\",\"progress_index\":0,\"progress\":{\"kind\":\"step\",\"percent\":25}}\n\n")
		_, _ = io.WriteString(out, "id: 0.2\ndata: {\"type\":\"event\",\"job_id\":\"job\",\"state\":\"qualified\",\"event_index\":0}\n\n")
		return nil
	}
	o := trainingOptions{op: "training watch", method: "GET", path: "/models/jobs/job", wait: 2 * time.Second, out: &buf}
	err := o.watchWithStream(stream, []byte(`{"job_id":"job","state":"running"}`), send)
	require.NoError(t, err)
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	require.Equal(t, 1, strings.Count(buf.String(), `"percent":25`))
	require.Contains(t, buf.String(), `"type":"disconnected"`)
	require.Equal(t, `{"job_id":"job","state":"qualified"}`, lines[len(lines)-1])
	require.Equal(t, 2, calls)
}

func TestWatchTimeoutAndCancellation(t *testing.T) {
	o := trainingOptions{op: "training watch", method: "GET", path: "/models/jobs/job", wait: 40 * time.Millisecond, out: io.Discard}
	send := func(string, string, any, string) ([]byte, error) {
		return []byte(`{"job_id":"job","state":"running"}`), nil
	}
	blocked := func(ctx context.Context, _ string, _ io.Writer) error {
		<-ctx.Done()
		return ctx.Err()
	}
	err := o.watchWithStream(blocked, []byte(`{"job_id":"job","state":"running"}`), send)
	require.ErrorContains(t, err, "timeout. Continue with prose-studio training watch job")

	cancelled := func(ctx context.Context, _ string, out io.Writer) error {
		_, _ = io.WriteString(out, sseLine(`{"type":"snapshot","job_id":"job","state":"cancelled"}`))
		return nil
	}
	send = func(string, string, any, string) ([]byte, error) {
		return []byte(`{"job_id":"job","state":"cancelled"}`), nil
	}
	err = o.watchWithStream(cancelled, []byte(`{"job_id":"job","state":"running"}`), send)
	require.EqualError(t, err, "job cancelled")
}

func TestWatchFallbackWhenStreamDisconnects(t *testing.T) {
	old := watchRetryDelay
	watchRetryDelay = time.Millisecond
	t.Cleanup(func() { watchRetryDelay = old })
	var buf bytes.Buffer
	calls := 0
	send := func(string, string, any, string) ([]byte, error) {
		calls++
		if calls < 4 {
			return []byte(`{"job_id":"job","state":"running"}`), nil
		}
		return []byte(`{"job_id":"job","state":"qualified"}`), nil
	}
	failing := func(context.Context, string, io.Writer) error {
		return errors.New("stream unavailable")
	}
	o := trainingOptions{op: "training watch", method: "GET", path: "/models/jobs/job", wait: 2 * time.Second, out: &buf}
	err := o.watchWithStream(failing, []byte(`{"job_id":"job","state":"running"}`), send)
	require.NoError(t, err)
	require.Contains(t, buf.String(), `"type":"disconnected"`)
	require.Contains(t, buf.String(), `"state":"qualified"`)
	var final map[string]any
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if strings.Contains(line, `"state":"qualified"`) {
			require.NoError(t, json.Unmarshal([]byte(line), &final))
		}
	}
	require.Equal(t, "qualified", final["state"])
}
