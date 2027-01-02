package models

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestEventStreamCursorQueryAndTypedProgress(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("MODEL_FORGE_ROOT", "")
	cmd := `#!/bin/sh
[ "$*" = "jobs watch --id garden --follow --json --from-event 0 --from-progress 0" ] || exit 2
echo '{"job_id":"garden","type":"snapshot","state":"running","at":"2026-04-01T00:00:00Z","job":{"attempt":2,"created_at":"2026-04-01T00:00:00Z","updated_at":"2026-04-01T00:00:10Z","plan":{"steps":[{"id":"train","parameters":{"text":"private text"}},{"id":"export"}]}}}'
echo '{"job_id":"garden","type":"progress","progress_index":0,"state":"running","at":"2026-04-01T00:00:15Z","progress":{"kind":"step","percent":50,"step_id":"train","loss":1.25,"checkpoint":"ckpt-1","elapsed_seconds":15,"estimate_seconds":30,"message":"private text"}}'
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "resource-model-forge"), []byte(cmd), 0700))
	r := httptest.NewRequest("GET", "/?cursor=0.0", nil)
	r.SetPathValue("id", "garden")
	r.Header.Set("Last-Event-ID", "9.9")
	w := httptest.NewRecorder()
	jobEvents()(w, r)
	body := w.Body.String()
	for _, fragment := range []string{
		"id: 0.0", "id: 0.1", `"phase":"step"`, `"step":1`, `"total":2`,
		`"loss":1.25`, `"checkpoint":"ckpt-1"`, `"elapsed_seconds":15`, `"estimate_seconds":30`,
	} {
		require.Contains(t, body, fragment)
	}
	require.NotContains(t, body, "private text")
}

func TestEventStreamHeartbeatAndClose(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("MODEL_FORGE_ROOT", "")
	old := streamBeatInterval
	streamBeatInterval = 10 * time.Millisecond
	t.Cleanup(func() { streamBeatInterval = old })
	cmd := `#!/bin/sh
echo '{"job_id":"garden","type":"snapshot","state":"running","job":{"attempt":1}}'
sleep 0.05
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "resource-model-forge"), []byte(cmd), 0700))
	r := httptest.NewRequest("GET", "/", nil)
	r.SetPathValue("id", "garden")
	w := httptest.NewRecorder()
	jobEvents()(w, r)
	body := w.Body.String()
	require.Contains(t, body, "event: heartbeat")
	require.Contains(t, body, `"type":"heartbeat"`)
	require.Contains(t, body, `"last_heartbeat"`)
}

func TestEventStreamRejectsInvalidCursor(t *testing.T) {
	r := httptest.NewRequest("GET", "/?cursor=bad", nil)
	r.SetPathValue("id", "garden")
	w := httptest.NewRecorder()
	jobEvents()(w, r)
	require.Equal(t, 400, w.Code)
}

func TestStreamLineSanitizesUnsafeFields(t *testing.T) {
	high, low := 2000000.0, -2000000.0
	raw := forgeWatchLine{
		Type: "progress", JobID: "garden", State: "running", At: "not-time",
		Phase: "bad phase", Checkpoint: "../secret", Loss: &high,
		Progress: &forgeWatchProgress{Kind: "bad kind", Percent: 900, StepID: "bad id", Checkpoint: "/private/path", Loss: &low},
	}
	line := raw.line()
	require.Empty(t, line.At)
	require.Empty(t, line.Phase)
	require.Empty(t, line.Checkpoint)
	require.Nil(t, line.Loss)
	require.Equal(t, &streamProgress{Kind: "", Percent: 0, StepID: ""}, line.Progress)
	encoded, err := json.Marshal(line)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "secret")
	require.NotContains(t, string(encoded), "private")
	require.False(t, strings.Contains(string(encoded), "message"))
}
