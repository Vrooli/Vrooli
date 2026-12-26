package evaluator

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// CaptureFile binds a retained observation to its deployment layer. Files are
// read-only inputs; their digest is carried into the report for reproducibility.
type CaptureFile struct {
	ID          string   `json:"id"`
	Layer       string   `json:"layer"`
	Observer    string   `json:"observer"`
	Status      string   `json:"status,omitempty"` // captured or unavailable
	Limitations []string `json:"limitations,omitempty"`
	Path        string   `json:"path"`
}

type CaptureEvidence struct {
	ID    string        `json:"id"`
	Files []CaptureFile `json:"files"`
}

// CaptureAssessment is a reproducible retained-evidence inventory. Its score
// measures only how many of the seven layers have at least one supplied file.
type CaptureAssessment struct {
	Version             string               `json:"version"`
	EvidenceID          string               `json:"evidence_id"`
	LayerCoverageScore  float64              `json:"layer_coverage_score"`
	CoveredLayerCount   int                  `json:"covered_layer_count"`
	LayerCount          int                  `json:"layer_count"`
	Receipts            []CaptureReceipt     `json:"receipts"`
	ObserverCoverage    map[string][]string  `json:"observer_coverage"`
	ResidualRiskByLayer map[string]string    `json:"residual_risk_by_layer"`
	SeededLinkFindings  []MetadataPairResult `json:"seeded_link_findings,omitempty"`
	SeededLinkSource    string               `json:"seeded_link_source,omitempty"`
	ClaimBoundary       string               `json:"claim_boundary"`
}

func EvaluateCaptureAssessment(root string, evidence CaptureEvidence, seededPairs []MetadataPair) (CaptureAssessment, error) {
	receipts, coverage, err := IngestCaptures(root, evidence)
	if err != nil {
		return CaptureAssessment{}, err
	}
	findings, err := EvaluateMetadataPairs(seededPairs)
	if err != nil {
		return CaptureAssessment{}, err
	}
	covered := 0
	for _, layer := range requiredLayers {
		if len(coverage[layer]) > 0 {
			covered++
		}
	}
	source := ""
	if len(findings) > 0 {
		source = "privacy study phase 10 fabricated metadata regression pairs; independent of capture receipts and not a finding about those captures"
	}
	return CaptureAssessment{Version: "ci2-capture-assessment/v1", EvidenceID: evidence.ID, LayerCoverageScore: float64(covered) / float64(len(requiredLayers)), CoveredLayerCount: covered, LayerCount: len(requiredLayers), Receipts: receipts, ObserverCoverage: coverage, ResidualRiskByLayer: layerResidualsWithReceipts(coverage, receipts), SeededLinkFindings: findings, SeededLinkSource: source, ClaimBoundary: "Capture coverage and exact metadata joins are bounded evidence indicators. They establish neither complete observer visibility nor anonymity/untraceability."}, nil
}

type CaptureReceipt struct {
	ID          string   `json:"id"`
	Layer       string   `json:"layer"`
	Status      string   `json:"status"`
	Limitations []string `json:"limitations,omitempty"`
	SHA256      string   `json:"sha256"`
	Bytes       int64    `json:"bytes"`
}

// MetadataPair is a narrowly scoped exact-equality linkage comparison. It is
// intended for public metadata observed across two synthetic deployments; a
// matching field means only that the supplied values match.
type MetadataPair struct {
	ID    string            `json:"id"`
	Left  map[string]string `json:"left"`
	Right map[string]string `json:"right"`
}

type MetadataPairResult struct {
	ID             string   `json:"id"`
	Linked         bool     `json:"linked"`
	MatchedFields  []string `json:"matched_fields"`
	Interpretation string   `json:"interpretation"`
}

// EvaluateMetadataPairs scores the phase-10 public metadata join fixture. It
// never interprets a join as identity, ownership, control, or anonymity.
func EvaluateMetadataPairs(pairs []MetadataPair) ([]MetadataPairResult, error) {
	allowed := map[string]bool{"signer_pseudonym": true, "item_id": true, "content_digest": true}
	seen := map[string]bool{}
	results := make([]MetadataPairResult, 0, len(pairs))
	for _, pair := range pairs {
		if pair.ID == "" || seen[pair.ID] || len(pair.Left) != len(allowed) || len(pair.Right) != len(allowed) {
			return nil, fmt.Errorf("metadata pair needs a unique id and exactly the declared fields")
		}
		seen[pair.ID] = true
		result := MetadataPairResult{ID: pair.ID, MatchedFields: []string{}, Interpretation: "Exact shared metadata fields link these two records only; this does not establish human identity or untraceability."}
		for field := range allowed {
			left, lok := pair.Left[field]
			right, rok := pair.Right[field]
			if !lok || !rok || strings.TrimSpace(left) == "" || strings.TrimSpace(right) == "" {
				return nil, fmt.Errorf("metadata pair %q missing non-empty field %q", pair.ID, field)
			}
			if left == right {
				result.MatchedFields = append(result.MatchedFields, field)
			}
		}
		sort.Strings(result.MatchedFields)
		result.Linked = len(result.MatchedFields) > 0
		results = append(results, result)
	}
	return results, nil
}

// IngestCaptures verifies retained capture bytes and produces layer coverage
// receipts. It never interprets a capture as proof that unobserved fields are
// absent; that distinction is surfaced as per-layer residual risk.
func IngestCaptures(root string, evidence CaptureEvidence) ([]CaptureReceipt, map[string][]string, error) {
	if strings.TrimSpace(evidence.ID) == "" || len(evidence.Files) == 0 {
		return nil, nil, fmt.Errorf("capture evidence id and at least one file are required")
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return nil, nil, err
	}
	rootAbs, err = filepath.EvalSymlinks(rootAbs)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve evidence root: %w", err)
	}
	seen := map[string]bool{}
	receipts := make([]CaptureReceipt, 0, len(evidence.Files))
	coverage := map[string][]string{}
	for _, f := range evidence.Files {
		status := f.Status
		if status == "" {
			status = "captured"
		}
		if f.ID == "" || f.Observer == "" || !contains(requiredLayers, f.Layer) || seen[f.ID] {
			return nil, nil, fmt.Errorf("capture id, unique id, observer, and supported layer are required: %+v", f)
		}
		if status != "captured" && status != "unavailable" {
			return nil, nil, fmt.Errorf("capture %q has unsupported status %q", f.ID, status)
		}
		seen[f.ID] = true
		path := f.Path
		if !filepath.IsAbs(path) {
			path = filepath.Join(rootAbs, path)
		}
		abs, err := filepath.Abs(path)
		if err != nil {
			return nil, nil, err
		}
		abs, err = filepath.EvalSymlinks(abs)
		if err != nil {
			return nil, nil, fmt.Errorf("resolve capture %q: %w", f.ID, err)
		}
		rel, err := filepath.Rel(rootAbs, abs)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return nil, nil, fmt.Errorf("capture %q escapes evidence root", f.ID)
		}
		file, err := os.Open(abs)
		if err != nil {
			return nil, nil, fmt.Errorf("open capture %q: %w", f.ID, err)
		}
		h := sha256.New()
		n, copyErr := io.Copy(h, file)
		closeErr := file.Close()
		if copyErr != nil {
			return nil, nil, copyErr
		}
		if closeErr != nil {
			return nil, nil, closeErr
		}
		receipts = append(receipts, CaptureReceipt{ID: f.ID, Layer: f.Layer, Status: status, Limitations: uniqueSorted(append([]string(nil), f.Limitations...)), SHA256: hex.EncodeToString(h.Sum(nil)), Bytes: n})
		if status == "captured" {
			coverage[f.Layer] = append(coverage[f.Layer], f.Observer)
		}
	}
	sort.Slice(receipts, func(i, j int) bool { return receipts[i].ID < receipts[j].ID })
	for layer, observers := range coverage {
		coverage[layer] = uniqueSorted(observers)
	}
	return receipts, coverage, nil
}

// LayerResiduals states exactly which deployment layers have retained capture
// evidence. A receipt proves bytes were read, not that the observer set is complete.
func LayerResiduals(coverage map[string][]string) map[string]string {
	out := make(map[string]string, len(requiredLayers))
	for _, layer := range requiredLayers {
		if len(coverage[layer]) == 0 {
			out[layer] = "no retained capture supplied; exposure is unknown"
		} else {
			out[layer] = "capture supplied; observer completeness and unrecorded fields remain unknown"
		}
	}
	return out
}

func layerResidualsWithReceipts(coverage map[string][]string, receipts []CaptureReceipt) map[string]string {
	out := LayerResiduals(coverage)
	for _, r := range receipts {
		if r.Status == "unavailable" && len(coverage[r.Layer]) == 0 {
			out[r.Layer] = "availability failure evidence recorded; no deployment capture exists, so exposure remains unknown"
		}
		if len(r.Limitations) > 0 {
			out[r.Layer] += "; evidence limitation: " + strings.Join(r.Limitations, "; ")
		}
	}
	return out
}
