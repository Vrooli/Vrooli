package control

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

type webViewDetachHTTPFixture struct {
	*fakes.Strategy
	detached []strategy.WebViewEndpoint
}

func webViewHTTPService(t *testing.T, fixture *webViewDetachHTTPFixture) *internal.Service {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+t.Name()+"?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	svc, err := internal.NewWithDB(strategyregistry.New(fixture), db)
	require.NoError(t, err)
	return svc
}
func (*webViewDetachHTTPFixture) InspectWebViewForward(context.Context, strategy.WebViewEndpoint) (strategy.WebViewForwardInspection, error) {
	return strategy.WebViewForwardMatches, nil
}
func (*webViewDetachHTTPFixture) ActivateWebViewAttach(_ context.Context, endpoint strategy.WebViewEndpoint) (strategy.WebViewEndpoint, error) {
	return endpoint, nil
}
func (*webViewDetachHTTPFixture) PrepareWebViewAttach(context.Context, string) (strategy.WebViewEndpoint, error) {
	return strategy.WebViewEndpoint{Package: "com.example.safe", Socket: "webview_devtools_remote_1234", CDPEndpoint: "http://127.0.0.1:43123", RendererID: "page-1", RendererURL: "https://example.test", Transport: "adb-forward"}, nil
}

func (f *webViewDetachHTTPFixture) DetachWebView(_ context.Context, endpoint strategy.WebViewEndpoint) error {
	f.detached = append(f.detached, endpoint)
	return nil
}

func TestWebViewDetachHTTPCleansOwnedAttachmentAfterLeaseRelease(t *testing.T) {
	fixture := &webViewDetachHTTPFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapWebViewAttach)}
	service := webViewHTTPService(t, fixture)
	lease, err := service.Acquire("android-adb", "operator", time.Minute)
	require.NoError(t, err)
	router := mux.NewRouter()
	Module(service).Mount(router)

	attachBody := `{"actor":"operator","lease_token":"` + lease.LeaseToken + `","package":"com.example.safe","transport":"usb"}`
	for _, extra := range []string{`,"cdp_endpoint":"http://127.0.0.1:1234"}`, `,"package":"org.other"}`} {
		rejected := httptest.NewRecorder()
		router.ServeHTTP(rejected, httptest.NewRequest(http.MethodPost, "/api/v1/devices/android-adb/webview/attach", strings.NewReader(strings.TrimSuffix(attachBody, "}")+extra)))
		require.Equal(t, http.StatusBadRequest, rejected.Code)
	}
	attached := httptest.NewRecorder()
	router.ServeHTTP(attached, httptest.NewRequest(http.MethodPost, "/api/v1/devices/android-adb/webview/attach", strings.NewReader(attachBody)))
	require.Equal(t, http.StatusOK, attached.Code, attached.Body.String())
	var attachResponse struct {
		Endpoint strategy.WebViewEndpoint `json:"endpoint"`
	}
	require.NoError(t, json.Unmarshal(attached.Body.Bytes(), &attachResponse))
	require.NotEmpty(t, attachResponse.Endpoint.AttachmentID)
	require.Equal(t, "https://example.test", attachResponse.Endpoint.RendererURL)
	require.NotContains(t, attached.Body.String(), "cdp_endpoint")
	require.NotContains(t, attached.Body.String(), "socket")
	require.NotContains(t, attached.Body.String(), "127.0.0.1")

	_, err = service.Release(lease.ID)
	require.NoError(t, err)
	detachBody := `{"actor":"operator","attachment_id":"` + attachResponse.Endpoint.AttachmentID + `"}`
	detached := httptest.NewRecorder()
	router.ServeHTTP(detached, httptest.NewRequest(http.MethodPost, "/api/v1/devices/android-adb/webview/detach", strings.NewReader(detachBody)))
	require.Equal(t, http.StatusOK, detached.Code, detached.Body.String())
	require.JSONEq(t, `{"detached":true}`, detached.Body.String())
	require.Len(t, fixture.detached, 1)
	require.Equal(t, attachResponse.Endpoint.AttachmentID, fixture.detached[0].AttachmentID)
}

func TestWebViewRecoveryHTTPListsOnlyOriginalActorHandles(t *testing.T) {
	fixture := &webViewDetachHTTPFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapWebViewAttach)}
	service := webViewHTTPService(t, fixture)
	lease, err := service.Acquire("android-adb", "operator", time.Minute)
	require.NoError(t, err)
	router := mux.NewRouter()
	Module(service).Mount(router)
	attachBody := `{"actor":"operator","lease_token":"` + lease.LeaseToken + `","package":"com.example.safe","transport":"usb"}`
	attached := httptest.NewRecorder()
	router.ServeHTTP(attached, httptest.NewRequest(http.MethodPost, "/api/v1/devices/android-adb/webview/attach", strings.NewReader(attachBody)))
	require.Equal(t, http.StatusOK, attached.Code, attached.Body.String())
	var attachResponse struct {
		Endpoint strategy.WebViewEndpoint `json:"endpoint"`
	}
	require.NoError(t, json.Unmarshal(attached.Body.Bytes(), &attachResponse))

	wrongOwner := httptest.NewRecorder()
	router.ServeHTTP(wrongOwner, httptest.NewRequest(http.MethodPost, "/api/v1/devices/android-adb/webview/recoveries", strings.NewReader(`{"lease_token":"not-a-lease"}`)))
	require.Equal(t, http.StatusForbidden, wrongOwner.Code)
	owner := httptest.NewRecorder()
	router.ServeHTTP(owner, httptest.NewRequest(http.MethodPost, "/api/v1/devices/android-adb/webview/recoveries", strings.NewReader(`{"lease_token":"`+lease.LeaseToken+`"}`)))
	require.Equal(t, http.StatusOK, owner.Code)
	var recoveries struct {
		Attachments []internal.WebViewAttachmentRecovery `json:"attachments"`
	}
	require.NoError(t, json.Unmarshal(owner.Body.Bytes(), &recoveries))
	require.Len(t, recoveries.Attachments, 1)
	require.Equal(t, attachResponse.Endpoint.AttachmentID, recoveries.Attachments[0].AttachmentID)
	require.Equal(t, "active", recoveries.Attachments[0].Phase)
}
