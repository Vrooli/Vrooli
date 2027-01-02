package portability

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliapp"
)

func TestRestoreStatusAndApplyUseOwnedJobAndPreview(t *testing.T) {
	const id = "fae978b9-efaf-40ba-a104-0fa80fd18d30"
	const digest = "reviewed-preview-digest"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1"+importJobs:
			_, _ = w.Write([]byte(`{"job":{"id":"` + id + `","state":"previewed","preview":{"digest":"` + digest + `","version":1,"timezone":"UTC","exported_at":"2030-11-12T14:30:00Z","focus_needs_review":1,"can_restore":true,"counts":{"work_items":3,"goals":2,"commitments":0}}}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1"+importJobs+"/"+id+"/apply" && r.Header.Get("X-Planner-Backup-Digest") == digest:
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"id":"` + id + `","state":"apply_queued"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	core, err := cliapp.NewScenarioApp(cliapp.ScenarioOptions{
		Name: "planner-test", DefaultAPIBase: server.URL, AllowAnonymous: true,
	})
	require.NoError(t, err)
	schema := cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "job-id"}, {Name: "preview-digest"}}}
	latest := cliapp.NewTestRunContext(cliapp.TestRunContextOptions{Core: core, Schema: schema})
	result, err := jobStatus(importJobs)(latest)
	require.NoError(t, err)
	require.Equal(t, id, result.ID)
	require.Equal(t, digest, result.Preview.Digest)
	require.Equal(t, []string{
		"Job " + id + " is previewed (0 records, 0 bytes).",
		"Backup version 1, timezone UTC, exported 2030-11-12T14:30:00Z.",
		"Preview digest " + digest + ". Can restore: true. Already restored: false.",
		"1 Focus sessions will require review.",
		"goals: 2",
		"work_items: 3",
	}, jobReport(latest, result).Result)

	apply := cliapp.NewTestRunContext(cliapp.TestRunContextOptions{
		Core: core, Schema: schema, Flags: map[string]string{"job-id": id, "preview-digest": result.Preview.Digest},
	})
	job, err := jobCommand(http.MethodPost, importJobs, "/apply", "X-Planner-Backup-Digest")(apply)
	require.NoError(t, err)
	require.Equal(t, "apply_queued", job.State)

	invalid := cliapp.NewTestRunContext(cliapp.TestRunContextOptions{
		Core: core, Schema: schema, Flags: map[string]string{"job-id": "../native"},
	})
	_, err = jobStatus(importJobs)(invalid)
	require.ErrorContains(t, err, "valid transfer job UUID")
}
