package models

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestRetainedComparisonReplay exercises the real comparison route against a
// retained Forge job. It is opt-in and never changes the retained job: the
// database is temporary, and the Forge calls are status, suite digest and gate.
func TestRetainedComparisonReplay(t *testing.T) {
	id := os.Getenv("PROSE_STUDIO_COMPARISON_REPLAY")
	if id == "" {
		t.Skip("set PROSE_STUDIO_COMPARISON_REPLAY to a retained Forge job ID")
	}
	require.Regexp(t, resourceID, id)
	root := strings.TrimSpace(os.Getenv("MODEL_FORGE_ROOT"))
	require.NotEmpty(t, root, "set MODEL_FORGE_ROOT to the retained Forge job root")
	require.True(t, filepath.IsAbs(root), "MODEL_FORGE_ROOT must be absolute")

	dir := filepath.Join(root, "work", "prose-studio", id)
	plan := filepath.Join(dir, "pinned.json")
	rawPlan, err := os.ReadFile(plan)
	require.NoError(t, err)
	var pin struct {
		SHA     string `json:"plan_sha256"`
		Dataset struct {
			Files []struct {
				Path string `json:"path"`
			} `json:"files"`
		} `json:"dataset"`
	}
	require.NoError(t, json.Unmarshal(rawPlan, &pin))
	require.Regexp(t, planDigest, pin.SHA)
	require.NotEmpty(t, pin.Dataset.Files)
	manifest := filepath.Join(filepath.Dir(pin.Dataset.Files[0].Path), "dataset.json")
	_, err = os.Stat(manifest)
	require.NoError(t, err)

	db := catalogDB(t)
	_, err = db.Exec("INSERT INTO training_snapshots(manifest,corpus) VALUES(?,'replay')", manifest)
	require.NoError(t, err)
	_, err = db.Exec("INSERT INTO training_jobs(id,manifest,plan) VALUES(?,?,?)", id, manifest, plan)
	require.NoError(t, err)

	mux := http.NewServeMux()
	Register(mux, db)
	call := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api/v1/models/"+path, strings.NewReader(body))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	type comparisonView struct {
		Cases       []reading              `json:"cases"`
		Eligible    bool                   `json:"eligible"`
		Diagnostics *comparisonDiagnostics `json:"diagnostics"`
	}
	read := func() comparisonView {
		rec := call(http.MethodGet, "jobs/"+id+"/comparison", "")
		require.Equal(t, http.StatusOK, rec.Code, "comparison replay status")
		var out comparisonView
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
		var rawCases struct {
			Cases []map[string]json.RawMessage `json:"cases"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &rawCases))
		require.Len(t, rawCases.Cases, len(out.Cases))
		for _, item := range rawCases.Cases {
			_, present := item["vote"]
			require.False(t, present, "unvoted reading must omit vote")
		}
		return out
	}

	first := read()
	require.NotNil(t, first.Diagnostics, "diagnostics must be present for frozen results")
	require.Equal(t, comparisonDiagnostics{
		Evaluated:     14,
		BothPassed:    0,
		NeitherPassed: 14,
		Split:         0,
		Issues: []comparisonIssueCount{
			{Code: "facts", Count: 7},
			{Code: "consent", Count: 4},
			{Code: "vocabulary", Count: 3},
			{Code: "format", Count: 1},
		},
	}, *first.Diagnostics)
	require.Len(t, first.Cases, first.Diagnostics.Evaluated)
	require.False(t, first.Eligible)
	for _, item := range first.Cases {
		require.NotEmpty(t, item.ID)
		require.Empty(t, item.Vote)
		require.NotEmpty(t, item.A)
		require.NotEmpty(t, item.B)
	}

	var readingRows, voteRows int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM training_readings WHERE job=?", id).Scan(&readingRows))
	require.NoError(t, db.QueryRow("SELECT count(*) FROM training_readings WHERE job=? AND vote<>''", id).Scan(&voteRows))
	require.Equal(t, len(first.Cases), readingRows)
	require.Zero(t, voteRows)

	second := read()
	require.Equal(t, first.Cases, second.Cases, "blind identity must be stable on re-read")
	require.Equal(t, first.Diagnostics, second.Diagnostics)
	require.Equal(t, first.Eligible, second.Eligible)

	promote := call(http.MethodPost, "jobs/"+id+"/promote", encode(object{"confirmation": "I reviewed this voice and authorize private use"}))
	require.Equal(t, http.StatusConflict, promote.Code, "rejected job must not promote")
	var voiceRows int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM training_voices WHERE job=?", id).Scan(&voiceRows))
	require.Zero(t, voiceRows)
	require.NoError(t, db.QueryRow("SELECT count(*) FROM training_readings WHERE job=? AND vote<>''", id).Scan(&voteRows))
	require.Zero(t, voteRows)

	issueCount := func(code string) int {
		for _, issue := range first.Diagnostics.Issues {
			if issue.Code == code {
				return issue.Count
			}
		}
		return 0
	}
	t.Logf("replay counts: cases=%d evaluated=%d both=%d neither=%d split=%d facts=%d consent=%d vocabulary=%d format=%d votes=%d voices=%d",
		len(first.Cases), first.Diagnostics.Evaluated, first.Diagnostics.BothPassed, first.Diagnostics.NeitherPassed, first.Diagnostics.Split,
		issueCount("facts"), issueCount("consent"), issueCount("vocabulary"), issueCount("format"), voteRows, voiceRows)
}
