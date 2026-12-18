package serving

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// CompanionKindOllamaAcceleration is the owner manifest edit that adds or
// removes the Ollama capacity claim step for a candidate tag. It is a companion
// because the model policy is not truthful if the tag can run but the broker
// still sizes the owner for the old profile.
const CompanionKindOllamaAcceleration = "ollama-acceleration-step"

// Companion is a second owner file that must move atomically with the primary
// serving policy. The plan carries the exact before digest and a candidate
// file, so apply refuses drift and rollback can restore the exact bytes.
type Companion struct {
	Schema          string `json:"schema"`
	Path            string `json:"path"`
	Kind            string `json:"kind"`
	Label           string `json:"label,omitempty"`
	BeforePresent   bool   `json:"before_present"`
	BeforeSHA256    string `json:"before_sha256,omitempty"`
	CandidatePath   string `json:"candidate_path"`
	CandidateSHA256 string `json:"candidate_sha256"`
	BackupPath      string `json:"backup_path"`
	Note            string `json:"note,omitempty"`
}

// CompanionSchema identifies the companion record version.
const CompanionSchema = "model-variant-serving-companion/v1"

// CompanionCheck is the read-only state of one companion.
type CompanionCheck struct {
	Path             string `json:"path"`
	Kind             string `json:"kind"`
	Label            string `json:"label,omitempty"`
	BeforePresent    bool   `json:"before_present"`
	BeforeSHA256     string `json:"before_sha256,omitempty"`
	CandidateSHA256  string `json:"candidate_sha256"`
	CurrentPresent   bool   `json:"current_present"`
	CurrentSHA256    string `json:"current_sha256,omitempty"`
	MatchesBefore    bool   `json:"matches_before"`
	MatchesCandidate bool   `json:"matches_candidate"`
	Ready            bool   `json:"ready"`
}

// CompanionReceipt records what apply or rollback did to one companion.
type CompanionReceipt struct {
	Path      string `json:"path"`
	Kind      string `json:"kind"`
	Label     string `json:"label,omitempty"`
	BeforeSHA string `json:"before_sha256,omitempty"`
	AfterSHA  string `json:"after_sha256,omitempty"`
	Action    string `json:"action"` // written, removed, unchanged
}

// NewOllamaAccelerationCompanion derives the resource.json edit that adds the
// candidate tag to the Ollama VRAM claim profile. It returns nil when the step
// is already present with the requested amount.
func NewOllamaAccelerationCompanion(path, label string, amountBytes int64, outputDir string) (*Companion, error) {
	path = filepath.Clean(strings.TrimSpace(path))
	if !filepath.IsAbs(path) {
		return nil, errors.New("resource manifest path must be absolute")
	}
	label = strings.TrimSpace(label)
	if label == "" {
		return nil, errors.New("acceleration companion needs a step label")
	}
	if amountBytes <= 0 {
		return nil, errors.New("acceleration companion needs a positive VRAM amount")
	}
	outputDir = filepath.Clean(strings.TrimSpace(outputDir))
	if !filepath.IsAbs(outputDir) {
		return nil, errors.New("companion output directory must be absolute")
	}
	original, err := readBounded(path)
	if err != nil {
		return nil, fmt.Errorf("read resource manifest: %w", err)
	}
	var document map[string]any
	if err := json.Unmarshal(original, &document); err != nil {
		return nil, fmt.Errorf("decode resource manifest: %w", err)
	}
	steps, changed, err := withAccelerationStep(document, label, amountBytes)
	if err != nil {
		return nil, err
	}
	if !changed {
		return nil, nil
	}
	claim := document["acceleration"].(map[string]any)["claim"].(map[string]any)
	claim["profile"].(map[string]any)["steps"] = steps
	candidate, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return nil, err
	}
	candidate = append(candidate, '\n')
	candidateSHA := sha256Hex(candidate)
	beforeSHA := sha256Hex(original)
	if candidateSHA == beforeSHA {
		return nil, nil
	}
	if err := os.MkdirAll(outputDir, 0o700); err != nil {
		return nil, err
	}
	candidatePath := filepath.Join(outputDir, safeName(label)+"-acceleration.candidate.json")
	if err := writeAtomic(candidatePath, candidate); err != nil {
		return nil, err
	}
	return &Companion{
		Schema: CompanionSchema, Path: path, Kind: CompanionKindOllamaAcceleration, Label: label,
		BeforePresent: true, BeforeSHA256: beforeSHA,
		CandidatePath: candidatePath, CandidateSHA256: candidateSHA,
		BackupPath: filepath.Join(outputDir, safeName(label)+"-acceleration.backup-"+beforeSHA[:12]+".json"),
		Note:       "Ollama acceleration claim step for the candidate tag",
	}, nil
}

// withAccelerationStep returns the steps with label pinned to amountBytes,
// keeping the cpu fallback last. It reports whether anything changed.
func withAccelerationStep(document map[string]any, label string, amountBytes int64) ([]any, bool, error) {
	acceleration, ok := document["acceleration"].(map[string]any)
	if !ok {
		return nil, false, errors.New("resource manifest has no acceleration object")
	}
	claim, ok := acceleration["claim"].(map[string]any)
	if !ok {
		return nil, false, errors.New("resource manifest has no acceleration.claim object")
	}
	profile, ok := claim["profile"].(map[string]any)
	if !ok {
		return nil, false, errors.New("resource manifest has no acceleration.claim.profile object")
	}
	rawSteps, ok := profile["steps"].([]any)
	if !ok {
		return nil, false, errors.New("resource manifest has no acceleration.claim.profile.steps array")
	}
	existing := map[string]int64{}
	var retained []any
	for _, raw := range rawSteps {
		step, ok := raw.(map[string]any)
		if !ok {
			return nil, false, fmt.Errorf("acceleration step is not an object: %v", raw)
		}
		stepLabel := strings.TrimSpace(fmt.Sprint(step["label"]))
		amount, _ := numberValue(step["default_amount_bytes"])
		existing[stepLabel] = int64(amount)
	}
	if amount, present := existing[label]; present && amount == amountBytes {
		return rawSteps, false, nil
	}
	cpuIndex := -1
	for _, raw := range rawSteps {
		step := raw.(map[string]any)
		stepLabel := strings.TrimSpace(fmt.Sprint(step["label"]))
		if stepLabel == label {
			continue
		}
		if stepLabel == "cpu" {
			cpuIndex = len(retained)
		}
		retained = append(retained, raw)
	}
	newStep := map[string]any{"label": label, "default_amount_bytes": amountBytes}
	if cpuIndex < 0 {
		return append(retained, newStep), true, nil
	}
	updated := make([]any, 0, len(retained)+1)
	updated = append(updated, retained[:cpuIndex]...)
	updated = append(updated, newStep)
	updated = append(updated, retained[cpuIndex:]...)
	return updated, true, nil
}

func (c Companion) validate() error {
	if c.Schema != CompanionSchema {
		return errors.New("serving companion schema is unsupported")
	}
	if strings.TrimSpace(c.Kind) == "" {
		return errors.New("serving companion kind is required")
	}
	if c.Kind != CompanionKindOllamaAcceleration {
		return fmt.Errorf("serving companion kind %q is unsupported", c.Kind)
	}
	for _, path := range []string{c.Path, c.CandidatePath, c.BackupPath} {
		if !filepath.IsAbs(path) || filepath.Clean(path) != path {
			return errors.New("serving companion paths must be canonical absolute paths")
		}
	}
	if !digestPattern.MatchString(c.CandidateSHA256) {
		return errors.New("serving companion candidate digest is missing")
	}
	if c.BeforePresent {
		if !digestPattern.MatchString(c.BeforeSHA256) {
			return errors.New("serving companion before digest is missing")
		}
	} else if c.BeforeSHA256 != "" {
		return errors.New("an absent companion must not carry a before digest")
	}
	return nil
}

func applyCompanion(companion Companion) (CompanionReceipt, error) {
	candidate, err := readBounded(companion.CandidatePath)
	if err != nil {
		return CompanionReceipt{}, fmt.Errorf("read companion candidate: %w", err)
	}
	if got := sha256Hex(candidate); got != companion.CandidateSHA256 {
		return CompanionReceipt{}, fmt.Errorf("companion candidate digest mismatch (got %s)", got)
	}
	receipt := CompanionReceipt{
		Path: companion.Path, Kind: companion.Kind, Label: companion.Label,
		BeforeSHA: companion.BeforeSHA256, AfterSHA: companion.CandidateSHA256, Action: "written",
	}
	current, err := readBounded(companion.Path)
	switch {
	case err == nil:
		if !companion.BeforePresent || sha256Hex(current) != companion.BeforeSHA256 {
			if sha256Hex(current) == companion.CandidateSHA256 {
				if _, backupErr := os.Stat(companion.BackupPath); backupErr != nil {
					return CompanionReceipt{}, fmt.Errorf("companion %s is already the candidate but has no backup, so rollback is not possible", companion.Path)
				}
				receipt.Action = "unchanged"
				return receipt, nil
			}
			return CompanionReceipt{}, fmt.Errorf("companion %s changed since the plan was written", companion.Path)
		}
		if err := writeAtomic(companion.BackupPath, current); err != nil {
			return CompanionReceipt{}, fmt.Errorf("write companion backup: %w", err)
		}
	case os.IsNotExist(err):
		if companion.BeforePresent {
			return CompanionReceipt{}, fmt.Errorf("companion %s is missing but the plan recorded it present", companion.Path)
		}
	default:
		return CompanionReceipt{}, err
	}
	if err := writeAtomic(companion.Path, candidate); err != nil {
		return CompanionReceipt{}, fmt.Errorf("write companion: %w", err)
	}
	installed, err := readBounded(companion.Path)
	if err != nil || sha256Hex(installed) != companion.CandidateSHA256 {
		return CompanionReceipt{}, errors.New("installed companion digest did not match the candidate")
	}
	return receipt, nil
}

func restoreCompanion(companion Companion) (CompanionReceipt, error) {
	receipt := CompanionReceipt{
		Path: companion.Path, Kind: companion.Kind, Label: companion.Label,
		BeforeSHA: companion.BeforeSHA256, Action: "unchanged",
	}
	current, err := readBounded(companion.Path)
	currentPresent := err == nil
	if err != nil && !os.IsNotExist(err) {
		return CompanionReceipt{}, err
	}
	if companion.BeforePresent {
		backup, err := readBounded(companion.BackupPath)
		if err != nil {
			if !currentPresent || sha256Hex(current) == companion.BeforeSHA256 {
				return receipt, nil
			}
			return CompanionReceipt{}, fmt.Errorf("read companion backup: %w", err)
		}
		if got := sha256Hex(backup); got != companion.BeforeSHA256 {
			return CompanionReceipt{}, fmt.Errorf("companion backup digest mismatch (got %s)", got)
		}
		if currentPresent && sha256Hex(current) == companion.BeforeSHA256 {
			return receipt, nil
		}
		if err := writeAtomic(companion.Path, backup); err != nil {
			return CompanionReceipt{}, err
		}
		receipt.Action = "written"
		receipt.AfterSHA = companion.BeforeSHA256
		return receipt, nil
	}
	if !currentPresent {
		return receipt, nil
	}
	if sha256Hex(current) != companion.CandidateSHA256 {
		return CompanionReceipt{}, fmt.Errorf("companion %s is neither the planned candidate nor absent", companion.Path)
	}
	if err := os.Remove(companion.Path); err != nil && !os.IsNotExist(err) {
		return CompanionReceipt{}, err
	}
	receipt.Action = "removed"
	return receipt, nil
}

func verifyCompanion(companion Companion) (CompanionCheck, error) {
	check := CompanionCheck{
		Path: companion.Path, Kind: companion.Kind, Label: companion.Label,
		BeforePresent: companion.BeforePresent, BeforeSHA256: companion.BeforeSHA256,
		CandidateSHA256: companion.CandidateSHA256,
	}
	if candidate, err := readBounded(companion.CandidatePath); err != nil {
		return check, fmt.Errorf("read companion candidate: %w", err)
	} else if sha256Hex(candidate) != companion.CandidateSHA256 {
		return check, errors.New("companion candidate does not match its plan digest")
	}
	current, err := readBounded(companion.Path)
	switch {
	case err == nil:
		check.CurrentPresent = true
		check.CurrentSHA256 = sha256Hex(current)
		check.MatchesBefore = companion.BeforePresent && check.CurrentSHA256 == companion.BeforeSHA256
		check.MatchesCandidate = check.CurrentSHA256 == companion.CandidateSHA256
	case os.IsNotExist(err):
		check.MatchesBefore = !companion.BeforePresent
	default:
		return check, err
	}
	check.Ready = check.MatchesBefore || check.MatchesCandidate
	return check, nil
}
