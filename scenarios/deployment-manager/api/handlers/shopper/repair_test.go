package shopper

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"deployment-manager/internal/authz"
	"deployment-manager/internal/shopper"
	"deployment-manager/internal/testutil"
	"deployment-manager/shared"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
)

func TestRepairOnlyAcceptsOperatorAndWalkID(t *testing.T) {
	db := testutil.OpenSQLite(t)
	_, err := db.Exec(shopper.Schema())
	require.NoError(t, err)
	router := mux.NewRouter()
	New(shopper.New(db, nil), nil).RegisterRoutes(router)
	call := func(body, scope string) int {
		req := httptest.NewRequest("POST", "/api/v1/shopper/repair", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if scope != "" {
			req = req.WithContext(identity.WithPrincipal(req.Context(), identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: "operator", Scopes: []string{scope}}))
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec.Code
	}
	const body = `{"walk_id":"walk"}`
	require.Equal(t, 403, call(body, ""))
	require.Equal(t, 403, call(body, authz.ReadCapability))
	for _, bad := range []string{`{}`, body + body, `{"walk_id":"walk","step":"opens"}`, `{"walk_id":"walk","run":true}`} {
		require.Equal(t, 400, call(bad, authz.WriteCapability))
	}
	require.Equal(t, 503, call(body, authz.WriteCapability))
}

func TestRepairDecisionResponse(t *testing.T) {
	for _, tc := range []struct {
		decision error
		status   int
		code     string
	}{
		{shared.ErrRepairApproval, 412, "repair_approval_pending"},
		{shared.ErrRepairRefused, 403, "repair_refused"},
	} {
		rec := httptest.NewRecorder()
		writeRepair(rec, nil, fmt.Errorf("private detail: %w", tc.decision))
		require.Equal(t, tc.status, rec.Code)
		require.JSONEq(t, fmt.Sprintf(`{"code":%q,"error":%q}`, tc.code, tc.decision.Error()), rec.Body.String())
	}
}
