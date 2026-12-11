package adoptionfirsttouch

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/operatorcapability"
)

func TestDescriptorPreviewAndApplyKeepCredentialOutOfReceipts(t *testing.T) {
	now := time.Date(2026, 11, 24, 13, 0, 0, 0, time.UTC)
	var receivedToken, receivedPassword string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != SubmitPath || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		receivedToken = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		var request struct {
			InstanceID     string `json:"instance_id"`
			IdempotencyKey string `json:"idempotency_key"`
			SSHPassword    []byte `json:"ssh_password"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode first-touch request: %v", err)
			return
		}
		receivedPassword = string(request.SSHPassword)
		if request.InstanceID != "adopted-vps:record-1" || request.IdempotencyKey != "random-request-key-12345" {
			t.Errorf("request identity = %+v", request)
		}
		_, _ = io.WriteString(w, `{"instance":{"adoption_state":"ready","adoption_evidence_verified":true,"bridge_onboarding_op_id":"bridge-op-1","adoption_evidence_status":"bridge_onboarding_succeeded"},"evidence_verified":true}`)
	}))
	defer server.Close()
	p := NewWith(func(context.Context) (string, error) { return "synthetic-service-token", nil }, func(context.Context) (string, error) { return server.URL, nil }, server.Client(), func() time.Time { return now })
	if err := p.Descriptor().Validate(); err != nil {
		t.Fatal(err)
	}
	inputs, err := p.Descriptor().ValidateInputs(map[string]json.RawMessage{
		"instance_id":     json.RawMessage(`"adopted-vps:record-1"`),
		"idempotency_key": json.RawMessage(`"random-request-key-12345"`),
		"ssh_password":    json.RawMessage(`"transient-test-secret"`),
	})
	if err != nil {
		t.Fatal(err)
	}
	preview, err := p.Preview(context.Background(), inputs)
	if err != nil {
		t.Fatal(err)
	}
	previewJSON, _ := json.Marshal(preview)
	if strings.Contains(string(previewJSON), "transient-test-secret") {
		t.Fatal("preview returned the secret")
	}
	inputs.Clear()
	applyInputs, err := p.Descriptor().ValidateInputs(map[string]json.RawMessage{
		"instance_id":     json.RawMessage(`"adopted-vps:record-1"`),
		"idempotency_key": json.RawMessage(`"random-request-key-12345"`),
		"ssh_password":    json.RawMessage(`"transient-test-secret"`),
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := p.Apply(context.Background(), applyInputs)
	applyInputs.Clear()
	if err != nil {
		t.Fatal(err)
	}
	resultJSON, _ := json.Marshal(result)
	if result.State != operatorcapability.StateReady || len(result.Evidence) != 1 || !result.Evidence[0].Verified {
		t.Fatalf("apply result = %+v", result)
	}
	if strings.Contains(string(resultJSON), "transient-test-secret") || strings.Contains(string(resultJSON), "synthetic-service-token") {
		t.Fatal("apply result exposed secret material")
	}
	if receivedToken != "synthetic-service-token" || receivedPassword != "transient-test-secret" {
		t.Fatalf("test transport got expected transient values: token_set=%t password_set=%t", receivedToken != "", receivedPassword != "")
	}
}

func TestVerifyRequiresExactPersistedBridgeSuccess(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != ReadPath {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, `{"instance":{"adoption_state":"ready","adoption_evidence_verified":true,"bridge_onboarding_op_id":"bridge-op-2","adoption_evidence_status":"bridge_onboarding_succeeded"}}`)
	}))
	defer server.Close()
	p := NewWith(nil, func(context.Context) (string, error) { return server.URL, nil }, server.Client(), time.Now)
	evidence, err := p.Verify(context.Background(), operatorcapability.VerificationRequest{CapabilityID: CapabilityID, TargetID: "local", Context: map[string]string{"instance_id": "adopted-vps:record-2"}})
	if err != nil || len(evidence) != 1 || !evidence[0].Verified || evidence[0].ArtifactIdentity != "adopted-vps:record-2/bridge-op-2" {
		t.Fatalf("verification evidence=%+v err=%v", evidence, err)
	}
}

func TestWrongTargetAndPendingBridgeRefuseReady(t *testing.T) {
	p := NewWith(func(context.Context) (string, error) { return "token", nil }, func(context.Context) (string, error) { return "", nil }, nil, time.Now)
	if _, err := p.Verify(context.Background(), operatorcapability.VerificationRequest{CapabilityID: CapabilityID, TargetID: "not-adopted"}); err == nil {
		t.Fatal("non-adopted target was verified")
	}
	pending := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"instance":{"adoption_state":"bridge_enrolling","adoption_evidence_verified":false,"bridge_onboarding_op_id":"bridge-op-pending","adoption_evidence_status":"awaiting_bridge_readback"},"evidence_verified":false}`)
	}))
	defer pending.Close()
	p = NewWith(func(context.Context) (string, error) { return "token", nil }, func(context.Context) (string, error) { return pending.URL, nil }, pending.Client(), time.Now)
	inputs, err := p.Descriptor().ValidateInputs(map[string]json.RawMessage{
		"instance_id":     json.RawMessage(`"adopted-vps:record-3"`),
		"idempotency_key": json.RawMessage(`"random-request-key-abcdef"`),
		"ssh_password":    json.RawMessage(`"transient-test-secret"`),
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := p.Apply(context.Background(), inputs)
	if err != nil || result.State == operatorcapability.StateReady || result.Outcome != "bridge_enrolling" {
		t.Fatalf("pending response became ready: result=%+v err=%v", result, err)
	}
}
