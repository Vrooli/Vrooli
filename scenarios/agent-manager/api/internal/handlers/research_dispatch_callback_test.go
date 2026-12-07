package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"agent-manager/internal/orchestration"
	"github.com/google/uuid"
)

func TestResearchDispatchCallbackUsesExactDeskServiceRequest(t *testing.T) {
	req := orchestration.ResearchDispatchRequest{CommissionID: "one-commission", Revision: strings.Repeat("b", 64)}
	callbackID := uuid.New()
	desk := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != researchDeskApprovalPath || r.Header.Get("Authorization") != "Bearer manager-service" {
			t.Errorf("wrong callback route or credential")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		var input struct {
			orchestration.ResearchDispatchRequest
			CallbackID uuid.UUID `json:"callback_id"`
		}
		d := json.NewDecoder(r.Body)
		d.DisallowUnknownFields()
		if err := d.Decode(&input); err != nil || input.ResearchDispatchRequest != req || input.CallbackID != callbackID {
			t.Errorf("unexpected callback request: %+v, %v", input, err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(orchestration.ResearchDispatchApproval{
			ResearchDispatchRequest: req, ManagerRuntime: "agent-manager",
		})
	}))
	defer desk.Close()
	client := &ResearchDispatchCallback{
		ResolveURL:    func(context.Context) (string, error) { return desk.URL, nil },
		Authorization: func(context.Context) (string, error) { return "Bearer manager-service", nil },
	}
	result, err := client.Approver(callbackID).CheckResearchDispatch(context.Background(), req)
	if err != nil || result.ResearchDispatchRequest != req || result.ManagerRuntime != "agent-manager" {
		t.Fatalf("approval = %+v, %v", result, err)
	}
	if _, err := client.Approver(uuid.Nil).CheckResearchDispatch(context.Background(), req); err == nil {
		t.Fatal("missing active callback ID was accepted")
	}
}
