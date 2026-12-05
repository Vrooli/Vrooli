package control

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	internal "device-control/internal/control"
	"device-control/strategy"
	"device-control/strategy/fakes"
	strategyregistry "device-control/strategy/registry"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
)

type webViewDetachHTTPFixture struct {
	*fakes.Strategy
	detached []strategy.WebViewEndpoint
}

func (*webViewDetachHTTPFixture) AttachWebView(context.Context, string) (strategy.WebViewEndpoint, error) {
	return strategy.WebViewEndpoint{Package: "com.example.safe", Socket: "webview_devtools_remote_1234", CDPEndpoint: "http://127.0.0.1:43123", RendererID: "page-1", RendererURL: "https://example.test", Transport: "adb-forward"}, nil
}

func (f *webViewDetachHTTPFixture) DetachWebView(_ context.Context, endpoint strategy.WebViewEndpoint) error {
	f.detached = append(f.detached, endpoint)
	return nil
}

func TestWebViewDetachHTTPCleansOwnedAttachmentAfterLeaseRelease(t *testing.T) {
	fixture := &webViewDetachHTTPFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapWebViewAttach)}
	service := internal.New(strategyregistry.New(fixture))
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
	require.NotEmpty(t, attachResponse.Endpoint.AttachmentID)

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
	service := internal.New(strategyregistry.New(fixture))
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
