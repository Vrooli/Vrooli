package forge

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/packages/modelvariant/serving"
)

func TestServeVerifyCommandRefusesDrift(t *testing.T) {
	dir := t.TempDir()
	policyPath := filepath.Join(dir, "model-policy.json")
	candidatePath := filepath.Join(dir, "candidate-policy.json")
	planPath := filepath.Join(dir, "serving-plan.json")
	original := []byte(`{"schema_version":1,"roles":{"code.local":{"model":"old"}},"models":{"old":{}}}`)
	candidate := []byte(`{"schema_version":1,"roles":{"code.local":{"model":"model-x"}},"models":{"model-x":{"artifact_sha256":"` + strings.Repeat("a", 64) + `"}}}`)
	if err := os.WriteFile(policyPath, original, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(candidatePath, candidate, 0o600); err != nil {
		t.Fatal(err)
	}
	plan := serving.Plan{
		Schema: serving.Schema, Target: serving.TargetLlamaCPP, Role: "code.local", ModelID: "model-x",
		VariantID: "variant-1", PolicyPath: policyPath, CandidatePath: candidatePath,
		BackupPath:   filepath.Join(dir, "backup", "model-policy.json"),
		BeforeSHA256: digestHex(original), CandidateSHA256: digestHex(candidate), ArtifactSHA256: strings.Repeat("a", 64),
	}
	if err := os.MkdirAll(filepath.Dir(plan.BackupPath), 0o700); err != nil {
		t.Fatal(err)
	}
	writeTestJSON(t, planPath, plan)

	var out, errOut bytes.Buffer
	deps := defaultDeps(func(string) string { return "" }, &out, &errOut)
	if err := runVariantsServeVerify(deps, []string{"--plan", planPath, "--json"}); err != nil {
		t.Fatalf("serve-verify: %v\n%s", err, errOut.String())
	}
	if !strings.Contains(out.String(), `"ready": true`) {
		t.Fatalf("serve-verify output = %s", out.String())
	}
	if err := os.WriteFile(policyPath, []byte(`{"roles":{},"models":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runVariantsServeVerify(deps, []string{"--plan", planPath, "--json"}); err == nil || !strings.Contains(err.Error(), "not ready") {
		t.Fatalf("drifted verify error = %v", err)
	}
}

func digestHex(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}
