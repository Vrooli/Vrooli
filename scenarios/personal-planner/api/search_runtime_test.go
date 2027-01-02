package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
	commv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/commitments"
	commconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/commitments/commitments_v1connect"
	workv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work"
	workconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work/work_v1connect"

	searchapi "personal-planner/handlers/search"
	"personal-planner/internal/search"
	"personal-planner/internal/workspaceaccess"
)

const searchOwner = "search-owner"

// [REQ:PLAN-P0-001]
func TestWorkspaceSearchTitlesAndVisibility(t *testing.T) {
	key, auth := workspaceJWTConfiguration(t)
	owner := workspaceJWT(t, key, searchOwner, testAudience, time.Now().Add(time.Hour))
	other := workspaceJWT(t, key, "another-owner", testAudience, time.Now().Add(time.Hour))
	root := t.TempDir()
	server, stop := openWorkspaceRuntime(t, root, auth)
	t.Cleanup(stop)
	work := workconnect.NewWorkServiceClient(server.Client(), server.URL)
	_, err := work.CreateWorkItem(t.Context(), workspaceRequest(&workv1.CreateWorkItemRequest{
		Title: "Álpha 50% search fixture", Description: "Hidden search note", SourceLabel: "Cadence",
	}, owner))
	require.NoError(t, err)
	_, err = work.CreateWorkItem(t.Context(), workspaceRequest(&workv1.CreateWorkItemRequest{Title: "Second workspace search fixture"}, other))
	require.NoError(t, err)
	commitments := commconnect.NewCommitmentsServiceClient(server.Client(), server.URL)
	_, err = commitments.CreateCommitment(t.Context(), workspaceRequest(&commv1.CreateCommitmentRequest{
		Result: "Promise search fixture", PromisedBoundary: "2031-05-20",
	}, owner))
	require.NoError(t, err)
	seedSearchTitles(t, root)

	run := func(token, query string, status int) search.Results {
		t.Helper()
		body, err := json.Marshal(map[string]string{"q": query})
		require.NoError(t, err)
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+searchapi.Path, bytes.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := server.Client().Do(req)
		require.NoError(t, err)
		defer res.Body.Close()
		require.Equal(t, status, res.StatusCode)
		require.Contains(t, res.Header.Get("Cache-Control"), "no-store")
		var output search.Results
		if status == http.StatusOK {
			require.NoError(t, json.NewDecoder(res.Body).Decode(&output))
		}
		return output
	}

	response := run(owner, "SEARCH fixture", http.StatusOK)
	require.Len(t, response.Items, 5)
	want := map[string]string{"work": "Álpha 50% search fixture", "commitment": "Promise search fixture",
		"goal": "Goal search fixture", "milestone": "Proof search fixture", "event": "Event search fixture"}
	for _, result := range response.Items {
		require.Equal(t, want[result.Kind], result.Title)
		if result.Kind == "milestone" {
			require.Equal(t, "owned-goal", result.ParentID)
		}
	}
	require.Len(t, run(owner, "ÁLPHA 50%", http.StatusOK).Items, 1)
	require.Empty(t, run(owner, "hidden", http.StatusOK).Items)
	require.Empty(t, run(owner, "%_?", http.StatusOK).Items)
	require.Len(t, run(other, "search fixture", http.StatusOK).Items, 1)
	require.Empty(t, run(other, "Promise", http.StatusOK).Items)
	run("", "search", http.StatusUnauthorized)
	run(owner, strings.Repeat("🪴", search.MaxQueryRunes+1), http.StatusBadRequest)
	for _, tc := range []struct {
		method, suffix, media, body string
		status                      int
	}{
		{http.MethodGet, "?q=private", "", "", http.StatusMethodNotAllowed},
		{http.MethodPost, "?q=private", "application/json", `{"q":"safe"}`, http.StatusBadRequest},
		{http.MethodPost, "", "text/plain", `{"q":"private"}`, http.StatusUnsupportedMediaType},
		{http.MethodPost, "", "application/json", `{"q":null}`, http.StatusBadRequest},
		{http.MethodPost, "", "application/json", `{"q":"private"}{}`, http.StatusBadRequest},
		{http.MethodPost, "", "application/json", strings.Repeat(" ", 4096) + `{"q":"private"}`, http.StatusBadRequest},
	} {
		req, err := http.NewRequestWithContext(t.Context(), tc.method, server.URL+searchapi.Path+tc.suffix, strings.NewReader(tc.body))
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+owner)
		req.Header.Set("Content-Type", tc.media)
		res, err := server.Client().Do(req)
		require.NoError(t, err)
		res.Body.Close()
		require.Equal(t, tc.status, res.StatusCode)
	}
}

func seedSearchTitles(t *testing.T, root string) {
	t.Helper()
	key := workspaceaccess.PartitionKey(string(identity.SourceScenarioAuthenticator), "scenario-authenticator", searchOwner)
	db, err := sql.Open("sqlite", filepath.Join(root, "workspaces", key+".db"))
	require.NoError(t, err)
	defer db.Close()
	for _, statement := range []string{
		`INSERT INTO goals(id,title,status,progress_method,created_at,updated_at,revision) VALUES
			('owned-goal','Goal search fixture','complete','manual',1,1,1),('unmapped-goal','Unmapped search fixture','active','manual',1,1,1)`,
		`INSERT INTO goal_owners(goal_id,owner_subject) VALUES ('owned-goal','search-owner')`,
		`INSERT INTO milestones(id,goal_id,title,status,created_at,updated_at,revision) VALUES
			('owned-proof','owned-goal','Proof search fixture','open',1,1,1),('unmapped-proof','unmapped-goal','Unmapped proof search fixture','open',1,1,1)`,
		`INSERT INTO calendar_events(id,title,notes,timezone,availability,all_day,start_date,end_date_exclusive,range_start,range_end,revision,created_at,updated_at)
			VALUES ('event','Event search fixture','Hidden calendar note','UTC','busy',1,'2031-05-20','2031-05-21','2031-05-20','2031-05-21',1,'2026-01-01T00:00:00Z','2026-01-01T00:00:00Z'),
			('canceled','Canceled search fixture','','UTC','busy',1,'2031-05-20','2031-05-21','2031-05-20','2031-05-21',1,'2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`,
		`INSERT INTO calendar_event_owners(event_id,owner_subject) VALUES ('event','search-owner'),('canceled','search-owner')`,
		`INSERT INTO calendar_event_cancellations(event_id) VALUES ('canceled')`,
		`INSERT INTO work_items(id,title,status,created_at,updated_at) VALUES ('legacy-managed','Hidden synthetic search fixture','source_managed','','')`,
		`INSERT INTO provider_connections(id,provider,display_name,source_kind,status) VALUES ('google','google-calendar','Google Calendar','live','connected')`,
		`INSERT INTO imported_events(id,connection_id,remote_event_id,local_date,start_minutes,duration_minutes,title,updated_at)
			VALUES ('hidden-provider','google','opaque','2031-05-20',480,60,'Hidden busy-only search fixture','')`,
	} {
		_, err := db.ExecContext(t.Context(), statement)
		require.NoError(t, err)
	}
}
