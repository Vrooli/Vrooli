package models

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	a "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/adapters"
	adapters "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/adapters/adapters_v1connect"
	jobs "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs"
	japi "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs/jobs_v1connect"
	m "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/models"
	api "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/models/models_v1connect"

	"image-tools/cli/internal/testutil/clitest"
)

func TestCatalogCommands(t *testing.T) {
	t.Setenv("IMAGE_TOOLS_ACTOR", "fixture")
	item := &m.Model{Id: "sky", Name: "Blue sky", Operations: []string{"caption"}, Enabled: true, Custom: true, Hardware: &m.Hardware{CpuCapable: true}, CapabilityLabels: &m.CapabilityLabels{License: "fixture", CommercialUse: m.CommercialUse_COMMERCIAL_USE_CONDITIONAL}, DefaultFor: []string{"caption"}, Install: &m.InstallState{Installed: true, Path: "/sample"}}
	list := &m.ListModelsResponse{Models: []*m.Model{item}}
	clitest.RPC(t, Register, "list --operation caption", api.ModelsServiceListModelsProcedure, &m.ListModelsRequest{Operation: "caption"}, list, "Blue sky", "caption")
	clitest.RPC(t, Register, "search CAPTION", api.ModelsServiceListModelsProcedure, &m.ListModelsRequest{}, list, "Blue sky")
	clitest.RPC(t, Register, "search SkY", api.ModelsServiceListModelsProcedure, &m.ListModelsRequest{}, list, "Blue sky")
	clitest.RPC(t, Register, "search unknown", api.ModelsServiceListModelsProcedure, &m.ListModelsRequest{}, list, "Found 0")
	clitest.RPC(t, Register, "get sky", api.ModelsServiceGetModelProcedure, &m.GetModelRequest{Id: "sky"}, &m.GetModelResponse{Model: item}, "commercial_use=conditional", "cpu_capable=true", "/sample")
	clitest.RPC(t, Register, "operations", api.ModelsServiceListOperationsProcedure, &m.ListOperationsRequest{}, &m.ListOperationsResponse{Operations: []string{"caption"}}, "caption")
	clitest.RPC(t, Register, "select caption --override sky", api.ModelsServiceSelectModelProcedure, &m.SelectModelRequest{Operation: "caption", OverrideId: "sky"}, &m.SelectModelResponse{Model: item, Reason: "operator", Warnings: []string{"slow"}}, "sky", "operator", "slow")
	clitest.RPC(t, Register, "explain caption --model sky --quality-policy fast --force-cpu", api.ModelsServiceExplainResolutionProcedure, &m.ExplainResolutionRequest{Operation: "caption", ModelId: "sky", QualityPolicy: "fast", ForceCpu: true}, &m.ExplainResolutionResponse{Resolution: &m.Resolution{ModelId: "sky", Support: "native", Technique: "direct", PipelineClass: "local", Tier: "local-cpu", Caveat: "slow", Warnings: []string{"limited"}}}, "sky", "direct", "local-cpu", "slow", "limited")
	clitest.RPC(t, Register, "enable sky --disable --reason fixture --pin", api.ModelsServiceSetModelEnabledProcedure, &m.SetModelEnabledRequest{Id: "sky", Actor: "fixture", Reason: "fixture", Pinned: true}, &m.SetModelEnabledResponse{Model: &m.Model{Id: "sky"}}, "Disabled model sky")
	clitest.RPC(t, Register, "reset sky", api.ModelsServiceClearModelOverrideProcedure, &m.ClearModelOverrideRequest{Id: "sky"}, &m.ClearModelOverrideResponse{Model: item}, "follows the seed")
	clitest.RPC(t, Register, "blocklist", api.ModelsServiceListBlocklistProcedure, &m.ListBlocklistRequest{}, &m.ListBlocklistResponse{Entries: []*m.BlocklistEntry{{Gate: "license", Id: "a"}, {Gate: "exclusion", Id: "b"}}}, "1 license gate", "1 exclusion")
	clitest.RPC(t, Register, "doctor", api.ModelsServiceDoctorCatalogProcedure, &m.DoctorCatalogRequest{}, &m.DoctorCatalogResponse{Ok: true, Models: []*m.ModelLifecycle{{ModelId: "sky", State: m.ModelLifecycleState_MODEL_LIFECYCLE_STATE_READY}}}, "1 ready", "sky: ready")
	clitest.RPC(t, Register, "provision", api.ModelsServiceProvisionModelsProcedure, &m.ProvisionModelsRequest{}, &m.ProvisionModelsResponse{ModelIds: []string{"sky"}, JobId: "j"}, "host-fit", "jobs wait j")
	clitest.RPC(t, Register, "install sky", api.ModelsServiceInstallModelProcedure, &m.InstallModelRequest{Id: "sky"}, &m.InstallModelResponse{JobId: "j", SizeMbApprox: 4}, "jobs wait j", "4MB")
	clitest.RPC(t, Register, "remove sky", api.ModelsServiceRemoveModelProcedure, &m.RemoveModelRequest{Id: "sky"}, &m.RemoveModelResponse{Removed: true}, "Removed weights")
	clitest.RPC(t, Register, "add-custom sky --name Blue --local-path /sample --operation caption --backend ort", api.ModelsServiceAddCustomModelProcedure, &m.AddCustomModelRequest{Model: &m.Model{Id: "sky", Name: "Blue", Operations: []string{"caption"}, Backend: "ort"}, LocalPath: "/sample"}, &m.AddCustomModelResponse{Model: item}, "Registered custom model sky")
	clitest.RPC(t, Register, "inspect /sample", api.ModelsServiceInspectModelSourceProcedure, &m.InspectModelSourceRequest{Source: "/sample"}, &m.InspectModelSourceResponse{Proposed: item, Architecture: &m.ArchitectureInference{Confidence: "none"}, Needs: []string{"license"}, RuntimeFamily: "solo", Layout: m.ModelLayout_MODEL_LAYOUT_SINGLE_FILE}, "sky", "license", "confirm the architecture", "solo", "single-file")
	clitest.RPC(t, Register, "import /sample --id sky --name Blue --architecture sdxl --operation caption", api.ModelsServiceImportModelProcedure, &m.ImportModelRequest{Source: "/sample", Id: "sky", Name: "Blue", Operations: []string{"caption"}, Architecture: "sdxl"}, &m.ImportModelResponse{Model: item}, "Registered sky", "models install sky")
}
func TestModelCatalogFailures(t *testing.T) {
	t.Run("install failed", func(t *testing.T) {
		mux := http.NewServeMux()
		clitest.Unary(t, mux, api.ModelsServiceInstallModelProcedure, &m.InstallModelRequest{Id: "sky"}, &m.InstallModelResponse{JobId: "j"})
		clitest.Unary(t, mux, japi.JobsServiceWaitJobProcedure, &jobs.WaitJobRequest{Id: "j"}, &jobs.WaitJobResponse{Job: &jobs.Job{Id: "j", State: jobs.JobState_JOB_STATE_FAILED, Error: "out of space"}})
		clitest.Check(t, Register, mux, "install sky --wait", "out of space")
	})
	t.Run("provision explicit", func(t *testing.T) {
		mux := http.NewServeMux()
		clitest.Unary(t, mux, api.ModelsServiceProvisionModelsProcedure, &m.ProvisionModelsRequest{ModelIds: []string{"sky", "rain"}}, &m.ProvisionModelsResponse{JobId: "j"})
		clitest.Unary(t, mux, japi.JobsServiceWaitJobProcedure, &jobs.WaitJobRequest{Id: "j"}, &jobs.WaitJobResponse{Job: &jobs.Job{Id: "j", State: jobs.JobState_JOB_STATE_SUCCEEDED, ResultMeta: map[string]string{"provisioning_evidence_v1": `{"ready":true,"coverage_complete":true,"seconds":4}`}}})
		clitest.Check(t, Register, mux, "provision --models sky,rain --wait", "", "succeeded", "doctor")
	})
	t.Run("doctor distinguishes warnings", func(t *testing.T) {
		mux := http.NewServeMux()
		clitest.Unary(t, mux, api.ModelsServiceDoctorCatalogProcedure, &m.DoctorCatalogRequest{}, &m.DoctorCatalogResponse{Findings: []*m.CatalogFinding{{Operation: "caption", Severity: m.CatalogFindingSeverity_CATALOG_FINDING_SEVERITY_WARNING}, {Severity: m.CatalogFindingSeverity_CATALOG_FINDING_SEVERITY_INFO}}})
		clitest.Check(t, Register, mux, "doctor", "doctor failed", "1 issue", "1 informational", "caption")
	})
	t.Run("empty selection", func(t *testing.T) {
		mux := http.NewServeMux()
		clitest.Unary(t, mux, api.ModelsServiceSelectModelProcedure, &m.SelectModelRequest{Operation: "caption"}, &m.SelectModelResponse{})
		clitest.Check(t, Register, mux, "select caption", "no selection")
	})
}
func TestInventoryReconcilesBothKindsAndShowsUnmanagedBytes(t *testing.T) {
	dir := t.TempDir()
	artifact := filepath.Join(dir, "weights")
	if err := os.WriteFile(artifact, []byte("sample"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"HF_HOME", "HF_HUB_CACHE", "HUGGINGFACE_HUB_CACHE", "TRANSFORMERS_CACHE"} {
		t.Setenv(k, dir)
	}
	mux := http.NewServeMux()
	clitest.Unary(t, mux, api.ModelsServiceListModelsProcedure, &m.ListModelsRequest{}, &m.ListModelsResponse{Models: []*m.Model{
		{Id: "uninstalled"},
		{Id: "sky", Install: &m.InstallState{Installed: true, Path: artifact, SizeBytes: 5, Checksum: "same"}},
		{Id: "missing", Install: &m.InstallState{Installed: true, Path: filepath.Join(dir, "missing")}},
	}})
	clitest.Unary(t, mux, adapters.AdaptersServiceListAdaptersProcedure, &a.ListAdaptersRequest{}, &a.ListAdaptersResponse{Adapters: []*a.Adapter{
		{Id: "uninstalled"}, {Id: "rain", Install: &a.InstallState{Installed: true, Path: artifact, SizeBytes: 7, Checksum: "same"}},
	}})
	clitest.Unary(t, mux, api.ModelsServiceDoctorCatalogProcedure, &m.DoctorCatalogRequest{}, &m.DoctorCatalogResponse{Models: []*m.ModelLifecycle{{ModelId: "sky", State: m.ModelLifecycleState_MODEL_LIFECYCLE_STATE_READY}}})
	mux.HandleFunc("GET /api/v1/measures/usage", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"model_id":"sky","successful_jobs":2,"last_successful_at":"yesterday","last_operation":"caption"}]`))
	})
	mux.HandleFunc("GET /api/v1/models/strays", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"totals":{"stray_bytes":123}}`)) })
	clitest.Check(t, Register, mux, "inventory", "", "3 installed", "2 successful jobs", "yesterday", "use unknown", "rain", "missing has no lifecycle", "appears in 2", "recorded bytes 7 differ", "outside install receipts")
}
func TestContainmentAndStrayOwner(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/models/strays", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"findings":[{"id":"spot","action":"adopt","bytes":6}]}`))
	})
	mux.HandleFunc("POST /api/v1/models/strays/adopt", func(w http.ResponseWriter, r *http.Request) {
		var request map[string]string
		if json.NewDecoder(r.Body).Decode(&request) != nil || request["id"] != "spot" {
			t.Errorf("request %v", request)
		}
		w.Write([]byte(`{"path":"old","bytes":6,"destination":"new","note":"saved"}`))
	})
	mux.HandleFunc("GET /api/v1/models/containment", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"env":{"pins":{"HF_HOME":"here"}},"disk":{"floor_reasons":["reserved"]}}`))
	})
	clitest.Check(t, Register, mux, "strays", "", "spot", "ADOPT")
	clitest.Check(t, Register, mux, "adopt-stray spot", "", "saved", "old", "new")
	clitest.Check(t, Register, mux, "containment", "", "HF_HOME=here", "reserved")
	clitest.Check(t, Register, mux, "reclaim-stray spot", "HTTP 404")
}

func TestCatalogRequiresServerEvidence(t *testing.T) {
	t.Run("missing model", func(t *testing.T) {
		mux := http.NewServeMux()
		clitest.Unary(t, mux, api.ModelsServiceGetModelProcedure, &m.GetModelRequest{Id: "sky"}, &m.GetModelResponse{})
		clitest.Check(t, Register, mux, "get sky", "no model")
	})
	t.Run("no provisioning job", func(t *testing.T) {
		mux := http.NewServeMux()
		clitest.Unary(t, mux, api.ModelsServiceProvisionModelsProcedure, &m.ProvisionModelsRequest{}, &m.ProvisionModelsResponse{})
		clitest.Check(t, Register, mux, "provision --wait", "no provisioning job")
	})
	t.Run("no terminal evidence", func(t *testing.T) {
		mux := http.NewServeMux()
		clitest.Unary(t, mux, api.ModelsServiceProvisionModelsProcedure, &m.ProvisionModelsRequest{}, &m.ProvisionModelsResponse{JobId: "j"})
		clitest.Unary(t, mux, japi.JobsServiceWaitJobProcedure, &jobs.WaitJobRequest{Id: "j"}, &jobs.WaitJobResponse{Job: &jobs.Job{Id: "j", State: jobs.JobState_JOB_STATE_SUCCEEDED}})
		clitest.Check(t, Register, mux, "provision --wait", "read provisioning evidence")
	})
	t.Run("storage has no report", func(t *testing.T) {
		mux := http.NewServeMux()
		clitest.Unary(t, mux, api.ModelsServiceGetModelStorageProcedure, &m.GetModelStorageRequest{ReceiptLimit: 12}, &m.GetModelStorageResponse{})
		clitest.Check(t, Register, mux, "storage --receipts 12", "no model storage report")
	})
	t.Run("dry run has no report", func(t *testing.T) {
		mux := http.NewServeMux()
		clitest.Unary(t, mux, api.ModelsServiceOffloadModelsProcedure, &m.OffloadModelsRequest{NeedBytes: 1200}, &m.OffloadModelsResponse{})
		clitest.Check(t, Register, mux, "offload --need-bytes 1200", "no offload report")
	})
	clitest.RPC(t, Register, "offload --need-bytes 1", api.ModelsServiceOffloadModelsProcedure, &m.OffloadModelsRequest{NeedBytes: 1}, &m.OffloadModelsResponse{Report: &m.ModelStorageReport{}}, "nothing would be offloaded")
	clitest.RPC(t, Register, "doctor", api.ModelsServiceDoctorCatalogProcedure, &m.DoctorCatalogRequest{}, &m.DoctorCatalogResponse{Ok: true}, "no findings")
	clitest.Check(t, Register, http.NotFoundHandler(), "storage --receipts 4294967296", "--receipts")
	clitest.Check(t, Register, http.NotFoundHandler(), "offload --need-bytes -3", "--need-bytes")
}
