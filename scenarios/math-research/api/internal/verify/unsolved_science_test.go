package verify

import (
	"context"
	"os/exec"
	"strings"
	"testing"
)

func TestCSSCandidateInput(t *testing.T) {
	const valid = `{"H_X":[[0,1]],"H_Z":[[0,1]],"claimed_distance":null,"max_weight_limit":6,"name":"control"}`
	if err := validateCSSCandidate([]byte(valid)); err != nil {
		t.Fatal(err)
	}
	for _, malformed := range []string{
		`{"H_X":[[2]],"H_Z":[[0]]}`,
		`{"H_X":[[null]],"H_Z":[[0]]}`,
		`{"H_X":[[1.0]],"H_Z":[[0]]}`,
		`{"H_X":[["1"]],"H_Z":[[0]]}`,
		`{"H_X":[[true]],"H_Z":[[0]]}`,
		`{"H_X":[[1,0]],"H_Z":[[0],[1,0]]}`,
		`{"H_X":[[1]],"H_Z":[[0]],"claimed_distance":0}`,
		`{"H_X":[[1]],"H_Z":[[0]],"max_weight_limit":"6"}`,
	} {
		if err := validateCSSCandidate([]byte(malformed)); err == nil {
			t.Errorf("accepted invalid candidate %s", malformed)
		}
	}
	if _, err := CheckUnsolvedScienceCandidate(t.Context(), UnsolvedSciencePHYS0001, []byte(valid), []byte("print('{}')")); err == nil || !strings.Contains(err.Error(), PHYS0001VerifierSHA256) {
		t.Fatalf("unregistered checker was not rejected before launch: %v", err)
	}
}

func TestCandidateReportRequiresMatchingExitAndVerdict(t *testing.T) {
	_, rejected := exec.Command("false").Output()
	for _, test := range []struct {
		report string
		err    error
		want   string
	}{
		{`{"problem_id":"PHYS-0001","verified":true,"meets_spec_targets":false}`, nil, "verified"},
		{`{"problem_id":"PHYS-0001","verified":false,"commutation_violations":1}`, rejected, "rejected"},
		{`{"problem_id":"PHYS-0001","verified":false}`, nil, ""},
		{`{"problem_id":"PHYS-0001","verified":true}`, rejected, ""},
		{`{"problem_id":"PHYS-0001","verified":false}`, context.DeadlineExceeded, ""},
		{`{"problem_id":"PHYS-0001"}`, nil, ""},
	} {
		_, got, err := candidateReport(test.report, test.err)
		if got != test.want || (err != nil) != (test.want == "") {
			t.Errorf("candidateReport(%s, %v) = %q, %v; want %q", test.report, test.err, got, err, test.want)
		}
	}
}
