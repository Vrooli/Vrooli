package conformance

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

type modelEvalRoundTripper func(*http.Request) (*http.Response, error)

func (f modelEvalRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDefaultModelEvalWiringInstallsOwnerExecutor(t *testing.T) {
	deps := withDefaultModelEvalSource(Deps{})
	if _, ok := deps.ModelEvalExecutor.(*DiscoveredAgentManagerModelEvalExecutor); !ok {
		t.Fatalf("default model-eval executor = %T", deps.ModelEvalExecutor)
	}
}

func ownerReceiptResponse(t *testing.T, status string, receipt agentManagerModelEvalReceipt) []byte {
	t.Helper()
	unsigned := receipt
	unsigned.ReceiptBytes, unsigned.ReceiptSHA256 = 0, ""
	data, err := json.Marshal(unsigned)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(data)
	receipt.ReceiptSHA256 = hex.EncodeToString(digest[:])
	for i := 0; i < 4; i++ {
		data, err = json.Marshal(receipt)
		if err != nil {
			t.Fatal(err)
		}
		if receipt.ReceiptBytes == int64(len(data)) {
			break
		}
		receipt.ReceiptBytes = int64(len(data))
	}
	data, err = json.Marshal(agentManagerModelEvalResponse{State: status, Receipt: &receipt})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestAgentManagerModelEvalExecutorForwardsOnlyDecisionAndPreservesMetadataReceipt(t *testing.T) {
	cases := []agentManagerModelEvalCaseReceipt{{
		SourceEventID: "11111111-1111-1111-1111-111111111111", SourceRunID: "22222222-2222-2222-2222-222222222222",
		SourceSequence: 3, EventTimestamp: "2026-11-15T03:00:00Z", RequestID: "request",
		TaskRole: "task", PolicyRole: "chat.default", Consumer: "agent-manager",
		EffectiveModel: "installed", Locality: "local", LatencyMillis: 12, RightsResult: "allowed",
		CapacityClaimID: "claim", RequiredBytes: agentManagerMinClaimBytes, GrantedBytes: agentManagerMinClaimBytes,
		Status: "succeeded",
	}}
	caseSetDigest, err := ownerCaseSetDigest(cases)
	if err != nil {
		t.Fatal(err)
	}
	wireReceipt := agentManagerModelEvalReceipt{
		DecisionID: agentManagerModelEvalID, DecisionScope: agentManagerModelEvalScope,
		CaseSetSHA256: caseSetDigest, Denominator: 1, Succeeded: 1,
		EffectiveModel: "installed", DiskFreeBefore: agentManagerMinDiskBytes,
		DiskFreeAfter: agentManagerMinDiskBytes, ArtifactHashBefore: strings.Repeat("b", 64),
		ArtifactHashAfter: strings.Repeat("c", 64),
		Cases:             cases,
	}
	client := &http.Client{Transport: modelEvalRoundTripper(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodPost || r.URL.Path != agentManagerModelEvalPath {
			return nil, fmt.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		if got, want := string(body), `{"decision_id":"LM2-INFERENCE-ADMISSION-20261116","max_cases":20}`; got != want {
			return nil, fmt.Errorf("request body = %s, want %s", got, want)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(ownerReceiptResponse(t, "succeeded", wireReceipt)))}, nil
	})}
	executor := &DiscoveredAgentManagerModelEvalExecutor{HTTPClient: client, ResolveURL: func(context.Context) (string, error) { return "http://agent-manager.invalid", nil }}
	receipt, err := executor.ExecuteAgentManagerModelEval(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if receipt.DecisionID != agentManagerModelEvalID || receipt.DecisionScope != agentManagerModelEvalScope || receipt.Denominator != 1 || receipt.DiskFreeBytesBefore != agentManagerMinDiskBytes {
		t.Fatalf("receipt top-level metadata = %+v", receipt)
	}
	if len(receipt.Cases) != 1 || receipt.Cases[0].SourceSequence != 3 || receipt.Cases[0].CapacityGrantedBytes != agentManagerMinClaimBytes || receipt.Cases[0].Locality != "local" {
		t.Fatalf("receipt case metadata = %+v", receipt.Cases)
	}
}

func TestAgentManagerModelEvalExecutorReturnsRefusalReceiptWithoutSensitiveBody(t *testing.T) {
	cases := []agentManagerModelEvalCaseReceipt{{
		SourceEventID: "11111111-1111-1111-1111-111111111111", SourceRunID: "22222222-2222-2222-2222-222222222222",
		SourceSequence: 3, EventTimestamp: "2026-11-15T03:00:00Z", RequestID: "request",
		TaskRole: "task", PolicyRole: "chat.default", Consumer: "agent-manager",
		Status: "refused", RightsResult: "unknown", FailureCode: "prompt_output_non_persistence_unproven",
	}}
	caseSetDigest, err := ownerCaseSetDigest(cases)
	if err != nil {
		t.Fatal(err)
	}
	wireReceipt := agentManagerModelEvalReceipt{
		DecisionID: agentManagerModelEvalID, DecisionScope: agentManagerModelEvalScope,
		CaseSetSHA256: caseSetDigest, Denominator: 1, Refused: 1, Cases: cases,
	}
	client := &http.Client{Transport: modelEvalRoundTripper(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusPreconditionFailed, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(ownerReceiptResponse(t, "refused", wireReceipt)))}, nil
	})}
	executor := &DiscoveredAgentManagerModelEvalExecutor{HTTPClient: client, ResolveURL: func(context.Context) (string, error) { return "http://agent-manager.invalid", nil }}
	receipt, err := executor.ExecuteAgentManagerModelEval(context.Background())
	if err == nil || strings.Contains(err.Error(), "prompt") || receipt.Denominator != 1 || receipt.Refused != 1 || len(receipt.Cases) != 1 {
		t.Fatalf("refusal result receipt=%+v err=%v", receipt, err)
	}
}

func TestAgentManagerModelEvalReceiptRejectsTamperedBodyAndCaseSet(t *testing.T) {
	cases := []agentManagerModelEvalCaseReceipt{{
		SourceEventID: "11111111-1111-1111-1111-111111111111", SourceRunID: "22222222-2222-2222-2222-222222222222",
		SourceSequence: 3, EventTimestamp: "2026-11-15T03:00:00Z", RequestID: "request",
		TaskRole: "task", PolicyRole: "chat.default", Consumer: "agent-manager",
		EffectiveModel: "installed", Locality: "local", RightsResult: "allowed",
		CapacityClaimID: "claim", RequiredBytes: agentManagerMinClaimBytes, GrantedBytes: agentManagerMinClaimBytes,
		Status: "succeeded",
	}}
	caseSetDigest, err := ownerCaseSetDigest(cases)
	if err != nil {
		t.Fatal(err)
	}
	valid := agentManagerModelEvalReceipt{
		DecisionID: agentManagerModelEvalID, DecisionScope: agentManagerModelEvalScope,
		CaseSetSHA256: caseSetDigest, Denominator: 1, Succeeded: 1, EffectiveModel: "installed",
		DiskFreeBefore: agentManagerMinDiskBytes, DiskFreeAfter: agentManagerMinDiskBytes,
		ArtifactHashBefore: strings.Repeat("a", 64), ArtifactHashAfter: strings.Repeat("b", 64), Cases: cases,
	}
	encoded := ownerReceiptResponse(t, "succeeded", valid)
	var response agentManagerModelEvalResponse
	if err := json.Unmarshal(encoded, &response); err != nil || response.Receipt == nil {
		t.Fatalf("decode fixture receipt: receipt=%v err=%v", response.Receipt, err)
	}
	if err := validateAgentManagerModelEvalReceipt(*response.Receipt, response.State); err != nil {
		t.Fatalf("valid owner receipt rejected: %v", err)
	}

	mutations := map[string]func(*agentManagerModelEvalReceipt){
		"body length": func(r *agentManagerModelEvalReceipt) { r.ReceiptBytes++ },
		"body digest": func(r *agentManagerModelEvalReceipt) { r.ReceiptSHA256 = strings.Repeat("0", 64) },
		"case set":    func(r *agentManagerModelEvalReceipt) { r.CaseSetSHA256 = strings.Repeat("0", 64) },
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			receipt := *response.Receipt
			mutate(&receipt)
			if err := validateAgentManagerModelEvalReceipt(receipt, response.State); err == nil {
				t.Fatal("tampered owner receipt was accepted")
			}
		})
	}
}

// The owner receipt proves capacity by the bytes the gateway admitted for a
// case it marked succeeded, which it does only on a fit verdict. A claim id is
// the resident's, so a model that was not yet loaded has none.
func TestAgentManagerModelEvalReceiptAdmitsCapacityWithoutAClaimID(t *testing.T) {
	succeeded := func(mutate func(*agentManagerModelEvalCaseReceipt)) error {
		cases := []agentManagerModelEvalCaseReceipt{{
			SourceEventID: "11111111-1111-1111-1111-111111111111", SourceRunID: "22222222-2222-2222-2222-222222222222",
			SourceSequence: 3, EventTimestamp: "2026-11-15T03:00:00Z", RequestID: "request",
			TaskRole: "task", PolicyRole: "chat.default", Consumer: "agent-manager",
			EffectiveModel: "installed", Locality: "local", RightsResult: "allowed",
			RequiredBytes: agentManagerMinClaimBytes, GrantedBytes: agentManagerMinClaimBytes, Status: "succeeded",
		}}
		mutate(&cases[0])
		digest, err := ownerCaseSetDigest(cases)
		if err != nil {
			t.Fatal(err)
		}
		receipt := agentManagerModelEvalReceipt{
			DecisionID: agentManagerModelEvalID, DecisionScope: agentManagerModelEvalScope,
			CaseSetSHA256: digest, Denominator: 1, Succeeded: 1, EffectiveModel: "installed",
			DiskFreeBefore: agentManagerMinDiskBytes, DiskFreeAfter: agentManagerMinDiskBytes,
			ArtifactHashBefore: strings.Repeat("a", 64), ArtifactHashAfter: strings.Repeat("b", 64), Cases: cases,
		}
		var response agentManagerModelEvalResponse
		if err := json.Unmarshal(ownerReceiptResponse(t, "succeeded", receipt), &response); err != nil || response.Receipt == nil {
			t.Fatalf("decode fixture receipt: %v", err)
		}
		return validateAgentManagerModelEvalReceipt(*response.Receipt, response.State)
	}
	for _, claimID := range []string{"", "claim-resident"} {
		if err := succeeded(func(c *agentManagerModelEvalCaseReceipt) { c.CapacityClaimID = claimID }); err != nil {
			t.Fatalf("claim id %q: %v", claimID, err)
		}
	}
	for name, mutate := range map[string]func(*agentManagerModelEvalCaseReceipt){
		"required below the floor": func(c *agentManagerModelEvalCaseReceipt) { c.RequiredBytes = agentManagerMinClaimBytes - 1 },
		"granted below the floor":  func(c *agentManagerModelEvalCaseReceipt) { c.GrantedBytes = agentManagerMinClaimBytes - 1 },
		"no bytes":                 func(c *agentManagerModelEvalCaseReceipt) { c.RequiredBytes, c.GrantedBytes = 0, 0 },
		"remote route":             func(c *agentManagerModelEvalCaseReceipt) { c.Locality = "remote" },
	} {
		if err := succeeded(mutate); err == nil {
			t.Fatalf("%s: a succeeded case without capacity proof was accepted", name)
		}
	}
}
