package browsertargets

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/session"
	profiles "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/session-profile/persistence"
)

func TestSavedBrowserProfileSeedsIndependentTarget(t *testing.T) {
	root := t.TempDir()
	svc, browsers := newTestService(t, root)
	ctx := t.Context()
	defaultTarget, err := svc.OpenDefault(ctx, ownerA)
	require.NoError(t, err)
	sourceID := profiles.ProfileID(defaultTarget.ID.String())
	address := "https://profile.example.test/work"
	storage := json.RawMessage(`{"cookies":[],"origins":[{"origin":"https://profile.example.test","localStorage":[{"name":"test-state","value":"saved"}]}]}`)
	settings := &profiles.BrowserProfile{Fingerprint: &profiles.FingerprintSettings{Locale: "en-GB"}}
	_, err = svc.repository(ownerA).Update(sourceID, func(profile *profiles.SessionProfile) error {
		profile.StorageState = storage
		profile.OpenTabs = []profiles.TabState{{URL: address, IsActive: true}}
		profile.BrowserProfile = settings
		return nil
	})
	require.NoError(t, err)

	router := PrivateHandler(svc, nil)
	call := func(method, path, owner, requestID, body string, status int) string {
		t.Helper()
		request := httptest.NewRequest(method, "/api/v1/browser/targets"+path, strings.NewReader(body))
		request.Header.Set(OwnerHeader, owner)
		request.Header.Set("Idempotency-Key", requestID)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		require.Equal(t, status, response.Code, response.Body.String())
		return response.Body.String()
	}
	require.JSONEq(t, fmt.Sprintf(`{"profiles":[{"id":%q,"name":"Default browser"}]}`, sourceID),
		call(http.MethodGet, "/profiles", ownerA, "", "", http.StatusOK))
	require.JSONEq(t, `{"profiles":[]}`, call(http.MethodGet, "/profiles", ownerB, "", "", http.StatusOK))
	call(http.MethodGet, "/profiles", "", "", "", http.StatusBadRequest)

	body := fmt.Sprintf(`{"name":"Research browser","session_profile_id":%q}`, sourceID)
	call(http.MethodPost, "", ownerB, "new-research", body, http.StatusNotFound)
	call(http.MethodPost, "", ownerA, "new-research", `{"session_profile_id":"malformed"}`, http.StatusBadRequest)
	require.Len(t, *browsers, 1)

	var admitted session.Spec
	start := svc.start
	svc.start = func(ctx context.Context, spec session.Spec) (browser, error) {
		admitted = spec
		return start(ctx, spec)
	}
	result := call(http.MethodPost, "", ownerA, "new-research", body, http.StatusCreated)
	var copied Target
	require.NoError(t, json.Unmarshal([]byte(result), &copied))
	require.NotEqual(t, defaultTarget.ID, copied.ID)
	require.False(t, copied.IsDefault)
	require.Equal(t, "Research browser", copied.Name)
	require.Equal(t, "Default browser", copied.SessionProfileName)
	require.Equal(t, address, copied.URL)
	require.Equal(t, "ready", copied.Availability)
	require.NotContains(t, result, string(sourceID))
	require.NotContains(t, result, "test-state")
	require.JSONEq(t, string(storage), string(admitted.StorageState))
	require.Equal(t, settings, admitted.BrowserProfile)
	require.Empty(t, (*browsers)[0].navigations)

	call(http.MethodPost, "", ownerA, "new-research", `{"name":"Unseeded browser"}`, http.StatusConflict)
	require.JSONEq(t, result, call(http.MethodPost, "", ownerA, "new-research", body, http.StatusCreated))
	require.Len(t, *browsers, 2)
	require.NoError(t, svc.repository(ownerA).Delete(sourceID))

	restarted, restored := newTestService(t, root)
	router = PrivateHandler(restarted, nil)
	state := call(http.MethodGet, "/"+copied.ID.String()+"/state", ownerA, "", "", http.StatusOK)
	require.Contains(t, state, `"session_profile_name":"Default browser"`)
	require.Contains(t, state, `"availability":"offline"`)
	retried := call(http.MethodPost, "", ownerA, "new-research", body, http.StatusCreated)
	require.NoError(t, json.Unmarshal([]byte(retried), &copied))
	require.Len(t, *restored, 1)
	require.Equal(t, address, copied.URL)
	require.Equal(t, "Default browser", copied.SessionProfileName)
	claimed, err := restarted.Claim(ctx, ownerA, copied.ID, "")
	require.NoError(t, err)
	require.Equal(t, "Default browser", claimed.SessionProfileName)
}
