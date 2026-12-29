package models

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestResumeWatch(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("MODEL_FORGE_ROOT", "")
	cmd := `#!/bin/sh
[ "$*" = "jobs watch --id garden --follow --json --from-event 4 --from-progress 6" ] || exit 2
echo '{"job_id":"garden","type":"snapshot","job":{"attempt":2,"plan":"private text"}}'
echo '{"job_id":"garden","type":"event","event_index":4,"event":{"reason":"private text"}}'
echo '{"job_id":"garden","type":"progress","progress_index":6,"progress":{"percent":84,"message":"private text"}}'
exit 1
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "resource-model-forge"), []byte(cmd), 0700))
	r := httptest.NewRequest("GET", "/", nil)
	r.SetPathValue("id", "garden")
	r.Header.Set("Last-Event-ID", "4.6")
	w := httptest.NewRecorder()
	jobEvents()(w, r)
	body := w.Body.String()
	for _, fragment := range []string{"id: 4.6", "id: 5.6", "id: 5.7", `"percent":84`, "event: disconnected"} {
		require.Contains(t, body, fragment)
	}
	require.NotContains(t, body, "private text")
	t.Log(body)
}

func TestPreparedReplay(t *testing.T) {
	db := catalogDB(t)
	root := t.TempDir()
	t.Setenv("MODEL_FORGE_DATA_ROOT", root)
	t.Setenv("PROSE_STUDIO_TRAINING", "on")
	file := filepath.Join(root, "prose-curated-garden", "dataset", "dataset.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(file), 0700))
	require.NoError(t, os.WriteFile(file, []byte("{}"), 0600))
	c := Corpus{CorpusFields: CorpusFields{Name: "Garden"}, ID: "garden", Revision: 1, Manifest: file}
	_, e := db.Exec("INSERT INTO training_snapshots(manifest,corpus) VALUES(?,'garden')", file)
	require.NoError(t, e)
	_, e = db.Exec("INSERT INTO training_corpora VALUES('garden',1,?)", encode(c))
	require.NoError(t, e)
	in := trainingInput{File: file, Base: "apple"}
	result := object{"jobId": "one", "dataset": file, "plan": "plan"}
	require.NoError(t, linkJob(db, result, "replay", checksum(encode(in))))
	for _, code := range []int{201, 409} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(encode(in)))
		r.Header.Set("Idempotency-Key", "replay")
		w := httptest.NewRecorder()
		prepareTraining(nil, db)(w, r)
		require.Equal(t, code, w.Code, w.Body.String())
		if code == 201 {
			require.JSONEq(t, encode(result), w.Body.String())
		}
		in.Base = "pear"
	}
}
