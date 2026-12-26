package models

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	corestorage "github.com/vrooli/api-core/storage"
	"github.com/vrooli/vrooli/packages/capacity"

	"image-tools/internal/opid"
	"image-tools/internal/sidecar"
	"image-tools/internal/smoke"
)

// ErrSmokeFailed is returned when a model's install-time load-smoke probe ran and
// failed: the weights are on disk but the provisioned runtime could not construct
// the model. The install is reported failed (no silent "installed but broken");
// the weights are kept and the failure is cached so doctor/ready_state surface it.
var ErrSmokeFailed = errors.New("models: install-time load-smoke failed")

// SmokeConfig configures the install-time load-smoke gate. When the Installer's
// Smoke is nil the gate is disabled (e.g. in unit tests that don't exercise it).
type SmokeConfig struct {
	// Python is the absolute venv interpreter. Empty (or a not-yet-built venv)
	// means the env is not provisioned: install does NOT fail on it (the weights
	// fetch fine), but no pass verdict is written, so doctor/ready_state report
	// env-not-provisioned until the venv is ready.
	Python string
	// PythonPath is the sidecar PYTHONPATH (image_tools_sidecar resolution).
	PythonPath string
	// LockHash is the current venv lock hash; it is the smoke cache invalidator
	// (a venv resync re-smokes) and half of the cache key.
	LockHash string
	// Deep requests a full-weight load smoke (opt-in; expensive for large models).
	Deep bool
	// Run is the injected probe executor (nil → os/exec).
	Run smoke.Runner
	// Acquire admits the CPU-only model load. Production supplies the shared
	// broker; tests may inject isolated leases without host state.
	Acquire func(context.Context, capacity.Work) (*capacity.Scope, error)
}

// shallowSmokeRAMGB bounds the RAM a non-deep smoke reserves. The shallow probe
// resolves the pipeline class and checks the install shape; it never loads
// weights, so reserving the model's inference floor (22-28 GiB for the 9B and
// Kontext rows) only made installs wait on unrelated owners' RAM claims.
const shallowSmokeRAMGB = 4

// smokeRAMBytes is the RAM a load smoke reserves: the full inference floor for
// a deep (weight-loading) smoke, a small bounded budget for the shallow one.
func smokeRAMBytes(m Model, deep bool) int64 {
	gb := m.Hardware.MinRAMGB
	if !deep && gb > shallowSmokeRAMGB {
		gb = shallowSmokeRAMGB
	}
	return int64(gb) << 30
}

// transformersSmokeKinds names the Transformers-backed sidecar backends and the
// smoke.py probe kind that loads each one. Adding a backend of this shape is one
// row here, one kind in smoke.py and one provider spec; the lifecycle gate, the
// install-time smoke and the provisioner all read this table.
var transformersSmokeKinds = map[string]string{
	"sam2-transformers":      "sam2",
	"segformer-transformers": "segformer",
	"florence-transformers":  "florence",
}

// IsTransformersBackend reports whether backend is one of the Transformers-backed
// sidecar backends (torch + transformers in the scenario venv, load-smoked).
func IsTransformersBackend(backend string) bool {
	_, ok := transformersSmokeKinds[backend]
	return ok
}

// SmokeModule is the Python probe module the gate invokes in the venv.
const SmokeModule = "image_tools_sidecar.smoke"

// Provisioning and the actual probe use the same adapter contract. ONNX
// discovery changes from declared assets to installed files after download.
func (m Model) smokeKind(hasONNX func() bool) string {
	if m.Backend == BackendDiffusers {
		if strings.TrimSpace(m.Runtime.Family) != "" {
			return "diffusers"
		}
		if m.Architecture != "" && (m.ServesOperation(opid.Inpaint) || m.ServesOperation(opid.Outpaint)) {
			return "diffusers-inpaint"
		}
		return ""
	}
	if kind, ok := transformersSmokeKinds[m.Backend]; ok {
		return kind
	}
	if hasONNX() {
		return "onnx"
	}
	return ""
}

func probeArgsFor(m Model, dir string, deep bool) (kind string, args []string, ok bool) {
	kind = m.smokeKind(func() bool { return hasONNXWeight(dir) })
	if kind == "" {
		return "", nil, false
	}
	args = []string{"--kind", kind, "--model-dir", dir}
	switch kind {
	case "diffusers":
		args = append(args, "--family", m.Runtime.Family)
	case "diffusers-inpaint":
		args = append(args, "--architecture", string(m.Architecture))
		if variant := strings.TrimSpace(m.Runtime.Variant); variant != "" {
			args = append(args, "--variant", variant)
		}

	}
	if deep && kind != "onnx" {
		args = append(args, "--deep")
	}
	return kind, args, true
}

// HasLoadSmokeContract reports whether the catalog entry describes an install
// shape supported by the smoke gate. Host-fit provisioning uses this static
// check before downloading so a selected model cannot end in the known
// smoke_unsupported lifecycle state after a large transfer.
func HasLoadSmokeContract(m Model) bool {
	return m.smokeKind(m.declaresONNX) != ""
}

func (m Model) declaresONNX() bool {
	for _, asset := range m.Source.Assets {
		if asset.Kind == ArtifactONNX || strings.EqualFold(filepath.Ext(asset.Filename), ".onnx") {
			return true
		}
	}
	return m.BuildProfile != nil && strings.EqualFold(filepath.Ext(m.BuildProfile.OutputFilename), ".onnx")
}

// NeedsLoadSmokeContract identifies model backends whose lifecycle requires a
// model-specific load-smoke before they can be Ready.
func NeedsLoadSmokeContract(m Model) bool {
	switch m.Backend {
	case BackendDiffusers, "python-sidecar", "onnxruntime", "triposr":
		return true
	default:
		return IsTransformersBackend(m.Backend)
	}
}

func hasONNXWeight(dir string) bool {
	if info, err := os.Stat(dir); err == nil && !info.IsDir() {
		return strings.EqualFold(filepath.Ext(dir), ".onnx")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".onnx") {
			return true
		}
	}
	return false
}

// Installation can precede Python provisioning. Only a fresh pass permits
// readiness. Failed probes retain the weights so a retry needs no transfer.
func (in *Installer) ensureSmoke(ctx context.Context, m Model, dir, modelHash string, emit func(int, string)) (resultErr error) {
	cfg := in.Smoke
	if cfg == nil {
		return nil
	}

	st := in.smokeStatusFor(m, dir, modelHash)
	if !st.EnvProvisioned || st.Verdict.Pass {
		return nil
	}
	threads := min(4, runtime.NumCPU())
	if cfg.Acquire != nil {
		owned, err := cfg.acquireSmoke(ctx, m, threads, emit)
		if err != nil {
			return err
		}
		defer func() { resultErr = errors.Join(resultErr, owned.Release(ctx)) }()
		ctx = owned.Context()
	}
	emit(96, "smoke-testing model load")

	inv := smoke.Invoker{Python: cfg.Python, PythonPath: cfg.PythonPath, Module: SmokeModule, Env: cfg.probeEnvironment(threads), Run: cfg.Run}
	out, probeErr := inv.Probe(ctx, st.args)
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}

	evidenceDir := in.smokeEvidenceDir(m, dir)
	if err := corestorage.EnsureDirectory(evidenceDir, 0o755); err != nil {
		return fmt.Errorf("models: create smoke evidence directory: %w", err)
	}
	verdict := smoke.Verdict{
		Kind: st.kind, ModelHash: modelHash, LockHash: cfg.LockHash,
		CheckedAt: in.now().UTC().Format(time.RFC3339),
	}
	if probeErr != nil {
		verdict.Pass = false
		verdict.Reason = firstNonEmpty(out, probeErr.Error())
		return errors.Join(fmt.Errorf("%w: %s", ErrSmokeFailed, verdict.Reason), smoke.WriteVerdict(evidenceDir, verdict))
	}
	verdict.Pass = true
	verdict.Reason = out
	if err := smoke.WriteVerdict(evidenceDir, verdict); err != nil {
		return fmt.Errorf("models: persist smoke evidence: %w", err)
	}
	emit(99, "smoke passed")
	return nil
}

func (cfg *SmokeConfig) probeEnvironment(threads int) []string {
	threadLimit := strconv.Itoa(threads)
	env := []string{"CUDA_VISIBLE_DEVICES=", "IMAGE_TOOLS_DEVICE=cpu", "IMAGE_TOOLS_CPU_THREADS=" + threadLimit}
	// CUDA-enabled wheels still load CUDA runtime libraries during import even
	// when this smoke intentionally selects CPU. Those libraries live inside the
	// scenario venv and are not necessarily on the service's ambient loader path.
	// Match inference/provider probes by exposing only this venv's NVIDIA dirs.
	if libraries := sidecar.RuntimeLibraries(cfg.Python); len(libraries) > 0 {
		if current := strings.TrimSpace(os.Getenv("LD_LIBRARY_PATH")); current != "" {
			libraries = append(libraries, current)
		}
		env = append(env, "LD_LIBRARY_PATH="+strings.Join(libraries, string(os.PathListSeparator)))
	}
	return append(env, threadEnvironment(threadLimit)...)
}

func threadEnvironment(threadLimit string) []string {
	var env []string
	for _, name := range []string{"OMP_NUM_THREADS", "MKL_NUM_THREADS", "OPENBLAS_NUM_THREADS", "NUMEXPR_NUM_THREADS", "VECLIB_MAXIMUM_THREADS"} {
		env = append(env, name+"="+threadLimit)
	}

	return env
}

func (cfg *SmokeConfig) acquireSmoke(ctx context.Context, m Model, threads int, emit func(int, string)) (*capacity.Scope, error) {
	if m.Hardware.MinRAMGB <= 0 || m.Hardware.MinRAMGB > 1024 {
		return nil, fmt.Errorf("models: smoke %q needs a bounded model RAM budget", m.ID)
	}
	request := capacity.Work{OwnerID: "image-tools:model-smoke:" + m.ID, Tier: "service", Demand: capacity.Demand{RAMBytes: smokeRAMBytes(m, cfg.Deep), CPUMilli: int64(threads) * 1000}, NoReclaim: true}

	for {
		owned, err := cfg.Acquire(ctx, request)
		if err == nil {
			if owned == nil {
				return nil, errors.New("models: smoke admission returned no scope")
			}
			return owned, nil
		}
		var unavailable *capacity.UnavailableError
		if !errors.As(err, &unavailable) {
			return nil, err
		}
		emit(95, "waiting for model smoke capacity: "+err.Error())
		timer := time.NewTimer(2 * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, context.Cause(ctx)
		case <-timer.C:
		}
	}
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return "smoke failed"
}

// SmokeStatus is the read-side evidence used by Lifecycle to derive model
// readiness without launching a probe.
type SmokeStatus struct {
	// Applicable is false for binary-backend models (no Python smoke).
	Applicable bool
	// EnvProvisioned reports whether the venv interpreter is present.
	EnvProvisioned bool
	// Verdict is the cached smoke outcome, if any.
	Verdict    smoke.Verdict
	HasVerdict bool

	kind  string
	args  []string
	stale bool
}

func (in *Installer) smokeStatusFor(m Model, dir, modelHash string) SmokeStatus {
	cfg := in.Smoke
	kind, args, ok := probeArgsFor(m, dir, cfg != nil && cfg.Deep)
	st := SmokeStatus{Applicable: ok, kind: kind, args: args}
	if !ok || cfg == nil {
		return st
	}
	st.EnvProvisioned = strings.TrimSpace(cfg.Python) != "" && fileExists(cfg.Python)
	if v, exists := smoke.ReadVerdict(in.smokeEvidenceDir(m, dir)); exists {
		st.stale = !v.Fresh(modelHash, cfg.LockHash)
		if !st.stale {
			st.Verdict, st.HasVerdict = v, true
		}
	}
	return st
}

// RuntimeReadiness reports whether an installed model satisfies the gates needed
// before inference. Weight presence alone is intentionally weaker: build-profile
// models need their verified export, and Python-backed models need a provisioned
// environment plus a passing install-time load-smoke.
func (in *Installer) RuntimeReadiness(ctx context.Context, id string) (bool, string) {
	state, err := in.Lifecycle(ctx, id)
	if err != nil {
		return false, "lifecycle_unavailable"
	}
	return state.Ready(), state.Reason
}

// modelDirFor exposes the per-model install dir for readiness callers.
func (in *Installer) ModelDir(id string) string { return filepath.Join(in.Root, "models", id) }

// DoctorRuntime returns the lifecycle projection for the catalog together with
// the runtime "enabled ⇒ runnable" findings. The caller can render both from
// the same observation instead of hashing/reconciling every model twice.
func (in *Installer) DoctorRuntimeReport(ctx context.Context, catalog []Model, overlay map[string]bool) (CatalogDoctorReport, error) {
	report := CatalogDoctorReport{OK: true}
	for _, m := range catalog {
		state, err := in.Lifecycle(ctx, m.ID)
		if err != nil {
			return report, fmt.Errorf("models: doctor lifecycle %q: %w", m.ID, err)
		}
		report.Models = append(report.Models, state)
		if !EffectiveEnabled(m, overlay) {
			continue
		}
		finding := runtimeFinding(m, state)
		if finding != nil {
			report.Findings = append(report.Findings, *finding)
			if finding.Severity == FindingError {
				report.OK = false
			}
		}
	}
	return report, nil
}

// runtimeFinding derives the actionable doctor warning from the same lifecycle
// value used by the picker and admission.
func runtimeFinding(m Model, state ModelLifecycle) *CatalogFinding {
	if state.Ready() {
		return nil
	}
	severity := FindingWarning
	if state.State == ModelFailed {
		severity = FindingError
	}
	return &CatalogFinding{
		Severity: severity, Code: "enabled_model_" + state.Reason, ModelID: m.ID,
		Message: fmt.Sprintf("model lifecycle %s (%s): %s; run `image-tools models install %s --wait` to prepare or revalidate it", state.State, state.Reason, state.Detail, m.ID),
	}
}

// Referenced local artifacts are read-only; smoke evidence belongs to this
// scenario's managed model directory, never beside or inside the source.
func (in *Installer) smokeEvidenceDir(m Model, dir string) string {
	if m.Source.LocalPath != "" {
		return in.ModelDir(m.ID)
	}
	return dir
}
