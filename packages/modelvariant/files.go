package modelvariant

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"sort"
)

// VerifyPlanFiles checks that every pinned input still exists at its declared
// path and byte length. When verifyDigests is true it also rehashes the bytes;
// that is intentionally opt-in because model artifacts are large and the plan
// digest already binds the declared content.
//
// Rights receipts are always hashed because they are small and their bytes are
// the evidence a reviewer signed off on.
func VerifyPlanFiles(plan Plan, verifyDigests bool) error {
	seen := map[string]bool{}
	for _, file := range planInputFiles(plan) {
		if seen[file.Path] {
			continue
		}
		seen[file.Path] = true
		if err := verifyFilePin(file, verifyDigests); err != nil {
			return err
		}
	}
	for _, rights := range planRights(plan) {
		if seen[rights.Ref] {
			continue
		}
		seen[rights.Ref] = true
		if err := verifyRightsPin(rights); err != nil {
			return err
		}
	}
	return nil
}

// VerifyDatasetFiles checks every split file and the dataset rights receipt.
// When verifyDigests is false it still checks existence, regular-file shape, and
// exact byte length; a dataset owner should use the default true path before a
// training run.
func VerifyDatasetFiles(d DatasetManifest, verifyDigests bool) error {
	if err := ValidateDataset(d); err != nil {
		return err
	}
	names := make([]string, 0, len(d.Splits))
	for name := range d.Splits {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		for _, file := range d.Splits[name].Files {
			if err := verifyFilePin(file, verifyDigests); err != nil {
				return fmt.Errorf("split %s: %w", name, err)
			}
		}
	}
	if err := verifyRightsPin(d.Rights); err != nil {
		return fmt.Errorf("dataset rights: %w", err)
	}
	return nil
}

func planInputFiles(plan Plan) []FilePin {
	out := append([]FilePin(nil), plan.Base.Files...)
	if plan.Dataset != nil {
		out = append(out, plan.Dataset.Files...)
	}
	if plan.Adapter != nil {
		out = append(out, plan.Adapter.Files...)
	}
	if plan.Teacher != nil {
		out = append(out, plan.Teacher.Files...)
	}
	return out
}

func planRights(plan Plan) []RightsPin {
	out := []RightsPin{plan.BaseRights, plan.Rights}
	if plan.DatasetRights != nil {
		out = append(out, *plan.DatasetRights)
	}
	if plan.Adapter != nil {
		out = append(out, plan.Adapter.Rights)
	}
	if plan.Teacher != nil {
		out = append(out, plan.Teacher.Rights)
	}
	return out
}

func verifyFilePin(file FilePin, verifyDigest bool) error {
	info, err := os.Lstat(file.Path)
	if err != nil {
		return fmt.Errorf("%w: pinned file %s is unavailable: %v", ErrInvalidPlan, file.Path, err)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%w: pinned file %s must be a regular non-symlink file", ErrInvalidPlan, file.Path)
	}
	if info.Size() != file.Bytes {
		return fmt.Errorf("%w: pinned file %s is %d bytes, expected %d", ErrInvalidPlan, file.Path, info.Size(), file.Bytes)
	}
	if !verifyDigest {
		return nil
	}
	digest, err := hashFile(file.Path)
	if err != nil {
		return fmt.Errorf("%w: hash pinned file %s: %v", ErrInvalidPlan, file.Path, err)
	}
	if digest != file.SHA256 {
		return fmt.Errorf("%w: pinned file %s digest is %s, expected %s", ErrInvalidPlan, file.Path, digest, file.SHA256)
	}
	return nil
}

func verifyRightsPin(rights RightsPin) error {
	if err := validateRightsPin(rights, false); err != nil {
		return err
	}
	info, err := os.Lstat(rights.Ref)
	if err != nil {
		return fmt.Errorf("%w: rights receipt %s is unavailable: %v", ErrInvalidPlan, rights.Ref, err)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%w: rights receipt %s must be a regular non-symlink file", ErrInvalidPlan, rights.Ref)
	}
	digest, err := hashFile(rights.Ref)
	if err != nil {
		return fmt.Errorf("%w: hash rights receipt %s: %v", ErrInvalidPlan, rights.Ref, err)
	}
	if digest != rights.SHA256 {
		return fmt.Errorf("%w: rights receipt %s digest is %s, expected %s", ErrInvalidPlan, rights.Ref, digest, rights.SHA256)
	}
	return nil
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
