package planworkshop

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"
)

func TestRegisterRoutesDoesNotMountRetiredTransitionApplyAliases(t *testing.T) {
	router := mux.NewRouter()
	NewHandler(NewService(NewStore(t.TempDir()), nil)).RegisterRoutes(router)

	for _, path := range []string{"/api/v1/plan-workshops/pw-1/review/apply", "/api/v1/plan-workshops/pw-1/responses/response-1/reconciliation/apply", "/api/v1/plan-workshops/pw-1/responses/response-1/candidate/apply", "/api/v1/plan-workshops/pw-1/responses/response-1/candidate/discard"} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, path, nil))
		if response.Code != http.StatusNotFound {
			t.Fatalf("POST %s status = %d, want %d", path, response.Code, http.StatusNotFound)
		}
	}
}

func TestWorkshopResponseKeepsReviewAndResolutionEnvelopesSeparate(t *testing.T) {
	for _, test := range []struct {
		name     string
		response workshopResponse
		wantKeys []string
		omitKey  string
	}{
		{
			name:     "review",
			response: workshopResponse{Session: Session{ID: "workshop-1"}, Review: &ReviewRun{State: ReviewRunning}},
			wantKeys: []string{"session", "review"},
			omitKey:  "resolution",
		},
		{
			name:     "resolution",
			response: workshopResponse{Session: Session{ID: "workshop-1"}, Resolution: &Resolution{State: ResolutionDirectApplied}},
			wantKeys: []string{"session", "resolution"},
			omitKey:  "review",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			writer := httptest.NewRecorder()
			writeWorkshopResponse(writer, test.response)
			var payload map[string]json.RawMessage
			if err := json.Unmarshal(writer.Body.Bytes(), &payload); err != nil {
				t.Fatalf("response JSON is invalid: %v", err)
			}
			for _, key := range test.wantKeys {
				if _, ok := payload[key]; !ok {
					t.Errorf("response omits %q: %s", key, writer.Body.String())
				}
			}
			if _, ok := payload[test.omitKey]; ok {
				t.Errorf("response unexpectedly includes %q: %s", test.omitKey, writer.Body.String())
			}
		})
	}
}

func TestWorkshopRequestDecoderKeepsBadRequestContract(t *testing.T) {
	writer := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/plan-workshops", strings.NewReader("{"))
	_, ok := decodeWorkshopRequest[Session](writer, request, "invalid workshop request")
	if ok {
		t.Fatal("malformed JSON was accepted")
	}
	if writer.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", writer.Code, http.StatusBadRequest)
	}
	var body map[string]string
	if err := json.Unmarshal(writer.Body.Bytes(), &body); err != nil {
		t.Fatalf("response JSON is invalid: %v", err)
	}
	if body["error"] != "invalid workshop request" {
		t.Fatalf("error = %q, want the existing invalid-workshop message", body["error"])
	}
}
