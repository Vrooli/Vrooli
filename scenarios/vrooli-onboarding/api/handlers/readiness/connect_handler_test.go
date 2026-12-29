package readiness

import (
	"context"
	"reflect"
	"testing"

	"connectrpc.com/connect"
	readinessv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/readiness"
	internalreadiness "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/readiness"
)

func TestGetReadinessProjectsTheRichTypedVerdict(t *testing.T) {
	handler := NewConnectHandler(internalreadiness.Service{Evaluate: func(context.Context, string) (internalreadiness.Response, error) {
		return internalreadiness.Response{
			Status: "missing", Scenarios: []string{"alpha"},
			Credentials: []internalreadiness.Credential{{LogicalID: "vrooli/demo", Field: "token", Status: "unsupported", ProviderState: "unavailable", ProviderDetail: "secure store is locked", EvidenceStatus: "unavailable", EvidenceDetail: "No stored value is available to verify.", Required: true}},
			Blockers:    []internalreadiness.CompletionBlocker{{Kind: "credential", Name: "vrooli/demo:token", Reason: "missing", Remediation: "configure it"}},
		}, nil
	}})
	response, err := handler.GetReadiness(context.Background(), connect.NewRequest(&readinessv1.GetReadinessRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	if response.Msg.GetStatus() != readinessv1.ReadinessState_READINESS_STATE_MISSING || len(response.Msg.GetCredentials()) != 1 || len(response.Msg.GetBlockers()) != 1 {
		t.Fatalf("response = %+v", response.Msg)
	}
	// The typed state carries "unsupported"; the legacy field stays empty so
	// consumers reading `legacyStatus || stateName(status)` use the typed state.
	if response.Msg.GetCredentials()[0].GetStatus() != readinessv1.ReadinessState_READINESS_STATE_UNSUPPORTED || response.Msg.GetCredentials()[0].GetLegacyStatus() != "" {
		t.Fatalf("credential status was not preserved: %+v", response.Msg.GetCredentials()[0])
	}
	if response.Msg.GetCredentials()[0].GetEvidenceStatus() != "unavailable" || response.Msg.GetCredentials()[0].GetEvidenceDetail() == "" {
		t.Fatalf("credential evidence was not preserved: %+v", response.Msg.GetCredentials()[0])
	}
	if response.Msg.GetCredentials()[0].GetProviderState() != "unavailable" || response.Msg.GetCredentials()[0].GetProviderDetail() != "secure store is locked" {
		t.Fatalf("credential provider state was not preserved: %+v", response.Msg.GetCredentials()[0])
	}
}

func TestGetReadinessPreservesCredentialProvenance(t *testing.T) {
	handler := NewConnectHandler(internalreadiness.Service{Evaluate: func(context.Context, string) (internalreadiness.Response, error) {
		return internalreadiness.Response{
			Credentials: []internalreadiness.Credential{{
				LogicalID: "vrooli/shared", Field: "token", Owner: "alpha", SourceRef: "/repo/alpha/.vrooli/service.json", Kind: "authority", ConsumerRefs: []string{"alpha broker"}, Tiers: []string{"tier-1-local"},
				Provenance: []internalreadiness.CredentialProvenance{{
					Owner: "alpha", SourceRef: "/repo/alpha/.vrooli/service.json", Tiers: []string{"tier-1-local"},
					Consumers: []internalreadiness.CredentialConsumerProvenance{{Kind: "delegated", Consumer: "alpha broker", SourceRef: "/repo/alpha/api/client.go:7", Required: true}},
				}},
			}},
		}, nil
	}})
	response, err := handler.GetReadiness(context.Background(), connect.NewRequest(&readinessv1.GetReadinessRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	credential := response.Msg.GetCredentials()[0]
	if credential.GetOwner() != "alpha" || credential.GetSourceRef() == "" || len(credential.GetConsumerRefs()) != 1 || !reflect.DeepEqual(credential.GetTiers(), []string{"tier-1-local"}) || len(credential.GetProvenance()) != 1 || !reflect.DeepEqual(credential.GetProvenance()[0].GetTiers(), []string{"tier-1-local"}) || len(credential.GetProvenance()[0].GetConsumers()) != 1 {
		t.Fatalf("credential provenance = %+v", credential)
	}
	if credential.GetProvenance()[0].GetConsumers()[0].GetSourceRef() != "/repo/alpha/api/client.go:7" {
		t.Fatalf("consumer provenance = %+v", credential.GetProvenance()[0].GetConsumers()[0])
	}
}

func TestSingleReportWaitsWhileInteractiveRequestsReturnPending(t *testing.T) {
	var calls []string
	handler := NewConnectHandler(internalreadiness.Service{
		Evaluate: func(ctx context.Context, target string) (internalreadiness.Response, error) {
			calls = append(calls, "read "+target)
			return internalreadiness.Response{Status: "not_known"}, nil
		},
		Settled: func(ctx context.Context, target string) (internalreadiness.Response, error) {
			calls = append(calls, "wait "+target)
			return internalreadiness.Response{Status: "ready"}, nil
		},
	})
	for _, wait := range []bool{false, true} {
		req := connect.NewRequest(&readinessv1.GetReadinessRequest{Target: "other", WaitForChecks: wait})
		resp, err := handler.GetReadiness(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		if got := resp.Msg.Status == readinessv1.ReadinessState_READINESS_STATE_READY; got != wait {
			t.Fatalf("wait=%v: got %v", wait, resp.Msg.Status)
		}
	}
	if !reflect.DeepEqual(calls, []string{"read other", "wait other"}) {
		t.Fatalf("calls %v", calls)
	}
}
