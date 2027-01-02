package releases

import (
	"bytes"
	"os/exec"
	"testing"
)

// Exercise the shipped program with owner-shaped responses, without making a
// release mutation. Program Runtime projects singular protobuf fields as meta.
func TestRecoveryProgramChecksOwnerReceipt(t *testing.T) {
	const probe = `
import json, runpy, sys

class Handle:
    def __init__(self, meta): self.value = meta
    def meta(self): return self.value

class Program:
    def report(self, envelope): print(json.dumps(envelope))
    def __init__(self): self.calls = []
    def inputs(self): return {"review_key":"review", "release_id":"release", "candidate_id":"candidate", "destination_revision_id":"destination", "action":"halt", "execute":True, "confirmation":"halt release", "dry_run_reference":"preview"}
    def fail(self, status, klass, detail, where):
        envelope = self.env["envelope"]
        envelope["status"] = status
        envelope["errors"].append({"class":klass, "detail":str(detail), "where":where})
        return "report"
    def run(self, states, state):
        self.env = states[state].__globals__
        while state: state = states[state]()

class Review:
    def get(self, **kwargs): return Handle({"reviewKey":"review","status":"approved"})

class Releases:
    def __init__(self, receipt): self.receipt = receipt; self.calls = []
    def recover(self, **kwargs):
        self.calls.append(kwargs)
        if kwargs["dry_run"]:
            preview = dict(self.receipt, dryRun=True, outcome="preview")
            if sys.argv[2] == "preview-mismatch": preview["candidateId"] = "other"
            if sys.argv[2] == "stale": preview["previewRef"] = "changed"
            return Handle({"releaseId":"release", "dryRun":True, "receipt":preview})
        actual = dict(self.receipt)
        if sys.argv[2] == "mismatch": actual["candidateId"] = "other"
        if sys.argv[2] == "different-deployment": actual["deploymentId"] = "other"
        if sys.argv[2] == "wrong-outcome": actual["outcome"] = "withdrawn"
        if sys.argv[2] == "dry": actual["dryRun"] = True
        if sys.argv[2] == "different-preview": actual["previewRef"] = "different"
        return Handle({"releaseId":"release", "receipt":actual})

class Deployment:
    def __init__(self, receipt): self.readiness_reviews = Review(); self.releases = Releases(receipt)

receipt = {"releaseId":"release", "candidateId":"candidate", "destinationRevisionId":"destination", "deploymentId":"deployment", "action":"halt", "outcome":"halted", "externalReceipt":"owner-1"}
receipt["observedAt"] = "2026-12-24T00:00:00Z"
program = Program()
if sys.argv[2] in ("cloud", "different-preview", "stale"):
    receipt.update(action="rollback", outcome="rolled_back", previewRef="preview")
    args = dict(program.inputs(), action="rollback", confirmation="rollback release", data_compatibility="compatible", idempotency_key="same-key")
    program.inputs = lambda: args
deployment = Deployment(receipt)
runpy.run_path(sys.argv[1], init_globals={"program":program, "deployment_manager":deployment})
assert deployment.releases.calls[0]["_confirm"] is True and deployment.releases.calls[0]["dry_run"] is True
assert len(deployment.releases.calls) == (1 if sys.argv[2] in ("preview-mismatch", "stale") else 2)
if sys.argv[2] == "cloud":
    preview, effect = deployment.releases.calls
    assert effect["preview_ref"]=="preview" and effect["dry_run"] is False
    assert preview["idempotency_key"]==effect["idempotency_key"]=="same-key"
`
	for _, tc := range []struct {
		name   string
		status string
	}{
		{name: "valid", status: `"outcome": "halted"`},
		{name: "cloud", status: `"outcome": "rolled_back"`},
		{name: "different-preview", status: `"class": "ambiguous_response"`},
		{name: "different-deployment", status: `"class": "ambiguous_response"`},
		{name: "stale", status: `"status": "refused"`},
		{name: "dry", status: `"class": "ambiguous_response"`},
		{name: "wrong-outcome", status: `"class": "ambiguous_response"`},
		{name: "mismatch", status: `"class": "ambiguous_response"`},
		{name: "preview-mismatch", status: `"class": "ambiguous_response"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := exec.Command("python3", "-c", probe, "../../.vrooli/program-runtime/release-recover.py", tc.name).CombinedOutput()
			if err != nil {
				t.Fatalf("program probe: %v\n%s", err, out)
			}
			if !bytes.Contains(out, []byte(tc.status)) {
				t.Fatalf("program output %s does not contain %s", out, tc.status)
			}
		})
	}
}

// Exercise the declared inputs and typed binding outcomes without a human
// credential. The live test principal cannot exercise successful writes.
func TestReadinessProgramDecisions(t *testing.T) {
	const probe = `
import json, pathlib, runpy, sys, types
source = pathlib.Path(sys.argv[1])
contract = json.loads(source.with_suffix(".json").read_text())
class RemoteError(Exception):
    def __init__(self, code):
        self.http_status = code
        super().__init__("private owner detail")
class Program:
    RemoteError = RemoteError
    def __init__(self, inputs): self.args = inputs
    def inputs(self): return self.args
    def report(self, envelope): self.result = envelope
    def fail(self, status, klass, detail, where):
        envelope = self.env["envelope"]
        envelope["status"] = status
        envelope["errors"].append({"class":klass, "detail":str(detail), "where":where})
        return "report"
    def fail_exception(self, exc, where):
        return self.fail("failed", "remote_error", str(exc), where)
    def run(self, states, state):
        self.env = states[state].__globals__
        while state: state = states[state]()
class Review:
    def __init__(self, code): self.code, self.calls = code, []
    def prepare(self, **kwargs):
        self.calls.append(kwargs)
        if self.code: raise RemoteError(self.code)
        return types.SimpleNamespace(meta=lambda:{"reviewKey":"key","status":"pending","goalRef":"goal"}, count=lambda:24, head=lambda n:list(range(n)))
def exercise(inputs, code):
    owner, program = Review(code), Program(inputs)
    runpy.run_path(str(source), init_globals={"program":program, "deployment_manager":types.SimpleNamespace(readiness_reviews=owner)})
    return program.result, owner.calls

for fixture in contract["fixtures"]:
    args = fixture["inputs"]
    if "admission_error" in fixture["expect"]:
        assert fixture["expect"]["admission_error"] == "invalid_argument"
        assert any(spec.get("required") and key not in args for key, spec in contract["inputs"].items())
        continue
    result, calls = exercise(dict(args, targets=[1]), 0)
    assert not calls and result["errors"][0]["detail"] == "targets must be an array of strings"
    for code in (401,403,400,500,0):
        result, calls = exercise(args,code)
        assert len(calls)==1 and calls[0]["targets"] == (args.get("targets") or [args["target"]])
        assert calls[0]["authorization_epoch"] == args.get("authorization_epoch",0)
        if code in (401,403):
            assert result["status"]=="refused" and result["errors"][0]["class"]=="no_grant"
            assert "private owner detail" not in json.dumps(result)
        elif code:
            assert result["status"]=="failed" and result["errors"][0]["class"]=="remote_error"
        else:
            assert result["status"]=="ok" and result["signals"]["unresolved"]==24
            assert len(result["signals"]["findings"])==20
`
	out, err := exec.Command("python3", "-c", probe, "../../.vrooli/program-runtime/readiness-review.py").CombinedOutput()
	if err != nil {
		t.Fatalf("readiness program: %v\n%s", err, out)
	}
}

func TestPreflightBindsApprovalToReviewAndPolicy(t *testing.T) {
	const probe = `
import runpy, sys, types
class Program:
    def inputs(self): return {"review_key":"review"}
    def report(self, envelope): self.result = envelope
    def fail(self,status,klass,detail,where):
        self.env["envelope"]["status"]=status
        return "report"
    def run(self,states,state):
        self.env=states[state].__globals__
        while state: state=states[state]()
def evaluate(key="review", status="approved", version=2, policy=2, matches=True):
    review=types.SimpleNamespace(meta=lambda:{"reviewKey":key,"status":status,"identity":{"policyVersion":version}},count=lambda:0,head=lambda n:[])
    projection=types.SimpleNamespace(head=lambda n:[{"policyVersion":policy,"matches":matches}])
    owner=types.SimpleNamespace(get=lambda **kwargs:review,policy_check=lambda:projection)
    program=Program()
    runpy.run_path(sys.argv[1],init_globals={"program":program,"deployment_manager":types.SimpleNamespace(readiness_reviews=owner),"gather":lambda *ops:[op() for op in ops]})
    return program.result
assert evaluate()["signals"]["ready"] is True
for result in (evaluate(key="other"),evaluate(status="blocked"),evaluate(version=1),evaluate(version=None,policy=None),evaluate(matches="false"),evaluate(matches=False)):
    assert result["signals"]["ready"] is False and result["status"] in ("refused","failed")
`
	if out, err := exec.Command("python3", "-c", probe, "../../.vrooli/program-runtime/release-preflight.py").CombinedOutput(); err != nil {
		t.Fatalf("preflight: %v\n%s", err, out)
	}
}
