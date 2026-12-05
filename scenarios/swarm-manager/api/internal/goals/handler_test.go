package goals

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gorilla/mux"
)

func TestListIncludesProducerObservationAndZeroPriority(t *testing.T) {
	svc := newTestService(t, nil)
	if _, err := svc.Create(CreateRequest{Name: "unscoped", Title: "Unscoped goal"}); err != nil {
		t.Fatal(err)
	}
	handler := NewHandler(svc)
	router := mux.NewRouter()
	handler.RegisterRoutes(router)

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/goals", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("List status=%d body=%s", response.Code, response.Body.String())
	}
	var body struct {
		ObservedAt string `json:"observed_at"`
		Items      []struct {
			Goal  map[string]any `json:"goal"`
			Scope map[string]any `json:"scope"`
		} `json:"items"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode List response: %v", err)
	}
	observedAt, err := time.Parse(time.RFC3339Nano, body.ObservedAt)
	if err != nil || observedAt.After(time.Now().Add(time.Second)) || time.Since(observedAt) > time.Minute {
		t.Fatalf("observed_at=%q, want a recent producer timestamp (parse error %v)", body.ObservedAt, err)
	}
	if len(body.Items) != 1 {
		t.Fatalf("items=%d, want one active goal", len(body.Items))
	}
	if body.Items[0].Goal["priority"] != float64(0) {
		t.Fatalf("priority=%v, want explicit zero (the most urgent rank)", body.Items[0].Goal["priority"])
	}
	if body.Items[0].Scope["total"] != float64(0) || body.Items[0].Scope["completed_count"] != float64(0) {
		t.Fatalf("scope=%+v, want a valid zero-scope active goal", body.Items[0].Scope)
	}
}
