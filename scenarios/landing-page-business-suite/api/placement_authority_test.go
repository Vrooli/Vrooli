package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	apiidentity "github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/lpbsidentity"
	"github.com/vrooli/vrooli/packages/proto/contracts/placement"
)

func placementReaderPrincipal() apiidentity.Principal {
	role := lpbsidentity.CommandCenterAnalytics
	return apiidentity.Principal{Kind: apiidentity.ActorService, Subject: role.Principal("command-center"),
		Verified: true, Audience: role.Audience, Scopes: []string{role.Scope}}
}

func TestPlacementReaderAuthority(t *testing.T) {
	db := setupTestDB(t)
	principal := placementReaderPrincipal()
	server := &Server{routedDB: database.NewFromPrimary(db), planService: NewPlanService(db)}
	query := testSelection(t, time.Now().UTC().Add(-time.Hour))
	payload, err := json.Marshal(query)
	require.NoError(t, err)
	call := func(p apiidentity.Principal, body []byte, suffix string, want int) *httptest.ResponseRecorder {
		t.Helper()
		server.servicePrincipalVerifier = staticServicePrincipalVerifier{principal: p}
		route := server.requireMetricsReader(server.placementResults)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/metrics/channel-results"+suffix, bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer synthetic-token")
		w := httptest.NewRecorder()
		route(w, req)
		require.Equal(t, want, w.Code, w.Body.String())
		return w
	}
	wrong := principal
	wrong.Scopes = []string{"unrelated"}
	call(wrong, payload, "", 401)
	call(principal, payload, "?campaign=outside", 400)
	call(principal, append([]byte(`{"gross":5000,`), payload[1:]...), "", 400)
	call(principal, append(bytes.Clone(payload), payload...), "", 400)
	call(principal, append(bytes.Repeat([]byte(" "), 65537), payload...), "", 400)
	w := call(principal, payload, "", 200)
	require.Contains(t, w.Header().Get("Cache-Control"), "no-store")
	var report placement.Report
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &report))
	require.NoError(t, report.Check(query, time.Now().UTC()))
	require.Empty(t, report.Bundle)
	require.Equal(t, "unknown", report.Coverage[3].State)
	require.Equal(t, "unknown", report.Coverage[4].State)
}
