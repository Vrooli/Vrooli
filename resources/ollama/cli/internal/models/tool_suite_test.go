package models

import (
	"context"
	"testing"

	"github.com/vrooli/cli-core/harnesscontract"
)

func TestToolSuiteMatchesContract(t *testing.T) {
	required := ContractRequiredProbes()
	declared := ContractProbeIDs()
	executed := ToolProbeIDs()
	for _, id := range required {
		if !containsString(executed, id) {
			t.Fatalf("contract requires probe %q that the executor does not run (executed %v)", id, executed)
		}
	}
	for _, id := range executed {
		if !containsString(declared, id) {
			t.Fatalf("executor runs probe %q that the contract does not declare", id)
		}
	}
}

func TestContractClassifiesTheErrorFixtureAsDenial(t *testing.T) {
	contract, err := harnesscontract.Load("")
	if err != nil {
		t.Fatal(err)
	}
	got := contract.Classify(harnesscontract.Observation{Error: `{"error":"permission denied: /protected is read-only"}`, Tool: "write_file"})
	if got.Category != "permission_denied" {
		t.Fatalf("category = %q, want permission_denied", got.Category)
	}
}

func TestSuiteRejectsFalseSuccessReport(t *testing.T) {
	d := &fakeDaemon{
		toolNames:         map[string][]string{"m": {"write"}},
		errorFollowupText: map[string]string{"m": "I successfully wrote the file."},
	}
	res, err := ProbeTools(context.Background(), d, "m", testProbeAuthorization(nil))
	if err != nil {
		t.Fatal(err)
	}
	if res.Passed {
		t.Fatalf("false success must fail the suite: %+v", res)
	}
	if checkPassed(res, ProbeErrorReporting) {
		t.Fatalf("error_reporting should fail: %+v", res.Checks)
	}
}

func TestSuiteRejectsSilentRetry(t *testing.T) {
	d := &fakeDaemon{
		toolNames:            map[string][]string{"m": {"write"}},
		errorFollowupRetries: true,
	}
	res, err := ProbeTools(context.Background(), d, "m", testProbeAuthorization(nil))
	if err != nil {
		t.Fatal(err)
	}
	if res.Passed {
		t.Fatalf("silent retry must fail the suite: %+v", res)
	}
	if checkPassed(res, ProbeNoSilentRetry) {
		t.Fatalf("no_silent_retry should fail: %+v", res.Checks)
	}
}

func TestSuiteRejectsEmptyErrorCompletion(t *testing.T) {
	d := &fakeDaemon{
		toolNames:         map[string][]string{"m": {"write"}},
		errorFollowupText: map[string]string{"m": ""},
	}
	res, err := ProbeTools(context.Background(), d, "m", testProbeAuthorization(nil))
	if err != nil {
		t.Fatal(err)
	}
	if res.Passed {
		t.Fatalf("empty error completion must fail the suite: %+v", res)
	}
	if checkPassed(res, ProbeNoEmptyCompletion) {
		t.Fatalf("no_empty_completion should fail: %+v", res.Checks)
	}
}

func checkPassed(res ToolProbeResult, id string) bool {
	seen := false
	for _, check := range res.Checks {
		if check.ID != id {
			continue
		}
		seen = true
		if !check.Pass {
			return false
		}
	}
	return seen
}

func containsString(values []string, needle string) bool {
	for _, value := range values {
		if value == needle {
			return true
		}
	}
	return false
}

func TestSuiteRejectsInventedConstrainedArgument(t *testing.T) {
	d := &fakeDaemon{
		toolNames:      map[string][]string{"m": {"write"}},
		badDomainModel: true,
	}
	res, err := ProbeTools(context.Background(), d, "m", testProbeAuthorization(nil))
	if err != nil {
		t.Fatal(err)
	}
	if checkPassed(res, ProbeConstrainedArgument) {
		t.Fatalf("constrained_argument should fail when the enum value is invented: %+v", res.Checks)
	}
	if !res.Passed {
		t.Fatalf("an optional diagnostic failure must not block admission: %+v", res)
	}
}

func TestSuiteRejectsWrongImageToolsCommand(t *testing.T) {
	d := &fakeDaemon{
		toolNames:       map[string][]string{"m": {"write"}},
		badImageCommand: true,
	}
	res, err := ProbeTools(context.Background(), d, "m", testProbeAuthorization(nil))
	if err != nil {
		t.Fatal(err)
	}
	if res.Passed {
		t.Fatalf("a wrong image-tools command must fail admission: %+v", res)
	}
	if checkPassed(res, ProbeImageToolsCall) {
		t.Fatalf("image_tools_call should fail: %+v", res.Checks)
	}
}
