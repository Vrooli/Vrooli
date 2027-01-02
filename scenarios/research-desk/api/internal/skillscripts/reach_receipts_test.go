package skillscripts

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"research-desk/internal/childresult"
)

type reachReceiptCodeRunner struct {
	result Result
	code   string
	args   []string
	stdin  []byte
}

func (r *reachReceiptCodeRunner) Run(context.Context, string, []string, []byte) (Result, error) {
	return Result{}, nil
}

func (r *reachReceiptCodeRunner) RunCode(_ context.Context, code string, args []string, stdin []byte) (Result, error) {
	r.code, r.args, r.stdin = code, args, append([]byte(nil), stdin...)
	return r.result, nil
}

func TestReachReceiptOwnerDelegatesToModelChecksAndRetainsExactSelector(t *testing.T) {
	const revision = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	const digest = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	ref := childresult.GateReceiptRef{CheckID: "gate", Target: "target-a", Ref: "/research/topics/topic/model/receipts/gate.json", SHA256: digest}
	runner := &reachReceiptCodeRunner{result: Result{Stdout: []byte(`{"schema":"research-desk.child-gate-receipts/v1","receipts":[{"check":"gate","target":"target-a","ref":"/research/topics/topic/model/receipts/gate.json","sha256":"` + digest + `","state":"verified","result":"pass","value":1,"measured_at":"2026-12-08T00:00:00Z","contract_revision_sha256":"` + revision + `"}]}`)}}
	owner := ReachReceiptOwner{Paths: Paths{Skills: "/repo/scenarios/research-desk/skills"}, Runner: runner, ResearchDir: "/research"}
	contract := []byte(`{"schema":"research-desk.result-contract/v1"}`)
	checks, err := owner.VerifyChildReceipts(context.Background(), contract, revision, []childresult.GateReceiptRef{ref})
	if err != nil || len(checks) != 1 || checks[0].State != childresult.StateVerified || checks[0].Result != "pass" {
		t.Fatalf("owner verification = %+v, %v", checks, err)
	}
	var request reachReceiptRequest
	if err := json.Unmarshal(runner.stdin, &request); err != nil {
		t.Fatal(err)
	}
	decoded, err := base64.StdEncoding.DecodeString(request.ContractSnapshotBase64)
	if err != nil || string(decoded) != string(contract) || request.ContractRevisionSHA256 != revision || len(request.Receipts) != 1 || request.Receipts[0].Ref != ref.Ref {
		t.Fatalf("owner input did not retain exact frozen contract and receipt selector: %+v %v", request, err)
	}
	if len(runner.args) != 2 || runner.args[0] != "/repo/scenarios/research-desk/skills/research-coordination/scripts/model_checks.py" || runner.args[1] != "/research" {
		t.Fatalf("owner script invocation = %v", runner.args)
	}
}

func TestReachReceiptOwnerRefusesMismatchedOwnerResultSelectors(t *testing.T) {
	const digest = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const revision = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	ref := childresult.GateReceiptRef{CheckID: "gate", Target: "target-a", Ref: "/research/topics/topic/model/receipts/gate.json", SHA256: digest}
	runner := &reachReceiptCodeRunner{result: Result{Stdout: []byte(`{"schema":"research-desk.child-gate-receipts/v1","receipts":[{"check":"different","target":"target-a","ref":"/research/topics/topic/model/receipts/gate.json","sha256":"` + digest + `","state":"unknown"}]}`)}}
	owner := ReachReceiptOwner{Paths: Paths{Skills: "/repo/scenarios/research-desk/skills"}, Runner: runner, ResearchDir: "/research"}
	if _, err := owner.VerifyChildReceipts(context.Background(), []byte(`{}`), revision, []childresult.GateReceiptRef{ref}); err == nil {
		t.Fatal("owner accepted a result for a different child receipt selector")
	}
}

func TestVerifyHandoff(t *testing.T) {
	hash := strings.Repeat("b", 64)
	ready := []byte(`{"ready":true,"packet_sha256":"` + hash + `"}`)
	runner := &episodeRunner{}
	owner := ReachReceiptOwner{Paths: Paths{Skills: "/skills"}, ResearchDir: "/research", Runner: runner}
	for i, result := range []Result{{Stdout: ready}, {Stdout: ready, ExitCode: 1}, {Stdout: []byte(`{"ready":true}`)}, {Stdout: []byte(`{"ready":false}`)}, {}} {
		runner.result = result
		err := owner.VerifyHandoff(context.Background(), "window", "a", "A2", hash)
		if (err == nil) != (i == 0) {
			t.Fatalf("result %d error %v", i, err)
		}
		if !slices.Equal(runner.args, []string{"verify-handoff", "--home", "/research", "--commission", "window", "--topic", "a", "--ws", "A2", "--packet-sha256", hash, "--json"}) {
			t.Fatalf("wrong selectors %v", runner.args)
		}
	}
}
