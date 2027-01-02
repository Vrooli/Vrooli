package module

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
)

func TestConnectMountsGeneratedHandlerAndRetainsDescriptors(t *testing.T) {
	called := false
	descriptors := []EndpointDescriptor{{ID: "get_session", Path: "/example.v1.Session/Get", Method: http.MethodPost}}
	mod := Connect("session", "/api/v1", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		if r.URL.Path != "/api/v1/example.v1.Session/Get" {
			t.Errorf("path = %q", r.URL.Path)
		}
		w.WriteHeader(http.StatusNoContent)
	}), descriptors)

	if mod.Name != "session" || len(mod.Endpoints) != 1 || mod.Endpoints[0].ID != descriptors[0].ID {
		t.Fatalf("module metadata = %+v", mod)
	}
	router := mux.NewRouter()
	mod.Mount(router)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/example.v1.Session/Get", nil))
	if !called || response.Code != http.StatusNoContent {
		t.Fatalf("handler called=%v status=%d", called, response.Code)
	}
}
