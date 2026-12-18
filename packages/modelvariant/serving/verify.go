package serving

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// VerificationSchema identifies a read-only serving preflight.
const VerificationSchema = "model-variant-serving-verification/v1"

// Verification reports whether a serving plan can still be applied and
// rolled back. It never writes, restarts, or routes.
type Verification struct {
	Schema          string           `json:"schema"`
	Target          string           `json:"target"`
	Role            string           `json:"role"`
	VariantID       string           `json:"variant_id"`
	PolicyPath      string           `json:"policy_path"`
	CandidatePath   string           `json:"candidate_path"`
	BackupPath      string           `json:"backup_path"`
	PolicyMatches   bool             `json:"policy_matches"`
	CandidateMatch  bool             `json:"candidate_matches"`
	CandidateValid  bool             `json:"candidate_valid"`
	ArtifactPresent bool             `json:"artifact_present"`
	ArtifactMatches bool             `json:"artifact_matches"`
	BackupPresent   bool             `json:"backup_present"`
	BackupMatches   bool             `json:"backup_matches"`
	RollbackReady   bool             `json:"rollback_ready"`
	Companions      []CompanionCheck `json:"companions,omitempty"`
	CompanionsReady bool             `json:"companions_ready"`
	Ready           bool             `json:"ready"`
	Warnings        []string         `json:"warnings,omitempty"`
	CheckedAt       time.Time        `json:"checked_at"`
}

// Verify checks the exact preconditions Apply and Rollback rely on. A missing
// backup is normal before the first apply; it is rollback-ready when the policy
// still matches and the backup directory exists.
func Verify(plan Plan, now time.Time) (Verification, error) {
	if err := validatePlan(plan); err != nil {
		return Verification{}, err
	}
	verification := Verification{
		Schema: VerificationSchema, Target: plan.Target, Role: plan.Role, VariantID: plan.VariantID,
		PolicyPath: plan.PolicyPath, CandidatePath: plan.CandidatePath, BackupPath: plan.BackupPath,
		Warnings: append([]string(nil), plan.Warnings...), CheckedAt: now.UTC(),
	}
	current, err := readBounded(plan.PolicyPath)
	if err != nil {
		return verification, err
	}
	verification.PolicyMatches = sha256Hex(current) == plan.BeforeSHA256

	candidate, err := readBounded(plan.CandidatePath)
	if err != nil {
		return verification, err
	}
	verification.CandidateMatch = sha256Hex(candidate) == plan.CandidateSHA256
	if verification.CandidateMatch {
		verification.CandidateValid = validateCandidatePolicy(plan, candidate) == nil
	}

	if plan.ArtifactPath != "" {
		if info, err := os.Stat(plan.ArtifactPath); err == nil && info.Mode().IsRegular() {
			verification.ArtifactPresent = true
			if digest, readErr := hashFile(plan.ArtifactPath); readErr == nil {
				verification.ArtifactMatches = digest == plan.ArtifactSHA256 && info.Size() == plan.ArtifactBytes
			}
		}
	}

	if backup, err := readBounded(plan.BackupPath); err == nil {
		verification.BackupPresent = true
		verification.BackupMatches = sha256Hex(backup) == plan.BeforeSHA256
	} else if !os.IsNotExist(err) {
		return verification, err
	}
	backupDir := filepath.Dir(plan.BackupPath)
	if info, err := os.Stat(backupDir); err == nil && info.IsDir() {
		verification.RollbackReady = verification.PolicyMatches && (!verification.BackupPresent || verification.BackupMatches)
	}

	verification.CompanionsReady = true
	for _, companion := range plan.Companions {
		check, err := verifyCompanion(companion)
		if err != nil {
			return verification, err
		}
		verification.Companions = append(verification.Companions, check)
		if !check.Ready {
			verification.CompanionsReady = false
			verification.Warnings = append(verification.Warnings, fmt.Sprintf("companion %s is neither the planned before state nor the candidate", companion.Path))
		}
	}

	verification.Ready = verification.PolicyMatches && verification.CandidateMatch && verification.CandidateValid &&
		(plan.ArtifactPath == "" || (verification.ArtifactPresent && verification.ArtifactMatches)) &&
		verification.RollbackReady && verification.CompanionsReady
	if !verification.PolicyMatches {
		verification.Warnings = append(verification.Warnings, "policy bytes changed since the serving plan was written")
	}
	if !verification.CandidateMatch {
		verification.Warnings = append(verification.Warnings, "candidate policy bytes do not match the plan digest")
	}
	if verification.CandidateMatch && !verification.CandidateValid {
		verification.Warnings = append(verification.Warnings, "candidate policy is valid JSON but does not bind the planned role/model/artifact")
	}
	if plan.ArtifactPath != "" && !verification.ArtifactMatches {
		verification.Warnings = append(verification.Warnings, "artifact file is missing or does not match its pin")
	}
	if verification.BackupPresent && !verification.BackupMatches {
		verification.Warnings = append(verification.Warnings, "existing backup does not match the pre-plan policy digest")
	}
	if !verification.RollbackReady {
		verification.Warnings = append(verification.Warnings, "backup directory is unavailable, so apply would not be rollback-ready")
	}
	return verification, nil
}

func hashFile(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}
