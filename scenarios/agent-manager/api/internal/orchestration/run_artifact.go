// This file verifies run artifact references and reads their bounded contents.
package orchestration

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"agent-manager/internal/adapters/artifact"
	"agent-manager/internal/domain"

	"github.com/google/uuid"
)

const (
	// MaxRunArtifactVerificationRefs bounds the number of requested checks in
	// one RPC. MaxRunArtifactBytes bounds work and memory per item.
	MaxRunArtifactVerificationRefs = 100
	MaxRunArtifactBytes            = 64 << 20
	MaxRunArtifactNameBytes        = 128
)

var runArtifactNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

type StoreRunArtifactInput struct {
	Type    string
	Name    string
	Content []byte
}

type StoredRunArtifact struct {
	ArtifactID  uuid.UUID
	SHA256      string
	ContentSize int64
}

// StoreRunArtifact persists exact bytes for one verified active run. The
// caller is responsible for deriving runID from the verified identity proof;
// this owner additionally checks the run still exists and is active.
func (o *Orchestrator) StoreRunArtifact(ctx context.Context, runID uuid.UUID, input StoreRunArtifactInput) (*StoredRunArtifact, error) {
	if runID == uuid.Nil {
		return nil, fmt.Errorf("run id is required")
	}
	if !validRunArtifactType(input.Type) {
		return nil, fmt.Errorf("artifact type must be one of log, validation, summary, other")
	}
	if !runArtifactNamePattern.MatchString(input.Name) || len(input.Name) > MaxRunArtifactNameBytes {
		return nil, fmt.Errorf("artifact name must be a plain filename of at most %d safe ASCII characters", MaxRunArtifactNameBytes)
	}
	if len(input.Content) > MaxRunArtifactBytes {
		return nil, fmt.Errorf("artifact content exceeds the %d byte limit", MaxRunArtifactBytes)
	}
	run, err := o.GetRun(ctx, runID)
	if err != nil {
		return nil, err
	}
	if !run.Status.IsActive() {
		return nil, fmt.Errorf("run %s is not active", runID)
	}
	if o.artifacts == nil {
		return nil, domain.NewConfigMissingError("artifacts", "artifact storage is unavailable", nil)
	}
	stored, err := o.artifacts.Store(ctx, artifact.StoreRequest{
		RunID: runID, Type: artifact.ArtifactType(input.Type), Name: input.Name,
		Content: bytes.NewReader(input.Content), ContentSize: int64(len(input.Content)),
		ContentType: "application/octet-stream",
	})
	if err != nil {
		return nil, err
	}
	if stored == nil || stored.ID == uuid.Nil || !isSHA256Hex(stored.Checksum) || stored.ContentSize != int64(len(input.Content)) {
		return nil, fmt.Errorf("artifact collector returned incomplete integrity facts")
	}
	return &StoredRunArtifact{ArtifactID: stored.ID, SHA256: strings.ToLower(stored.Checksum), ContentSize: stored.ContentSize}, nil
}

func validRunArtifactType(value string) bool {
	switch value {
	case string(artifact.ArtifactTypeLog), string(artifact.ArtifactTypeValidation), string(artifact.ArtifactTypeSummary), string(artifact.ArtifactTypeOther):
		return true
	default:
		return false
	}
}

type ArtifactVerificationRef struct {
	ArtifactID uuid.UUID
	SHA256     string
}

type ArtifactVerificationStatus string

const (
	ArtifactVerificationVerified ArtifactVerificationStatus = "verified"
	ArtifactVerificationMismatch ArtifactVerificationStatus = "mismatch"
	ArtifactVerificationUnknown  ArtifactVerificationStatus = "unknown"
)

type ArtifactVerificationReason string

const (
	ArtifactVerificationNoReason     ArtifactVerificationReason = ""
	ArtifactVerificationMissing      ArtifactVerificationReason = "missing"
	ArtifactVerificationWrongRun     ArtifactVerificationReason = "wrong_run"
	ArtifactVerificationOversize     ArtifactVerificationReason = "oversize"
	ArtifactVerificationUnreadable   ArtifactVerificationReason = "unreadable"
	ArtifactVerificationInvalidInput ArtifactVerificationReason = "invalid_input"
)

type ArtifactVerificationResult struct {
	ArtifactID   uuid.UUID
	Status       ArtifactVerificationStatus
	Reason       ArtifactVerificationReason
	ActualSHA256 string
	ContentSize  int64
}

// VerifyRunArtifacts checks only the references supplied by the caller. It
// first performs the same exact run read used by GetRun, then loads each
// artifact through the collector and streams its content through SHA-256.
// Storage paths, metadata and bytes never leave this owner boundary.
func (o *Orchestrator) VerifyRunArtifacts(ctx context.Context, runID uuid.UUID, refs []ArtifactVerificationRef) ([]ArtifactVerificationResult, error) {
	if runID == uuid.Nil {
		return nil, fmt.Errorf("run id is required")
	}
	if len(refs) == 0 || len(refs) > MaxRunArtifactVerificationRefs {
		return nil, fmt.Errorf("artifact refs must contain between 1 and %d entries", MaxRunArtifactVerificationRefs)
	}
	if _, err := o.GetRun(ctx, runID); err != nil {
		return nil, err
	}
	if o.artifacts == nil {
		return nil, domain.NewConfigMissingError("artifacts", "artifact verification is unavailable", nil)
	}

	results := make([]ArtifactVerificationResult, 0, len(refs))
	for _, ref := range refs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		result := ArtifactVerificationResult{ArtifactID: ref.ArtifactID, Status: ArtifactVerificationUnknown}
		if ref.ArtifactID == uuid.Nil || !isSHA256Hex(ref.SHA256) {
			result.Reason = ArtifactVerificationInvalidInput
			results = append(results, result)
			continue
		}
		stored, err := o.artifacts.Get(ctx, ref.ArtifactID)
		if err != nil || stored == nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if stored == nil && err == nil || errors.Is(err, sql.ErrNoRows) {
				result.Reason = ArtifactVerificationMissing
			} else {
				result.Reason = ArtifactVerificationUnreadable
			}
			results = append(results, result)
			continue
		}
		if stored.RunID != runID {
			result.Status = ArtifactVerificationMismatch
			result.Reason = ArtifactVerificationWrongRun
			results = append(results, result)
			continue
		}
		if stored.ContentSize > MaxRunArtifactBytes {
			result.Reason = ArtifactVerificationOversize
			results = append(results, result)
			continue
		}
		reader, err := o.artifacts.Read(ctx, ref.ArtifactID)
		if err != nil || reader == nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			result.Reason = ArtifactVerificationUnreadable
			results = append(results, result)
			continue
		}
		hash := sha256.New()
		written, readErr := io.Copy(hash, io.LimitReader(reader, MaxRunArtifactBytes+1))
		closeErr := reader.Close()
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if readErr != nil || closeErr != nil {
			result.Reason = ArtifactVerificationUnreadable
			results = append(results, result)
			continue
		}
		if written > MaxRunArtifactBytes {
			result.Reason = ArtifactVerificationOversize
			results = append(results, result)
			continue
		}
		actual := hex.EncodeToString(hash.Sum(nil))
		result.ActualSHA256 = actual
		result.ContentSize = written
		if strings.EqualFold(actual, ref.SHA256) {
			result.Status = ArtifactVerificationVerified
		} else {
			result.Status = ArtifactVerificationMismatch
		}
		results = append(results, result)
	}
	return results, nil
}

func isSHA256Hex(value string) bool {
	if len(value) != sha256.Size*2 || strings.TrimSpace(value) != value {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}
