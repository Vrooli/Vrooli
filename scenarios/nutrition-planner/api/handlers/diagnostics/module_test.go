package diagnostics_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
	_ "modernc.org/sqlite"
	"nutrition-planner/handlers/diagnostics"
	"nutrition-planner/internal/cost"
	"nutrition-planner/internal/jobs"
	"nutrition-planner/internal/nutrition"
	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/server"
	"nutrition-planner/internal/workspace"
)

func TestDiagnosticsRouteReturnsScopedActionableJSON(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	for _, schema := range []string{workspace.Schema(), jobs.Schema(), nutrition.Schema(), cost.Schema(), recipe.Schema(), planning.Schema()} {
		_, err := db.Exec(schema)
		require.NoError(t, err)
	}
	clock := schedule.System()
	repo := workspace.NewSQLiteRepository(db, clock)
	for id, owner := range map[string]string{"local": workspace.LocalOwnerSubject, "empty": workspace.LocalOwnerSubject, "foreign": "another-owner"} {
		_, err := repo.Create(context.Background(), workspace.Workspace{ID: id, Name: id, OwnerSubject: owner})
		require.NoError(t, err)
	}
	_, err = db.Exec(`INSERT INTO jobs(id,workspace_id,type,dedup_key,state,created_at,updated_at)
		VALUES('job','local','research','d1','failed','2026-09-18T00:00:00Z','2026-09-18T00:00:00Z')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO plan_state(workspace_id,revision,metadata_json,unresolved_json,updated_at)
		VALUES('local',1,'[]','[]','2026-09-18T00:00:00Z')`)
	require.NoError(t, err)

	app := server.New(server.Deps{Clock: clock}, diagnostics.Module(db, workspace.NewService(repo), nil, diagnostics.Config{Clock: clock, AIGatewayConfigured: true}))
	handler := app.Handler()

	request := func(query string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/diagnostics"+query, nil)
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, r)
		return res
	}
	res := request("?workspace_id=local")
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	require.Equal(t, "no-store", res.Header().Get("Cache-Control"))
	require.Equal(t, "application/json", res.Header().Get("Content-Type"))

	var report struct {
		WorkspaceID     string                     `json:"workspaceId"`
		DatabaseOK      bool                       `json:"databaseOk"`
		Providers       []map[string]string        `json:"providers"`
		Findings        json.RawMessage            `json:"findings"`
		ImageGeneration map[string]json.RawMessage `json:"imageGeneration"`
	}
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &report))
	require.Equal(t, "local", report.WorkspaceID)
	require.True(t, report.DatabaseOK)
	require.Len(t, report.Providers, 4)
	require.Contains(t, report.Providers, map[string]string{
		"name": "ai_gateway", "state": "configured", "reason": "Configuration is present; provider calls remain optional.",
	})
	require.Contains(t, report.Providers, map[string]string{
		"name": "nutrition_fdc", "state": "not_configured", "reason": "Set NUTRITION_FDC_API_KEY to enable server-side nutrition lookup.",
	})
	require.JSONEq(t, `[
		{"code":"failed_jobs","count":1,"severity":"warning","message":"Some optional work failed and needs review.","action":"Review failed jobs before retrying."},
		{"code":"unreadable_plan","count":1,"severity":"warning","message":"The saved plan contains unreadable data.","action":"Restore a workspace export with a readable plan to recover it."}
	]`, string(report.Findings))
	require.JSONEq(t, `"unknown"`, string(report.ImageGeneration["capability"]))
	require.JSONEq(t, `"off"`, string(report.ImageGeneration["permission"]))
	require.JSONEq(t, "false", string(report.ImageGeneration["dispatchAllowed"]))
	require.JSONEq(t, "false", string(report.ImageGeneration["quoteAvailable"]))

	res = request("?workspace_id=empty")
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &report))
	require.Equal(t, "empty", report.WorkspaceID)
	require.JSONEq(t, "[]", string(report.Findings))

	require.Equal(t, http.StatusBadRequest, request("").Code)
	require.Equal(t, http.StatusNotFound, request("?workspace_id=missing").Code)
	require.Equal(t, http.StatusForbidden, request("?workspace_id=foreign").Code)
}
