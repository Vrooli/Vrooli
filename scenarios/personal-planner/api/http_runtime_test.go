package main

import (
	"bytes"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/module"
	"github.com/vrooli/api-core/storage"

	accessH "personal-planner/handlers/access"
)

func TestPlannerHTTPBoundaryRecoversBeforeWritingAndKeepsQueriesOutOfLogs(t *testing.T) {
	t.Setenv("PERSONAL_PLANNER_NOTIFICATION_URL", "")
	t.Setenv("PERSONAL_PLANNER_GOOGLE_CLIENT_ID", "")
	var logs bytes.Buffer
	handler, cleanup, err := plannerRuntime(t.Context(), filepath.Join(t.TempDir(), "workspaces"),
		storage.Paths{}, log.New(&logs, "", 0), module.Module{
			Name: "fixture-session",
			Mount: func(r *mux.Router) {
				r.HandleFunc(accessH.StatusPath, func(http.ResponseWriter, *http.Request) {
					panic("fixture failure")
				})
			},
		})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, cleanup()) })

	request := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path+"?value=fixture-query-value", nil))
		require.Equal(t, "nosniff", rec.Header().Get("X-Content-Type-Options"))
		require.Equal(t, "DENY", rec.Header().Get("X-Frame-Options"))
		return rec
	}

	failed := request(accessH.StatusPath)
	require.Equal(t, http.StatusInternalServerError, failed.Code)
	require.JSONEq(t, `{"error":"internal server error"}`, failed.Body.String())
	require.Equal(t, http.StatusOK, request("/health").Code)
	require.Contains(t, logs.String(), "fixture failure")
	require.Contains(t, logs.String(), "[GET] /health ")
	require.NotContains(t, logs.String(), "fixture-query-value")
}
