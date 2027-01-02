package sourceexport

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"
	"time"
)

type DestinationReadback struct {
	State   string
	Receipt ApplyReceipt
}

// ReconcileDestinationPlan inspects only the paths bound to a persisted plan.
// It never writes. It distinguishes an untouched plan, an exact partial apply,
// a complete read-back, and destination drift.
func ReconcileDestinationPlan(repoRoot string, plan DestinationPlan) (DestinationReadback, error) {
	if err := validatePlanDigest(plan); err != nil {
		return DestinationReadback{}, err
	}
	root, err := filepath.EvalSymlinks(repoRoot)
	if err != nil {
		return DestinationReadback{}, fmt.Errorf("resolve destination repository: %w", err)
	}
	result := DestinationReadback{State: "prepared", Receipt: ApplyReceipt{PlanDigest: plan.Digest}}
	var foundAdd int
	allPresent := true
	for _, planned := range plan.Files {
		file := ExtractedFile{Path: planned.Path, SHA256: planned.SHA256, Mode: planned.Mode, SizeBytes: planned.SizeBytes}
		target := filepath.Join(root, filepath.FromSlash(planned.Path))
		kind, digest, mode, err := inspectTarget(root, target, planned.Path, file)
		if err != nil {
			return DestinationReadback{State: "unknown"}, err
		}
		if kind == ChangeIdentical {
			if planned.Kind == ChangeAdd {
				foundAdd++
				result.Receipt.AppliedPaths = append(result.Receipt.AppliedPaths, planned.Path)
			}
			continue
		}
		if kind != ChangeAdd || planned.Kind != ChangeAdd || digest != "" || mode != 0 {
			return DestinationReadback{State: "unknown"}, fmt.Errorf("destination drift at %q", planned.Path)
		}
		allPresent = false
	}
	if allPresent {
		result.State = "applied"
		manifest, err := json.Marshal(struct {
			PlanDigest string        `json:"plan_digest"`
			Files      []PlannedFile `json:"files"`
		}{plan.Digest, plan.Files})
		if err != nil {
			return DestinationReadback{}, err
		}
		sum := sha256.Sum256(manifest)
		result.Receipt.ManifestDigest = "sha256:" + hex.EncodeToString(sum[:])
		result.Receipt.ReadBackAt = time.Now().UTC()
	} else if foundAdd > 0 {
		result.State = "unknown"
	}
	return result, nil
}
