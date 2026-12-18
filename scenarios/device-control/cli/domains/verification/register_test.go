package verification

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	contract "github.com/vrooli/vrooli/scenarios/device-control/verification"
)

func TestWebsiteExitAndGetPreserveFailureEvidence(t *testing.T) {
	for _, machine := range []bool{false, true} {
		for _, verify := range []bool{false, true} {
			var output bytes.Buffer
			ctx := cliapp.NewTestRunContext(cliapp.TestRunContextOptions{JSON: machine, Stdout: &output})
			report := contract.Report{ID: "test-id", Status: contract.Failed, Reason: "product_defect",
				Checks: []contract.Check{{Name: "layout", Viewport: "mobile", Status: contract.Failed, Detail: "28px overflow"}}}
			count := 0
			op := reportHandler(func(cliapp.OperationContext) (contract.Report, error) { count++; return report, nil }, verify)
			err := op.Run(ctx)
			if (err != nil) != verify || count != 1 || !strings.Contains(output.String(), "28px overflow") {
				t.Fatalf("verify %t JSON %t, %v, %q", verify, machine, err, output.String())
			}
			if machine && !json.Valid(output.Bytes()) {
				t.Fatal("diagnostic polluted JSON")
			}
		}
	}
}

func TestSavedEvidenceNeverOverwrites(t *testing.T) {
	file := filepath.Join(t.TempDir(), "mobile.jpg")
	e := contract.Evidence{Viewport: "mobile", SHA256: "fixture"}
	result, err := saveNew(file, e, []byte("first"))
	if err != nil || result.Bytes != 5 {
		t.Fatal(err)
	}
	if _, err := saveNew(file, e, []byte("second")); !errors.Is(err, os.ErrExist) {
		t.Fatal("overwritten")
	}
	data, err := os.ReadFile(file)
	if err != nil || string(data) != "first" {
		t.Fatal("original changed")
	}
	if stat, err := os.Stat(file); err != nil || stat.Mode().Perm()&0077 != 0 {
		t.Fatal("screenshot is not private")
	}
}

func TestRecoveryHintsFollowSelectedInstance(t *testing.T) {
	t.Setenv("VROOLI_VARIANT", "staging")
	t.Setenv("VROOLI_VARIANT_DEPENDENCIES", "device-control")
	var out bytes.Buffer
	ctx := cliapp.NewTestRunContext(cliapp.TestRunContextOptions{Stdout: &out})
	if err := renderReport(ctx, contract.Report{ID: "test", Status: contract.Running}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "device-control --instance 'staging' verify get test") {
		t.Fatal(out.String())
	}
}
