package skillscripts

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"

	"research-desk/internal/childresult"
)

// ReachReceiptOwner asks model_checks.py to verify child-submitted references
// against the exact frozen Research Model contract. The API never reimplements
// Reach command/results semantics.
type ReachReceiptOwner struct {
	Paths       Paths
	Runner      Runner
	ResearchDir string
}

const verifyChildReachReceiptsCode = `
import base64, json, runpy, sys
from pathlib import Path
module = runpy.run_path(sys.argv[1])
payload = json.load(sys.stdin)
contract = base64.b64decode(payload["contract_snapshot_base64"], validate=True).decode("utf-8")
rows = []
for item in payload["receipts"]:
    request = {**item, "contract_snapshot": contract,
               "contract_revision_sha256": payload["contract_revision_sha256"]}
    rows.append(module["verify_child_receipt"](Path(sys.argv[2]), request))
print(json.dumps({"schema": "research-desk.child-gate-receipts/v1", "receipts": rows}, sort_keys=True))
`

type reachReceiptWire struct {
	CheckID string `json:"check"`
	Target  string `json:"target"`
	Ref     string `json:"ref"`
	SHA256  string `json:"sha256"`
}

type reachReceiptRequest struct {
	ContractSnapshotBase64 string             `json:"contract_snapshot_base64"`
	ContractRevisionSHA256 string             `json:"contract_revision_sha256"`
	Receipts               []reachReceiptWire `json:"receipts"`
}

type reachReceiptResponse struct {
	Schema   string                                `json:"schema"`
	Receipts []childresult.GateReceiptVerification `json:"receipts"`
}

var lowerDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)

// VerifyChildReceipts performs one bounded owner call for the whole report.
// An unavailable script is an error; callers preserve all receipt states as
// unknown in that case.
func (r ReachReceiptOwner) VerifyChildReceipts(ctx context.Context, contract []byte, revision string, refs []childresult.GateReceiptRef) ([]childresult.GateReceiptVerification, error) {
	if len(contract) == 0 || !lowerDigest.MatchString(revision) {
		return nil, errors.New("frozen Research Model contract identity is unavailable")
	}
	runner, ok := r.Runner.(CodeRunner)
	if !ok {
		return nil, errors.New("Research Desk Python runner does not support owner-internal Reach verification")
	}
	payload := reachReceiptRequest{
		ContractSnapshotBase64: base64.StdEncoding.EncodeToString(contract),
		ContractRevisionSHA256: revision,
		Receipts:               make([]reachReceiptWire, 0, len(refs)),
	}
	for _, ref := range refs {
		payload.Receipts = append(payload.Receipts, reachReceiptWire{CheckID: ref.CheckID, Target: ref.Target, Ref: ref.Ref, SHA256: ref.SHA256})
	}
	input, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	script := filepath.Join(r.Paths.Coordination(), "scripts", "model_checks.py")
	result, err := runner.RunCode(ctx, verifyChildReachReceiptsCode, []string{script, r.ResearchDir}, input)
	if err != nil {
		return nil, err
	}
	var out reachReceiptResponse
	if err := json.Unmarshal(result.Stdout, &out); err != nil {
		return nil, fmt.Errorf("model_checks.py returned invalid child receipt verification JSON: %w", err)
	}
	if result.ExitCode != 0 || out.Schema != "research-desk.child-gate-receipts/v1" || len(out.Receipts) != len(refs) {
		return nil, errors.New("model_checks.py returned an incomplete child receipt verification result")
	}
	for index, row := range out.Receipts {
		ref := refs[index]
		if row.CheckID != ref.CheckID || row.Target != ref.Target || row.Ref != ref.Ref || row.SHA256 != ref.SHA256 {
			return nil, errors.New("model_checks.py child receipt result selector mismatch")
		}
		if row.State != childresult.StateVerified && row.State != childresult.StateUnknown && row.State != childresult.StateInvalid {
			return nil, errors.New("model_checks.py child receipt state is unsupported")
		}
		if row.State == childresult.StateVerified && (!lowerDigest.MatchString(row.ContractRevisionSHA256) || row.ContractRevisionSHA256 != revision || row.Result != "pass" && row.Result != "fail" || row.Value == nil || (*row.Value != 0 && *row.Value != 1) || (*row.Value == 1) != (row.Result == "pass") || row.MeasuredAt == "") {
			return nil, errors.New("model_checks.py verified receipt omits its exact revision or result")
		}
		if row.State != childresult.StateVerified && row.Reason == "" {
			return nil, errors.New("model_checks.py unverified receipt omits its reason")
		}
	}
	return out.Receipts, nil
}

// VerifyHandoff delegates evidence and packet identity checks to the model owner.
// Only a successful exit releases the consumer.
func (r ReachReceiptOwner) VerifyHandoff(ctx context.Context, commission, topic, ws, packetSHA256 string) error {
	if r.Runner == nil || r.Paths.Skills == "" || r.ResearchDir == "" || !lowerDigest.MatchString(packetSHA256) {
		return errors.New("handoff verifier or packet identity unavailable")
	}
	script := filepath.Join(r.Paths.Coordination(), "scripts", "model_checks.py")
	result, err := r.Runner.Run(ctx, script, []string{"verify-handoff", "--home", r.ResearchDir, "--commission", commission, "--topic", topic, "--ws", ws, "--packet-sha256", packetSHA256, "--json"}, nil)
	if err != nil {
		return err
	}
	var response struct {
		Ready        bool   `json:"ready"`
		PacketSHA256 string `json:"packet_sha256"`
	}
	if result.ExitCode != 0 || json.Unmarshal(result.Stdout, &response) != nil || !response.Ready || response.PacketSHA256 != packetSHA256 {
		return errors.New("handoff has not been verified")
	}
	return nil
}
