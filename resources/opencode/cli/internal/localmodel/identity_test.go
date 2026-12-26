package localmodel

import (
	"strings"
	"testing"
)

const identityTestSHA = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func validIdentity() (RuntimeIdentity, RuntimeIdentityExpectation) {
	got := RuntimeIdentity{
		RuntimeID: "llama-cpp", RuntimeVersion: "candidate-pr", RuntimeCommit: "runtime-commit",
		RuntimeSHA256: identityTestSHA, Model: "sensenova-loop-9b-q4_k_m", ArtifactSHA256: identityTestSHA,
		ProcessIncarnation: "process-epoch-1", Endpoint: "http://127.0.0.1:8080", Placement: "cpu",
		Slots: 1, ContextTokens: 4096, Ready: true,
		BuildReceiptRef: "/data/runtime/active-build.json", BuildReceiptSHA256: identityTestSHA,
		ProcessReceiptRef: "/data/runtime/server-process.json", ProcessReceiptSHA256: identityTestSHA,
		ModelReceiptRef: "/data/runtime/active-model.json", ModelReceiptSHA256: identityTestSHA,
		ModelImportReceiptRef: "/data/runtime/imports/sensenova.json", ModelImportReceiptSHA256: identityTestSHA,
		CapacityClaimID:         "claim-1",
		CapacityLeaseReceiptRef: "/data/runtime/confirmed-lease.json", CapacityLeaseReceiptSHA256: identityTestSHA,
		ReadinessReceiptRef: "/data/runtime/last-readiness.json", ReadinessReceiptSHA256: identityTestSHA,
	}
	want := RuntimeIdentityExpectation{
		RuntimeID: "llama-cpp", RuntimeCommit: "runtime-commit", RuntimeSHA256: identityTestSHA,
		Model: "sensenova-loop-9b-q4_k_m", ArtifactSHA256: identityTestSHA, Endpoint: "http://127.0.0.1:8080", Slots: 1, ContextTokens: 4096,
		CapacityClaimID: "claim-1",
	}
	return got, want
}

func TestRuntimeIdentityRequiresExactPinsAndBoundedLoopbackService(t *testing.T) {
	got, want := validIdentity()
	if err := got.Validate(want); err != nil {
		t.Fatalf("valid identity rejected: %v", err)
	}

	tests := []struct {
		name   string
		mutate func(*RuntimeIdentity)
		want   string
	}{
		{"healthy endpoint wrong model", func(g *RuntimeIdentity) { g.Model = "different-model" }, "different model or artifact"},
		{"wrong model digest", func(g *RuntimeIdentity) { g.ArtifactSHA256 = strings.Repeat("f", 64) }, "different model or artifact"},
		{"wrong runtime source", func(g *RuntimeIdentity) { g.RuntimeCommit = "other-commit" }, "runtime identity"},
		{"wrong executable digest", func(g *RuntimeIdentity) { g.RuntimeSHA256 = strings.Repeat("f", 64) }, "runtime identity"},
		{"unavailable readiness", func(g *RuntimeIdentity) { g.Ready = false }, "not ready"},
		{"missing process epoch", func(g *RuntimeIdentity) { g.ProcessIncarnation = "" }, "incarnation"},
		{"unknown placement", func(g *RuntimeIdentity) { g.Placement = "" }, "placement"},
		{"wrong slot count", func(g *RuntimeIdentity) { g.Slots = 2 }, "slot or context"},
		{"wrong context", func(g *RuntimeIdentity) { g.ContextTokens = 8192 }, "slot or context"},
		{"external endpoint", func(g *RuntimeIdentity) { g.Endpoint = "http://192.0.2.10:8080" }, "loopback"},
		{"different loopback endpoint", func(g *RuntimeIdentity) { g.Endpoint = "http://127.0.0.1:8081" }, "owner-allocated endpoint"},
		{"TLS or non-http endpoint", func(g *RuntimeIdentity) { g.Endpoint = "https://127.0.0.1:8080" }, "loopback HTTP"},
		{"endpoint path", func(g *RuntimeIdentity) { g.Endpoint = "http://127.0.0.1:8080/v1" }, "loopback HTTP"},
		{"no listening port", func(g *RuntimeIdentity) { g.Endpoint = "http://127.0.0.1" }, "port"},
		{"missing capacity claim", func(g *RuntimeIdentity) { g.CapacityClaimID = "" }, "capacity claim ID"},
		{"wrong capacity claim", func(g *RuntimeIdentity) { g.CapacityClaimID = "stale-claim" }, "different capacity claim"},
		{"missing lease receipt", func(g *RuntimeIdentity) { g.CapacityLeaseReceiptRef = "" }, "capacity lease lineage"},
		{"missing readiness receipt", func(g *RuntimeIdentity) { g.ReadinessReceiptSHA256 = "" }, "readiness lineage"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			candidate := got
			tt.mutate(&candidate)
			err := candidate.Validate(want)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Validate() error = %v, want substring %q", err, tt.want)
			}
		})
	}
}

func TestRuntimeIdentityRejectsInvalidExpectedArtifactPin(t *testing.T) {
	got, want := validIdentity()
	want.ArtifactSHA256 = "not-a-digest"
	if err := got.Validate(want); err == nil {
		t.Fatal("accepted malformed expected digest")
	}
}
