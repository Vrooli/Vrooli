package models

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type buildReceipt struct {
	Schema                      string  `json:"schema"`
	SourceArchiveSHA256         string  `json:"source_archive_sha256"`
	CheckpointSHA256            string  `json:"checkpoint_sha256"`
	CheckpointBytes             int64   `json:"checkpoint_bytes"`
	CheckpointKeyPrefix         string  `json:"checkpoint_key_prefix"`
	CapacityClaimBytes          int64   `json:"capacity_claim_bytes"`
	CPUClaimMillicores          int64   `json:"cpu_claim_millicores"`
	TorchThreadLimit            int     `json:"torch_thread_limit"`
	OperationCPUWeight          int     `json:"operation_cpu_weight"`
	CPUQuotaMillicores          int64   `json:"cpu_quota_millicores"`
	OutputSHA256                string  `json:"output_sha256"`
	OutputBytes                 int64   `json:"output_bytes"`
	Resolution                  []int   `json:"resolution"`
	Opset                       int     `json:"opset"`
	OutputFinite                bool    `json:"output_finite"`
	ParityMaxAbs                float64 `json:"parity_max_abs"`
	BuildElapsedMS              float64 `json:"build_elapsed_ms"`
	ProcessPeakRSSBytes         int64   `json:"process_peak_rss_bytes"`
	ProcessPeakRSSScope         string  `json:"process_peak_rss_scope"`
	ProcessPeakRSSAfterLoad     int64   `json:"process_peak_rss_after_model_load_bytes"`
	ProcessPeakRSSAfter512      int64   `json:"process_peak_rss_after_512_probe_bytes"`
	ProcessPeakRSSAfterExport   int64   `json:"process_peak_rss_after_onnx_export_bytes"`
	ProcessPeakRSSAfterParity   int64   `json:"process_peak_rss_after_runtime_parity_bytes"`
	UpstreamUtilsSourceSHA256   string  `json:"upstream_utils_source_sha256"`
	UpstreamUtilsPreparedSHA256 string  `json:"upstream_utils_prepared_sha256"`
	SourcePreparation           string  `json:"source_preparation"`
	ReferenceONNXSHA256         string  `json:"reference_onnx_sha256"`
	ReferenceProbeResolution    []int   `json:"reference_probe_resolution"`
	ReferenceProbeMaxAbs        float64 `json:"reference_probe_max_abs"`
	ReferenceProbeTolerance     float64 `json:"reference_probe_tolerance"`
}

// Export and subsequent readiness observations use the same receipt. A
// model can become ready only for the exact bytes accepted at publication.
func (p BuildProfile) verifyExport(outputPath, receiptPath string) (string, error) {
	r, err := readBuildReceipt(receiptPath)
	if err != nil {
		return "", err
	}
	sum, size, err := hashFile(outputPath)
	if err != nil {
		return "", fmt.Errorf("models: hash exported ONNX: %w", err)
	}
	if !r.matchesInputs(p) || !r.withinBudget() || !r.matchesReference() || !r.matchesOutput(p, sum, size) {
		return sum, fmt.Errorf("models: LaMa exporter receipt does not match the closed build profile")
	}
	if p.OutputSHA256 != "" && p.OutputSHA256 != sum {
		return sum, fmt.Errorf("models: built ONNX checksum mismatch: expected %s got %s", p.OutputSHA256, sum)
	}
	return sum, nil
}

func (r buildReceipt) matchesInputs(p BuildProfile) bool {
	return r.Schema == "vrooli.image-tools.lama-onnx-build/v2" &&
		r.SourceArchiveSHA256 == p.SourceSHA256 && r.CheckpointSHA256 == p.CheckpointSHA256 &&
		r.CheckpointBytes == 204348820 && r.CheckpointKeyPrefix == lamaCheckpointKeyPrefix &&
		r.UpstreamUtilsSourceSHA256 == lamaUtilsSourceSHA256 &&
		r.UpstreamUtilsPreparedSHA256 == lamaUtilsPreparedSHA256 && r.SourcePreparation == lamaSourcePreparation
}

func (r buildReceipt) withinBudget() bool {
	return r.CapacityClaimBytes == lamaBuildRAMBytes && r.CPUClaimMillicores == lamaBuildCPUMillicores &&
		r.TorchThreadLimit == 2 && r.OperationCPUWeight == 100 && r.CPUQuotaMillicores == 0 &&
		r.ProcessPeakRSSScope == "single exporter process kernel high-water mark; excludes other cgroup processes" &&
		r.ProcessPeakRSSBytes <= lamaBuildRAMBytes &&
		min(r.ProcessPeakRSSBytes, r.ProcessPeakRSSAfterLoad, r.ProcessPeakRSSAfter512, r.ProcessPeakRSSAfterExport, r.ProcessPeakRSSAfterParity) > 0
}

func (r buildReceipt) matchesReference() bool {
	return r.ReferenceONNXSHA256 == lamaReferenceONNXSHA256 &&
		slices.Equal(r.ReferenceProbeResolution, []int{512, 512}) &&
		r.ReferenceProbeMaxAbs <= lamaReferenceTolerance &&
		r.ReferenceProbeTolerance == lamaReferenceTolerance
}

func (r buildReceipt) matchesOutput(p BuildProfile, sum string, size int64) bool {
	return r.OutputSHA256 == sum && r.OutputBytes == size && r.OutputFinite &&
		r.ParityMaxAbs <= 0.05 && r.Opset == p.Opset && p.Opset == lamaOpset &&
		p.Resolution == lamaResolution && slices.Equal(r.Resolution, []int{p.Resolution, p.Resolution})
}

// BuildReadyForRecord reports whether an already-installed build-profile record
// has a complete, checksum-matching export receipt. Callers that have already
// loaded the install record can project build readiness without a second query.
func (in *Installer) BuildReadyForRecord(m Model, rec InstallRecord) bool {
	if in == nil || m.BuildProfile == nil || !m.InstalledAt(rec) {
		return false
	}
	_, ready := buildOutputReady(m.BuildProfile, rec.Path)
	return ready
}

func buildInputsReady(profile *BuildProfile, dir string) bool {
	return profile != nil && dir != "" && profile.validateInputs(dir) == nil
}

func (p BuildProfile) validateInputs(dir string) error {
	sourcePath := filepath.Join(dir, p.SourceAsset)
	checkpointPath := filepath.Join(dir, p.CheckpointAsset)
	if err := requireSHA256(sourcePath, p.SourceSHA256); err != nil {
		return fmt.Errorf("models: build source validation: %w", err)
	}
	if err := requireSHA256(checkpointPath, p.CheckpointSHA256); err != nil {
		return fmt.Errorf("models: build checkpoint validation: %w", err)
	}
	return nil
}

func buildOutputReady(profile *BuildProfile, dir string) (string, bool) {
	if profile == nil {
		return "", false
	}

	sum, err := profile.verifyExport(filepath.Join(dir, profile.OutputFilename), filepath.Join(dir, buildProvenance))
	return sum, err == nil
}

func readBuildReceipt(path string) (buildReceipt, error) {
	var receipt buildReceipt
	data, err := os.ReadFile(path)
	if err != nil {
		return receipt, err
	}
	if err := json.Unmarshal(data, &receipt); err != nil {
		return receipt, err
	}
	return receipt, nil
}

func hashFile(path string) (string, int64, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return "", 0, err
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(hash.Sum(nil)), info.Size(), nil
}

func requireSHA256(path, expected string) error {
	got, _, err := hashFile(path)
	if err != nil {
		return err
	}
	if !strings.EqualFold(got, expected) {
		return fmt.Errorf("SHA-256 mismatch: expected %s got %s", expected, got)
	}
	return nil
}
