package modelpromotion

import (
	"context"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"strings"
	"time"

	"audio-tools/internal/modelcatalog"
)

const platformReceiptOwner = "audio-tools.device_matrix.physical_receipts"

//go:embed register/device-qualification-matrix.json register/device-qualification-receipts.json register/model-memory-promotion-reviews.json register/model-experiment-promotion-reviews.json
var shippedRegisters embed.FS

// ScenarioQualificationRegisterFS returns the registers compiled into the API.
func ScenarioQualificationRegisterFS() fs.FS {
	register, _ := fs.Sub(shippedRegisters, "register")
	return register
}

type PlatformResolver struct {
	Register fs.FS
	Platform modelcatalog.Platform
	EngineID string
}

type matrixDeclaration struct {
	Version  int             `json:"schema_version"`
	Boundary string          `json:"qualification_boundary"`
	Profiles []matrixProfile `json:"profiles"`
	Targets  []matrixTarget  `json:"targets"`
}

type matrixProfile struct {
	ID          string `json:"id"`
	OS          string `json:"os"`
	Browser     string `json:"browser"`
	Accelerator string `json:"accelerator"`
	CPUs        int    `json:"cpu_limit"`
	Memory      int64  `json:"memory_limit_bytes"`
}

type matrixTarget struct {
	ID             string `json:"id"`
	Capability     string `json:"capability"`
	Provider       string `json:"provider"`
	ModelID        string `json:"model_id"`
	RuntimeModelID string `json:"runtime_model_id"`
}

type matrixReceipt struct {
	CellID             string                `json:"cell_id"`
	ExecutionMode      string                `json:"execution_mode"`
	Reason             string                `json:"reason"`
	Outcome            string                `json:"outcome"`
	ObservedAt         string                `json:"observed_at"`
	ProductPath        string                `json:"product_path"`
	ProductState       string                `json:"product_path_status"`
	Device             string                `json:"device_identity"`
	OSVersion          string                `json:"os_version"`
	Architecture       string                `json:"architecture"`
	CPUCount           int                   `json:"cpu_count"`
	MemoryTotal        int64                 `json:"memory_total_bytes"`
	Browser            string                `json:"browser"`
	BrowserVersion     string                `json:"browser_version"`
	Accelerator        string                `json:"accelerator_identity"`
	ResourceCPUs       int                   `json:"resource_cpu_limit"`
	ResourceMemory     int64                 `json:"resource_memory_limit_bytes"`
	Provider           string                `json:"provider"`
	EngineID           string                `json:"engine_id"`
	EngineVersion      string                `json:"engine_version"`
	ModelID            string                `json:"model_id"`
	ModelRevision      string                `json:"model_revision"`
	Runtime            string                `json:"runtime"`
	RuntimeModelID     string                `json:"runtime_model_id"`
	RuntimeSHA256      string                `json:"runtime_sha256"`
	RuntimeComposition string                `json:"runtime_composition_sha256"`
	ModelArtifact      modelcatalog.Artifact `json:"model_artifact"`
	ModelSHA256        string                `json:"model_artifact_sha256"`
	ArtifactRef        string                `json:"artifact_ref"`
	ArtifactSHA256     string                `json:"artifact_sha256"`
}

func (r PlatformResolver) ResolvePromotionReceipt(ctx context.Context, facet, ref string, model modelcatalog.Model) (Receipt, error) {
	if err := ctx.Err(); err != nil {
		return Receipt{}, err
	}
	profileID, targetID, hasTarget := strings.Cut(ref, "/")
	if facet != FacetPlatform || !hasTarget || profileID == "" || targetID == "" || r.Register == nil {
		return Receipt{}, errors.New("platform evidence requires a declared device matrix cell and the scenario register")
	}
	var declaration matrixDeclaration
	if err := readRegisterFile(r.Register, "device-qualification-matrix.json", &declaration); err != nil {
		return Receipt{}, err
	}
	if declaration.Version != 1 || declaration.Boundary != "product_path_receipts" {
		return Receipt{}, errors.New("device matrix does not accept product-path receipts")
	}
	profile, err := registerEntry(declaration.Profiles, func(p matrixProfile) bool { return p.ID == profileID })
	if err != nil {
		return Receipt{}, fmt.Errorf("device profile %s: %w", profileID, err)
	}
	target, err := registerEntry(declaration.Targets, func(t matrixTarget) bool { return t.ID == targetID })
	if err != nil {
		return Receipt{}, fmt.Errorf("device target %s: %w", targetID, err)
	}
	var register struct {
		Version  int             `json:"schema_version"`
		Receipts []matrixReceipt `json:"receipts"`
	}
	if err := readRegisterFile(r.Register, "device-qualification-receipts.json", &register); err != nil {
		return Receipt{}, err
	}
	if register.Version != 1 {
		return Receipt{}, errors.New("unsupported device receipt register version")
	}
	row, err := registerEntry(register.Receipts, func(row matrixReceipt) bool { return row.CellID == ref })
	if err != nil {
		return Receipt{}, fmt.Errorf("device receipt %s: %w", ref, err)
	}
	if err := r.matchReceipt(profile, target, row, model); err != nil {
		return Receipt{}, err
	}
	return Receipt{Reference: ref, Owner: platformReceiptOwner, Facet: FacetPlatform, ModelID: model.ID, Capability: model.Capability, Passed: true}, nil
}

func (r PlatformResolver) matchReceipt(profile matrixProfile, target matrixTarget, row matrixReceipt, model modelcatalog.Model) error {
	if row.ExecutionMode != "physical_device" || row.Outcome != "passed" || row.ProductState != "passed" || row.Reason != "" {
		return errors.New("a passing physical-device product path is required")
	}
	if _, err := time.Parse(time.RFC3339, row.ObservedAt); err != nil {
		return errors.New("device receipt requires an observation timestamp")
	}
	for _, field := range []string{row.Device, row.BrowserVersion, row.EngineVersion, row.ModelRevision, row.ProductPath, row.ArtifactRef} {
		if !concreteDeviceIdentity(field) {
			return errors.New("device receipt requires concrete product-path and runtime provenance")
		}
	}
	if row.CPUCount < 1 || row.MemoryTotal < 1 || !deviceDigest(row.ArtifactSHA256) || !deviceDigest(row.ModelSHA256) || !deviceDigest(row.RuntimeSHA256) {
		return errors.New("device receipt requires measured capacity and pinned artifact digests")
	}
	osName, profileArch, _ := strings.Cut(profile.OS, " ")
	observedOS, _, _ := strings.Cut(row.OSVersion, " ")
	platformOS := strings.ToLower(r.Platform.OS)
	if platformOS == "darwin" {
		platformOS = "macos"
	}
	if osName == "" || !strings.EqualFold(platformOS, osName) || !strings.EqualFold(observedOS, osName) ||
		r.Platform.Arch == "" || !strings.EqualFold(r.Platform.Arch, row.Architecture) ||
		(profileArch != "" && !strings.EqualFold(profileArch, row.Architecture)) ||
		profile.Browser == "" || !strings.EqualFold(profile.Browser, row.Browser) {
		return errors.New("device receipt does not match the declared OS, architecture, and browser cohort")
	}
	accelerated := row.Accelerator != "none"
	if (accelerated && !concreteDeviceIdentity(row.Accelerator)) || r.Platform.Accelerated != accelerated || (profile.Accelerator == "CPU only" && accelerated) ||
		(strings.HasPrefix(profile.Accelerator, "nominated accelerator") && !accelerated) ||
		row.ResourceCPUs != profile.CPUs || row.ResourceMemory != profile.Memory || r.Platform.CPULimit != profile.CPUs ||
		(profile.Memory > 0 && int64(r.Platform.RAMGB)*(1<<30) != profile.Memory) {
		return errors.New("device receipt does not match the declared accelerator or resource limits")
	}
	capability, _, _ := strings.Cut(target.Capability, ".")
	runtimeModel := model.RuntimeModelID
	if runtimeModel == "" {
		runtimeModel = model.ID
	}
	// Catalog engine IDs exist for STT. Other product capabilities identify
	// the engine by their lifecycle provider.
	engineMatches := slices.Contains(model.EngineIDs, row.EngineID)
	if len(model.EngineIDs) == 0 {
		engineMatches = row.EngineID == row.Provider
	}
	if target.ModelID != model.ID || row.ModelID != model.ID || capability != string(model.Capability) ||
		target.Provider != row.Provider || !slices.Contains(model.ProviderIDs, row.Provider) ||
		!engineMatches || (r.EngineID != "" && r.EngineID != row.EngineID) ||
		model.Runtime == "" || row.Runtime != model.Runtime || row.RuntimeModelID != runtimeModel ||
		(target.RuntimeModelID != "" && target.RuntimeModelID != runtimeModel) ||
		(model.RuntimeCompositionSHA256 != "" && !strings.EqualFold(model.RuntimeCompositionSHA256, row.RuntimeComposition)) ||
		model.Artifact == nil || *model.Artifact != row.ModelArtifact {
		return errors.New("device receipt does not match the declared provider, engine, model, runtime, and artifact")
	}
	return nil
}

func concreteDeviceIdentity(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "unknown", "latest", "n/a", "na", "placeholder", "none", "unspecified", "not available", "host dependent", "tbd", "todo":
		return false
	}
	return true
}

func deviceDigest(value string) bool {
	digest, err := hex.DecodeString(value)
	return err == nil && len(digest) == 32
}

func registerEntry[T any](entries []T, match func(T) bool) (T, error) {
	var result T
	found := false
	for _, entry := range entries {
		if match(entry) {
			if found {
				return result, errors.New("duplicate entries")
			}
			result, found = entry, true
		}
	}
	if !found {
		return result, errors.New("entry is missing")
	}
	return result, nil
}

func readRegisterFile(dir fs.FS, path string, value any) error {
	file, err := dir.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	const maxRegisterBytes = 256 * 1024
	data, err := io.ReadAll(io.LimitReader(file, maxRegisterBytes+1))
	if err != nil {
		return err
	}
	if len(data) > maxRegisterBytes {
		return fmt.Errorf("%s exceeds %d bytes", path, maxRegisterBytes)
	}
	if err := json.Unmarshal(data, value); err != nil {
		return fmt.Errorf("decode %s: %w", path, err)
	}
	return nil
}
