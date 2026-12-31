package bluetooth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"

	hostbluetooth "github.com/vrooli/vrooli/scenarios/device-control/api/internal/bluetooth"
)

func authorized(method, path, body string) *http.Request {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	principal := identity.Principal{
		Kind: identity.ActorHuman, Source: identity.SourceScenarioAuthenticator, Verified: true,
		Subject: "operator", Scopes: []string{"device-control:read", "device-control:write"},
	}
	return req.WithContext(identity.WithPrincipal(req.Context(), principal))
}

func testRouter(backend hostbluetooth.Backend, window time.Duration) *mux.Router {
	router := mux.NewRouter()
	moduleWithWindow(backend, window).Mount(router)
	return router
}

func TestBluetoothModuleStatusDiscoveryAndControllers(t *testing.T) {
	backend := hostbluetooth.NewMemoryBackend(
		hostbluetooth.Device{Address: "AA:BB:CC:DD:EE:01", Name: "Xbox Controller", Icon: "input-gaming", Controller: true},
		hostbluetooth.Device{Address: "AA:BB:CC:DD:EE:02", Name: "Old Speaker", Icon: "audio-card", Paired: true},
		hostbluetooth.Device{Address: "AA:BB:CC:DD:EE:03", Name: "Neighbor Phone"},
	)
	router := testRouter(backend, 40*time.Millisecond)

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/bluetooth", nil))
	if response.Code != http.StatusForbidden {
		t.Fatalf("expected operator refusal, got %d", response.Code)
	}

	response = httptest.NewRecorder()
	router.ServeHTTP(response, authorized(http.MethodGet, "/api/v1/bluetooth", ""))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"powered":true`) {
		t.Fatalf("status failed: %d %s", response.Code, response.Body.String())
	}

	// Default list keeps controllers and already-paired devices.
	response = httptest.NewRecorder()
	router.ServeHTTP(response, authorized(http.MethodGet, "/api/v1/bluetooth/devices", ""))
	if response.Code != http.StatusOK {
		t.Fatalf("devices failed: %d %s", response.Code, response.Body.String())
	}
	body := response.Body.String()
	if !strings.Contains(body, "AA:BB:CC:DD:EE:01") || !strings.Contains(body, "AA:BB:CC:DD:EE:02") {
		t.Fatalf("controllers and paired devices should be listed: %s", body)
	}
	if strings.Contains(body, "AA:BB:CC:DD:EE:03") {
		t.Fatalf("unrelated nearby device should be filtered: %s", body)
	}
	response = httptest.NewRecorder()
	router.ServeHTTP(response, authorized(http.MethodGet, "/api/v1/bluetooth/devices?all=1", ""))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "AA:BB:CC:DD:EE:03") {
		t.Fatalf("all=1 should include every device: %d %s", response.Code, response.Body.String())
	}

	response = httptest.NewRecorder()
	router.ServeHTTP(response, authorized(http.MethodGet, "/api/v1/bluetooth/devices", ""))
	var listed struct {
		Discovering bool `json:"discovering"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &listed); err != nil || listed.Discovering {
		t.Fatalf("discovery should be idle before start: %s", response.Body.String())
	}

	response = httptest.NewRecorder()
	router.ServeHTTP(response, authorized(http.MethodPost, "/api/v1/bluetooth/discovery", `{"action":"start"}`))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"discovering":true`) {
		t.Fatalf("discovery start failed: %d %s", response.Code, response.Body.String())
	}
	// The bounded window stops discovery on its own.
	deadline := time.Now().Add(time.Second)
	for {
		info, _ := backend.Adapter(t.Context())
		if !info.Discovering {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("discovery did not auto-stop after its window")
		}
		time.Sleep(10 * time.Millisecond)
	}
	response = httptest.NewRecorder()
	router.ServeHTTP(response, authorized(http.MethodGet, "/api/v1/bluetooth", ""))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"discovering":false`) {
		t.Fatalf("status after auto-stop failed: %d %s", response.Code, response.Body.String())
	}

	response = httptest.NewRecorder()
	router.ServeHTTP(response, authorized(http.MethodPost, "/api/v1/bluetooth/discovery", `{"action":"explode"}`))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("invalid discovery action should be 400, got %d", response.Code)
	}
}

func TestBluetoothModulePairAndForget(t *testing.T) {
	backend := hostbluetooth.NewMemoryBackend(
		hostbluetooth.Device{Address: "AA:BB:CC:DD:EE:01", Name: "Xbox Controller", Icon: "input-gaming", Controller: true},
	)
	router := testRouter(backend, time.Minute)

	response := httptest.NewRecorder()
	router.ServeHTTP(response, authorized(http.MethodPost, "/api/v1/bluetooth/pair", `{"address":"nope"}`))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("bad address should be 400, got %d %s", response.Code, response.Body.String())
	}

	response = httptest.NewRecorder()
	router.ServeHTTP(response, authorized(http.MethodPost, "/api/v1/bluetooth/pair", `{"address":"11:22:33:44:55:66"}`))
	if response.Code != http.StatusNotFound {
		t.Fatalf("unknown device should be 404, got %d %s", response.Code, response.Body.String())
	}

	response = httptest.NewRecorder()
	router.ServeHTTP(response, authorized(http.MethodPost, "/api/v1/bluetooth/pair", `{"address":"aa:bb:cc:dd:ee:01"}`))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"paired":true`) {
		t.Fatalf("pair failed: %d %s", response.Code, response.Body.String())
	}
	if calls := backend.PairCalls(); len(calls) != 1 || calls[0] != "AA:BB:CC:DD:EE:01" {
		t.Fatalf("unexpected pair calls: %v", calls)
	}

	response = httptest.NewRecorder()
	router.ServeHTTP(response, authorized(http.MethodDelete, "/api/v1/bluetooth/devices/AA:BB:CC:DD:EE:01", ""))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"forgotten":true`) {
		t.Fatalf("forget failed: %d %s", response.Code, response.Body.String())
	}
	response = httptest.NewRecorder()
	router.ServeHTTP(response, authorized(http.MethodDelete, "/api/v1/bluetooth/devices/AA:BB:CC:DD:EE:01", ""))
	if response.Code != http.StatusNotFound {
		t.Fatalf("second forget should be 404, got %d", response.Code)
	}

	backend.SetPowered(false)
	response = httptest.NewRecorder()
	router.ServeHTTP(response, authorized(http.MethodGet, "/api/v1/bluetooth", ""))
	if response.Code != http.StatusOK {
		t.Fatalf("status while powered off should still answer: %d %s", response.Code, response.Body.String())
	}
	response = httptest.NewRecorder()
	router.ServeHTTP(response, authorized(http.MethodPost, "/api/v1/bluetooth/discovery", `{"action":"start"}`))
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "bluetooth_powered_off") {
		t.Fatalf("powered-off discovery should be 409, got %d %s", response.Code, response.Body.String())
	}
}
