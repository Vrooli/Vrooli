package sourceexport

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type ApplyAuthorizer func(targetIdentity, planDigest string) error

type ApplyReceipt struct {
	PlanDigest     string    `json:"plan_digest"`
	ManifestDigest string    `json:"manifest_digest"`
	AppliedPaths   []string  `json:"applied_paths"`
	ReadBackAt     time.Time `json:"read_back_at"`
}

// ApplyDestinationPlan writes only missing paths from a conflict-free plan.
// It requires an authorization callback bound to the plan digest. Existing
// identical files are idempotent; divergent files are never overwritten.
func ApplyDestinationPlan(repoRoot, sourceRoot string, files []ExtractedFile, plan DestinationPlan, authorize ApplyAuthorizer) (ApplyReceipt, error) {
	receipt := ApplyReceipt{PlanDigest: plan.Digest}
	if authorize == nil || strings.TrimSpace(plan.TargetIdentity) == "" || strings.TrimSpace(plan.Digest) == "" {
		return receipt, fmt.Errorf("target-bound human authorization and plan digest are required")
	}
	if err := validatePlanDigest(plan); err != nil {
		return receipt, err
	}
	if plan.ConflictCount != 0 {
		return receipt, fmt.Errorf("destination plan contains %d conflicts", plan.ConflictCount)
	}
	canonicalRoot, err := filepath.EvalSymlinks(repoRoot)
	if err != nil {
		return receipt, fmt.Errorf("resolve destination repository: %w", err)
	}
	byPath := make(map[string]ExtractedFile, len(files))
	for _, file := range files {
		if _, exists := byPath[file.Path]; exists {
			return receipt, fmt.Errorf("duplicate verified source path %q", file.Path)
		}
		byPath[file.Path] = file
	}
	if len(byPath) != len(plan.Files) {
		return receipt, fmt.Errorf("verified source manifest does not match the reviewed plan")
	}
	currentKinds := make(map[string]ChangeKind, len(plan.Files))
	for _, planned := range plan.Files {
		sourcePath, pathErr := sourceRelativePath(plan.Prefix, planned.Path)
		if pathErr != nil {
			return receipt, pathErr
		}
		file, ok := byPath[sourcePath]
		if !ok || planned.Kind == ChangeConflict || planned.SHA256 != file.SHA256 || planned.Mode != file.Mode || planned.SizeBytes != file.SizeBytes {
			return receipt, fmt.Errorf("destination plan is inconsistent at %q", planned.Path)
		}
		if err := validateSourceFile(sourceRoot, file); err != nil {
			return receipt, err
		}
		kind, digest, mode, err := inspectTarget(canonicalRoot, filepath.Join(canonicalRoot, filepath.FromSlash(planned.Path)), planned.Path, file)
		if err != nil {
			return receipt, err
		}
		if kind == ChangeIdentical {
			currentKinds[planned.Path] = kind
			continue
		}
		if kind != ChangeAdd || planned.Kind != ChangeAdd || digest != "" || mode != 0 {
			return receipt, fmt.Errorf("destination changed since plan review at %q", planned.Path)
		}
		currentKinds[planned.Path] = kind
	}
	if err := authorize(plan.TargetIdentity, plan.Digest); err != nil {
		return receipt, fmt.Errorf("human confirmation was refused: %w", err)
	}
	for _, planned := range plan.Files {
		if currentKinds[planned.Path] == ChangeIdentical {
			continue
		}
		sourcePath, _ := sourceRelativePath(plan.Prefix, planned.Path)
		file := byPath[sourcePath]
		content, err := readVerifiedSource(sourceRoot, file)
		if err != nil {
			return receipt, err
		}
		if err := secureCreateFileNoReplace(canonicalRoot, planned.Path, content, file.Mode); err != nil {
			// A competing writer may have completed this exact path after the
			// preflight. Accept only an exact content and mode read-back.
			kind, digest, mode, inspectErr := inspectTarget(canonicalRoot, filepath.Join(canonicalRoot, filepath.FromSlash(planned.Path)), planned.Path, file)
			if inspectErr != nil || kind != ChangeIdentical || digest != file.SHA256 || mode != file.Mode {
				return receipt, fmt.Errorf("apply destination path %q: %w", planned.Path, err)
			}
			continue
		}
		receipt.AppliedPaths = append(receipt.AppliedPaths, planned.Path)
	}
	for _, planned := range plan.Files {
		sourcePath, _ := sourceRelativePath(plan.Prefix, planned.Path)
		file := byPath[sourcePath]
		kind, digest, mode, err := inspectTarget(canonicalRoot, filepath.Join(canonicalRoot, filepath.FromSlash(planned.Path)), planned.Path, file)
		if err != nil || kind != ChangeIdentical || digest != file.SHA256 || mode != file.Mode {
			return receipt, fmt.Errorf("destination read-back differs from source manifest at %q", planned.Path)
		}
	}
	manifest, err := json.Marshal(struct {
		PlanDigest string        `json:"plan_digest"`
		Files      []PlannedFile `json:"files"`
	}{PlanDigest: plan.Digest, Files: plan.Files})
	if err != nil {
		return receipt, err
	}
	sum := sha256.Sum256(manifest)
	receipt.ManifestDigest = "sha256:" + hex.EncodeToString(sum[:])
	receipt.ReadBackAt = time.Now().UTC()
	return receipt, nil
}

func validatePlanDigest(plan DestinationPlan) error {
	if strings.TrimSpace(plan.TargetIdentity) == "" || strings.TrimSpace(plan.Prefix) != plan.Prefix || plan.ConflictCount != 0 || plan.AddCount+plan.SameCount+plan.ConflictCount != len(plan.Files) {
		return fmt.Errorf("destination plan counts are inconsistent")
	}
	adds, same := 0, 0
	prior := ""
	for _, file := range plan.Files {
		if err := validateTargetPath(file.Path, false); err != nil {
			return err
		}
		if prior != "" && prior >= file.Path {
			return fmt.Errorf("destination plan paths are not unique and sorted")
		}
		prior = file.Path
		if _, err := sourceRelativePath(plan.Prefix, file.Path); err != nil {
			return err
		}
		if file.Mode&^uint32(0o777) != 0 || file.SizeBytes < 0 || strings.TrimSpace(file.SHA256) == "" {
			return fmt.Errorf("destination plan has invalid source metadata at %q", file.Path)
		}
		switch file.Kind {
		case ChangeAdd:
			adds++
		case ChangeIdentical:
			same++
		default:
			return fmt.Errorf("destination plan contains unsupported change kind at %q", file.Path)
		}
	}
	if adds != plan.AddCount || same != plan.SameCount {
		return fmt.Errorf("destination plan counts do not match its files")
	}
	identity, err := json.Marshal(struct {
		TargetIdentity string        `json:"target_identity"`
		Prefix         string        `json:"prefix"`
		Files          []PlannedFile `json:"files"`
	}{TargetIdentity: plan.TargetIdentity, Prefix: plan.Prefix, Files: plan.Files})
	if err != nil {
		return err
	}
	sum := sha256.Sum256(identity)
	if plan.Digest != "sha256:"+hex.EncodeToString(sum[:]) {
		return fmt.Errorf("destination plan digest is invalid")
	}
	return nil
}

func validateSourceFile(root string, file ExtractedFile) error {
	if err := validateTargetPath(file.Path, false); err != nil {
		return err
	}
	if file.Mode&^uint32(0o777) != 0 || file.SizeBytes < 0 || strings.TrimSpace(file.SHA256) == "" {
		return fmt.Errorf("verified source manifest contains invalid entry %q", file.Path)
	}
	digest, size, mode, err := digestRegularFile(filepath.Join(root, filepath.FromSlash(file.Path)), root)
	if err != nil {
		return fmt.Errorf("read verified source file %q: %w", file.Path, err)
	}
	if digest != file.SHA256 || size != file.SizeBytes || mode != file.Mode {
		return fmt.Errorf("private source snapshot changed after verification: %q", file.Path)
	}
	return nil
}

func sourceRelativePath(prefix, target string) (string, error) {
	if err := validateTargetPath(target, false); err != nil {
		return "", err
	}
	if prefix == "" {
		return target, nil
	}
	if err := validateTargetPath(prefix, false); err != nil {
		return "", err
	}
	base := prefix + "/"
	if !strings.HasPrefix(target, base) {
		return "", fmt.Errorf("planned target %q is outside its reviewed prefix", target)
	}
	return strings.TrimPrefix(target, base), nil
}

func readVerifiedSource(root string, file ExtractedFile) ([]byte, error) {
	if err := validateSourceFile(root, file); err != nil {
		return nil, err
	}
	path := filepath.Join(root, filepath.FromSlash(file.Path))
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read verified source file %q: %w", file.Path, err)
	}
	sum := sha256.Sum256(data)
	if int64(len(data)) != file.SizeBytes || hex.EncodeToString(sum[:]) != file.SHA256 {
		return nil, fmt.Errorf("private source snapshot changed while applying %q", file.Path)
	}
	return data, nil
}
