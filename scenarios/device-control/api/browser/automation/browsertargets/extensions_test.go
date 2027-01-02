package browsertargets

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func (b *simulatedBrowser) WorkspaceExtensionAction(_ context.Context, id, action string, args map[string]any) (json.RawMessage, error) {
	b.inputs++
	return json.Marshal([]any{id, action, args["key"]})
}

func TestWorkspaceExtensionRequiresCurrentHumanLease(t *testing.T) {
	svc, browsers := newTestService(t, t.TempDir())
	target, err := svc.OpenDefault(t.Context(), ownerA)
	require.NoError(t, err)
	claim, err := svc.Claim(t.Context(), ownerA, target.ID, "")
	require.NoError(t, err)
	handler := PrivateHandler(svc, nil)
	call := func(owner, token, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/browser/targets/"+target.ID.String()+"/extension-action", strings.NewReader(body))
		r.Header.Set(OwnerHeader, owner)
		r.Header.Set(LeaseHeader, token)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	const body = `{"extension_id":"fixture","action":"test","args":{"key":"value"}}`
	require.Equal(t, http.StatusConflict, call(ownerB, claim.LeaseID, body).Code)
	require.Equal(t, http.StatusConflict, call(ownerA, "stale", body).Code)
	require.Equal(t, http.StatusBadRequest, call(ownerA, claim.LeaseID, `{"extension_id":"fixture","action":"test","session_id":"foreign"}`).Code)
	require.Zero(t, (*browsers)[0].inputs)
	w := call(ownerA, claim.LeaseID, body)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.JSONEq(t, `{"result":["fixture","test","value"]}`, w.Body.String())
	require.Equal(t, 1, (*browsers)[0].inputs)
}
