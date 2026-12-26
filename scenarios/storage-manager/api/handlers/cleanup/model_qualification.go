package cleanup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/vrooli/packages/capacity/modelretention"

	"storage-manager/internal/providers"
)

const modelQualificationSchema = "vrooli.model-eviction-qualification/v1"

// A qualification is an operator's attestation of a successful live replay
// through the owning runtime. The named eviction must also exist in the
// owner's local journal. Binding both to the exact digest and size prevents
// a rehearsal of one artifact from granting authority for another.
type modelQualification struct {
	Resource          string    `json:"resource"`
	ModelRoot         string    `json:"model_root"`
	Model             string    `json:"model"`
	Digest            string    `json:"digest"`
	Bytes             int64     `json:"bytes"`
	EvictionOperation string    `json:"eviction_operation"`
	RestoredAt        time.Time `json:"restored_at"`
	VerifiedUseAt     time.Time `json:"verified_use_at"`
	ExpiresAt         time.Time `json:"expires_at"`
	Evidence          string    `json:"evidence"`
}

type modelQualifications struct {
	Schema         string               `json:"schema"`
	Qualifications []modelQualification `json:"qualifications"`
}

func qualifyLocalModel(ctx context.Context, candidate providers.ModelCandidate) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	configDir, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	path := filepath.Join(configDir, "vrooli", "storage-manager", "model-eviction-qualifications.json")
	paths, err := modelretention.StorePaths(candidate.Resource)
	if err != nil {
		return err
	}
	return verifyModelQualification(path, paths.ReceiptsFile, candidate, time.Now())
}

func verifyModelQualification(path, receiptsPath string, model providers.ModelCandidate, now time.Time) error {
	doc, err := readModelQualifications(path)
	if err != nil {
		return err
	}
	var match *modelQualification
	for i := range doc.Qualifications {
		item := &doc.Qualifications[i]
		if item.Resource != model.Resource || item.ModelRoot != model.ModelRoot ||
			modelretention.CanonicalName(item.Model) != modelretention.CanonicalName(model.Name) ||
			item.Digest != model.Digest || item.Bytes != model.Bytes {
			continue
		}
		if match != nil {
			return errors.New("multiple automatic eviction qualifications match this model")
		}
		match = item
	}
	if match == nil {
		return errors.New("no exact automatic eviction qualification for this model")
	}
	if !filepath.IsAbs(match.ModelRoot) || match.RestoredAt.IsZero() || match.VerifiedUseAt.Before(match.RestoredAt) || match.VerifiedUseAt.After(now) ||
		!match.ExpiresAt.After(now) || strings.TrimSpace(match.Evidence) == "" || !match.RestoredAt.Before(match.ExpiresAt) {
		return errors.New("automatic eviction qualification lacks current restore and request evidence")
	}
	receipt, found, err := modelretention.EvictionReceipt(receiptsPath, match.EvictionOperation)
	if err != nil {
		return fmt.Errorf("read qualification owner receipt: %w", err)
	}
	if !found || receipt.Status != modelretention.ReceiptEvicted || !receipt.ReacquireExact ||
		receipt.Resource != model.Resource || receipt.ModelRoot != model.ModelRoot ||
		modelretention.CanonicalName(receipt.Model) != modelretention.CanonicalName(model.Name) ||
		receipt.Digest != model.Digest || receipt.Bytes != model.Bytes ||
		receipt.At.IsZero() || !receipt.At.Before(match.RestoredAt) || !receipt.At.Before(model.InstalledAt) {
		return errors.New("automatic eviction qualification does not match a completed exact owner eviction")
	}
	if model.LastActivity.Before(match.VerifiedUseAt) {
		return errors.New("owner activity does not confirm use after the qualified restore")
	}
	return nil
}

func readModelQualifications(path string) (modelQualifications, error) {
	var doc modelQualifications
	info, err := os.Lstat(path)
	if err != nil {
		return doc, fmt.Errorf("read local model eviction qualifications: %w", err)
	}
	const maxQualificationBytes = 1 << 20
	if !info.Mode().IsRegular() || info.Size() > maxQualificationBytes {
		return doc, errors.New("invalid automatic eviction qualification file")
	}
	file, err := os.Open(path)
	if err != nil {
		return doc, err
	}
	defer file.Close()
	fdInfo, err := file.Stat()
	if err != nil {
		return doc, err
	}
	if !os.SameFile(info, fdInfo) {
		return doc, errors.New("automatic eviction qualifications changed while opening")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxQualificationBytes+1))
	if err != nil {
		return doc, err
	}
	if len(data) > maxQualificationBytes {
		return doc, errors.New("automatic eviction qualifications are too large")
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return doc, fmt.Errorf("decode automatic eviction qualifications: %w", err)
	}
	if doc.Schema != modelQualificationSchema {
		return doc, errors.New("unsupported automatic eviction qualification schema")
	}
	return doc, nil
}
