package adapters

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	a "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/adapters"
	api "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/adapters/adapters_v1connect"
	jobs "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs"
	japi "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs/jobs_v1connect"

	"image-tools/cli/internal/testutil/clitest"
)

func TestAdapterCommands(t *testing.T) {
	item := &a.Adapter{Id: "blue", Name: "Blue", Enabled: true, Custom: true, Ready: true, Kind: "lora", Architecture: "sdxl", Preprocessor: "depth", ScaleRange: &a.ScaleRange{Max: 2}, CapabilityLabels: &a.CapabilityLabels{License: "sample", CommercialUse: a.CommercialUse_COMMERCIAL_USE_NO}, Pending: "check"}
	clitest.RPC(t, Register, "list --kind lora --architecture sdxl", api.AdaptersServiceListAdaptersProcedure, &a.ListAdaptersRequest{Architecture: "sdxl", Kind: "lora"}, &a.ListAdaptersResponse{Adapters: []*a.Adapter{item}}, "ready", "blue", "custom")
	clitest.RPC(t, Register, "get blue", api.AdaptersServiceGetAdapterProcedure, &a.GetAdapterRequest{Id: "blue"}, &a.GetAdapterResponse{Adapter: item}, "depth", "max=2", "commercial_use=no", "check")
	clitest.RPC(t, Register, "compatible --model light --architecture sdxl", api.AdaptersServiceListCompatibleAdaptersProcedure, &a.ListCompatibleAdaptersRequest{ModelId: "light", Architecture: "sdxl"}, &a.ListCompatibleAdaptersResponse{Adapters: []*a.Adapter{item}, Architecture: "sdxl"}, "blue", "sdxl")
	clitest.RPC(t, Register, "enable blue --disable", api.AdaptersServiceSetAdapterEnabledProcedure, &a.SetAdapterEnabledRequest{Id: "blue"}, &a.SetAdapterEnabledResponse{Adapter: &a.Adapter{Id: "blue"}}, "Disabled adapter blue")
	clitest.RPC(t, Register, "doctor", api.AdaptersServiceDoctorCatalogProcedure, &a.DoctorCatalogRequest{}, &a.DoctorCatalogResponse{Ok: true}, "no findings")
	clitest.RPC(t, Register, "install blue", api.AdaptersServiceInstallAdapterProcedure, &a.InstallAdapterRequest{Id: "blue"}, &a.InstallAdapterResponse{AlreadyInstalled: true}, "already installed")
	clitest.RPC(t, Register, "remove blue", api.AdaptersServiceRemoveAdapterProcedure, &a.RemoveAdapterRequest{Id: "blue"}, &a.RemoveAdapterResponse{}, "no installed weights")
	clitest.RPC(t, Register, "inspect /sample", api.AdaptersServiceInspectAdapterSourceProcedure, &a.InspectAdapterSourceRequest{Source: "/sample"}, &a.InspectAdapterSourceResponse{Proposed: item, Architecture: &a.ArchitectureInference{Confidence: "none"}}, "blue", "confirm kind")
	clitest.RPC(t, Register, "import /sample --id blue --name Blue --kind lora --preprocessor depth --architecture sdxl", api.AdaptersServiceImportAdapterProcedure, &a.ImportAdapterRequest{Source: "/sample", Id: "blue", Name: "Blue", Kind: "lora", Preprocessor: "depth", Architecture: "sdxl"}, &a.ImportAdapterResponse{Adapter: item, JobId: "i2"}, "Registered blue", "i2")
}
func TestAdapterErrors(t *testing.T) {
	t.Run("missing install job", func(t *testing.T) {
		m := http.NewServeMux()
		clitest.Unary(t, m, api.AdaptersServiceInstallAdapterProcedure, &a.InstallAdapterRequest{Id: "blue"}, &a.InstallAdapterResponse{})
		clitest.Check(t, Register, m, "install blue --wait", "no install job")
	})
	t.Run("fail after rendering findings", func(t *testing.T) {
		m := http.NewServeMux()
		clitest.Unary(t, m, api.AdaptersServiceDoctorCatalogProcedure, &a.DoctorCatalogRequest{}, &a.DoctorCatalogResponse{Findings: []*a.CatalogFinding{
			{Severity: a.CatalogFindingSeverity_CATALOG_FINDING_SEVERITY_ERROR, AdapterId: "blue", Message: "missing"},
			{Severity: a.CatalogFindingSeverity_CATALOG_FINDING_SEVERITY_INFO, Message: "sample note"},
		}})
		clitest.Check(t, Register, m, "doctor", "doctor failed", "1 issue", "1 informational", "blue", "missing")
	})
	t.Run("missing entry", func(t *testing.T) {
		m := http.NewServeMux()
		clitest.Unary(t, m, api.AdaptersServiceGetAdapterProcedure, &a.GetAdapterRequest{Id: "blue"}, &a.GetAdapterResponse{})
		clitest.Check(t, Register, m, "get blue", "no adapter")
	})
	t.Run("denied", func(t *testing.T) {
		m := http.NewServeMux()
		clitest.Unary(t, m, api.AdaptersServiceSetAdapterEnabledProcedure, &a.SetAdapterEnabledRequest{Id: "blue", Enabled: true}, (*a.SetAdapterEnabledResponse)(nil))
		clitest.Check(t, Register, m, "enable blue", "permission")
	})
}
func TestAdapterBundleReceiptAfterWait(t *testing.T) {
	dir := t.TempDir()
	artifact := filepath.Join(dir, "test.safetensors")
	data := []byte("sample")
	if err := os.WriteFile(artifact, data, 0600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	bundle := validBundle(artifact, hex.EncodeToString(sum[:]), int64(len(data)))
	path := writeBundle(t, dir, bundle)
	m := http.NewServeMux()
	item := bundle.Adapter
	clitest.Unary(t, m, api.AdaptersServiceImportAdapterProcedure, &a.ImportAdapterRequest{Source: artifact, Id: item.ID, Name: item.Name, Kind: item.Kind, Architecture: item.Architecture}, &a.ImportAdapterResponse{Adapter: &a.Adapter{Id: item.ID}, JobId: "i2"})
	clitest.Unary(t, m, japi.JobsServiceWaitJobProcedure, &jobs.WaitJobRequest{Id: "i2"}, &jobs.WaitJobResponse{Job: &jobs.Job{Id: "i2", State: jobs.JobState_JOB_STATE_SUCCEEDED}})
	clitest.Check(t, Register, m, "import-bundle "+path+" --wait", "", "Imported bundle", "ready: false")
	raw, err := os.ReadFile(path + ".import-receipt.json")
	if err != nil {
		t.Fatal(err)
	}
	var receipt BundleReceipt
	if err := json.Unmarshal(raw, &receipt); err != nil || receipt.JobID != "i2" || !receipt.Registered || receipt.Ready || receipt.Attested {
		t.Fatalf("receipt %s %v", raw, err)
	}
}

func TestReadinessCLIRejectsMismatchedProofBeforeWriting(t *testing.T) {
	dir, proof, seed := testReadinessFiles(t, true)
	output := filepath.Join(dir, "receipt.json")
	args := "attest-readiness --proof " + proof + " --operator fixture --out " + output + " --adapter "
	local := http.NotFoundHandler()
	clitest.Check(t, Register, local, args+"unrelated", "proof is for")
	if _, err := os.Stat(output); !os.IsNotExist(err) {
		t.Fatalf("mismatched adapter wrote an attestation, stat error %v", err)
	}
	id := "model-forge-e2e-lora-2"
	clitest.Check(t, Register, local, args+id, "", "attested readiness", id)
	clitest.Check(t, Register, local, "verify-readiness --seed "+seed+" --adapter "+id+" --attestation "+output, "", id)
	clitest.Check(t, Register, local, "readiness-report --seed "+seed+" --attestations "+dir, "readiness report failed", "verified: 1", "model-forge-other-ready")
}
func TestAdapterTerms(t *testing.T) {
	m := http.NewServeMux()
	m.HandleFunc("GET /api/v1/adapters/controlnet-openpose-sd15/license-terms", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("sample terms")) })
	clitest.Check(t, Register, m, "terms unknown", "unknown adapter license")
	clitest.Check(t, Register, m, "terms openrail-m", "", "sample terms")
}

func TestInvalidBundleStopsBeforeImport(t *testing.T) {
	dir := t.TempDir()
	artifact := filepath.Join(dir, "sample.safetensors")
	if err := os.WriteFile(artifact, []byte("sample"), 0600); err != nil {
		t.Fatal(err)
	}
	digest, err := fileDigest(artifact)
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.safetensors")
	if err := os.Symlink(artifact, link); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		want   string
		mutate func(*Bundle)
	}{
		{"variant_id", func(b *Bundle) { b.VariantID = "" }},
		{"adapter id", func(b *Bundle) { b.Adapter.ID = "../bad" }},
		{"adapter name", func(b *Bundle) { b.Adapter.Name = "" }},
		{"adapter kind", func(b *Bundle) { b.Adapter.Kind = "unknown" }},
		{"scale", func(b *Bundle) { b.Adapter.ScaleRange.Default = -1 }},
		{"rights", func(b *Bundle) { b.Rights.Classification = "" }},
		{"safetensors", func(b *Bundle) { b.Import.Path = "file" }},
		{"absolute", func(b *Bundle) { b.Import.Path = "sample.safetensors" }},
		{"inspect", func(b *Bundle) { b.Import.Path = filepath.Join(dir, "missing.safetensors") }},
		{"non-symlink", func(b *Bundle) { b.Import.Path = link }},
		{"bytes", func(b *Bundle) { b.Import.Bytes = 12 }},
	} {
		b := validBundle(artifact, digest, 6)
		tc.mutate(&b)
		if _, _, err := LoadBundle(writeBundle(t, dir, b), time.Now()); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("wanted %s, got %v", tc.want, err)
		}
	}
	if err := WriteReceipt(filepath.Join(dir, "invalid"), BundleReceipt{}); err == nil {
		t.Error("missing schema accepted")
	}
	if _, _, err := LoadBundle("relative.json", time.Now()); err == nil {
		t.Error("relative handoff path accepted")
	}
}

func TestReadinessRejectsIncompleteOrChangedAttestation(t *testing.T) {
	dir, proof, seed := testReadinessFiles(t, true)
	path := filepath.Join(dir, "attestation.json")
	att, err := AttestReadiness(proof, "tester", path, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	write := func(value any) {
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		want   string
		change func(*ReadinessAttestation)
	}{
		{"ready decision", func(a *ReadinessAttestation) { a.Decision = "pending" }},
		{"operator", func(a *ReadinessAttestation) { a.Operator = "   " }},
		{"attestation is for", func(a *ReadinessAttestation) { a.AdapterID = "another" }},
		{"proof is invalid", func(a *ReadinessAttestation) { a.ProofPath = "missing" }},
		{"bytes changed", func(a *ReadinessAttestation) { a.ProofSHA256 = "changed" }},
		{"identity", func(a *ReadinessAttestation) { a.Architecture = "sdxl" }},
		{"output digest", func(a *ReadinessAttestation) { a.OutputSHA256 = "changed" }},
	} {
		v := att
		tc.change(&v)
		write(v)
		check, err := VerifyReadiness(seed, att.AdapterID, path, time.Now())
		if err != nil || check.Ready || !strings.Contains(strings.Join(check.Errors, ","), tc.want) {
			t.Errorf("wanted %q, check %+v err %v", tc.want, check, err)
		}
	}
	write(att)
	for _, body := range []string{`{"adapters":[]}`, `{"adapters":[{"id":"model-forge-e2e-lora-2","architecture":"other","ready":true}]}`, `{"adapters":[{"id":"model-forge-e2e-lora-2","ready":"yes"}]}`} {
		if err := os.WriteFile(seed, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if check, err := VerifyReadiness(seed, att.AdapterID, path, time.Now()); err != nil || check.Ready || len(check.Errors) == 0 {
			t.Fatalf("invalid seed accepted %+v %v", check, err)
		}
	}
	if _, err := AttestReadiness(proof, "", path, time.Now()); err == nil {
		t.Error("missing operator accepted")
	}
	if _, err := AttestReadiness(proof, "tester", "relative.json", time.Now()); err == nil {
		t.Error("relative attestation accepted")
	}
}
func TestAttestationJSONAndReadinessErrors(t *testing.T) {
	dir, proof, seed := testReadinessFiles(t, true)
	dest := filepath.Join(dir, "output.json")
	args := "attest-readiness --operator tester --proof " + proof + " --out " + dest
	local := http.NotFoundHandler()
	out := clitest.Check(t, Register, local, args+" --json", "", "\"decision\": \"ready\"")
	var got ReadinessAttestation
	if err := json.Unmarshal([]byte(out), &got); err != nil || got.Operator != "tester" {
		t.Fatalf("invalid JSON %s (%v)", out, err)
	}
	verify := "verify-readiness --seed " + seed + " --adapter " + got.AdapterID + " --attestation "
	clitest.Check(t, Register, local, verify+dest+" --json", "", "\"proof_valid\": true")
	clitest.Check(t, Register, local, verify+dest+".missing", "not readiness-verified", "problem:")
	clitest.Check(t, Register, local, "attest-readiness --operator tester", "--proof")
	clitest.Check(t, Register, local, "attest-readiness --proof "+proof, "--operator")
	clitest.Check(t, Register, local, "readiness-report --seed "+seed+" --attestations "+dir+" --json", "failed", "missing_attestation")
}
