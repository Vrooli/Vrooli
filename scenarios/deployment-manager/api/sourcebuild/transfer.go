package sourcebuild

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	component "github.com/vrooli/vrooli/packages/desktop-component"
)

func bareDigest(value string) bool {
	value = strings.TrimSpace(value)
	return len(value) == 64 && value == strings.ToLower(value) && strings.Trim(value, "0123456789abcdef") == ""
}

// TransferStage returns the content of one verified signed source stage through
// an opaque, single-use handle issued by Bind. It accepts no paths and never
// looks up a digest supplied by a caller: the handle, actor, review, publisher
// proof, exact digest/size, startup attestation and stored binding are rechecked
// before any bytes leave the owner.
func (s *Service) TransferStage(ctx context.Context, req StageTransferRequest) (StageTransferResponse, error) {
	if s == nil || s.authorize == nil {
		return StageTransferResponse{}, newError(CodeUnauthorized, "source build work authorization is not configured", nil)
	}
	if err := s.authorize(ctx, Request{}); err != nil {
		return StageTransferResponse{}, &Error{Code: CodeUnauthorized, Message: "source build requires work authorization", Err: err}
	}
	actor, ok := currentStageActor(ctx)
	if !ok {
		return StageTransferResponse{}, newError(CodeUnauthorized, "a verified account is required to receive a verified source stage", nil)
	}
	req.StageHandle = strings.TrimSpace(req.StageHandle)
	req.ExecutionReviewSHA256 = strings.TrimSpace(req.ExecutionReviewSHA256)
	req.ArtifactSHA256 = strings.TrimSpace(req.ArtifactSHA256)
	req.EntryName = strings.TrimSpace(req.EntryName)
	req.EntrySHA256 = strings.TrimSpace(req.EntrySHA256)
	if !validStageHandle(req.StageHandle) ||
		!bareDigest(req.ExecutionReviewSHA256) || !bareDigest(req.ArtifactSHA256) ||
		!bareDigest(req.EntrySHA256) || req.ArtifactSizeBytes <= 0 || req.ArtifactSizeBytes > maxPackageBytes ||
		req.EntryName != SignedEntryFileName {
		return StageTransferResponse{}, newError(CodeInvalidRequest, "source stage handoff request is incomplete or invalid", nil)
	}
	grant, err := s.loadStageGrant(req.StageHandle)
	if err != nil {
		return StageTransferResponse{}, err
	}
	if !actor.matches(grant.Actor) {
		return StageTransferResponse{}, newError(CodeUnauthorized, "source stage handoff belongs to another account", nil)
	}
	if req.ExecutionReviewSHA256 != grant.ExecutionReviewSHA256 ||
		req.ArtifactSHA256 != grant.ArtifactSHA256 || req.ArtifactSizeBytes != grant.ArtifactSizeBytes ||
		req.EntryName != grant.EntryName || req.EntrySHA256 != grant.EntrySHA256 ||
		req.StartupProof != grant.StartupProof {
		return StageTransferResponse{}, newError(CodeVerificationFailed, "source stage handoff request does not match the verified stage", nil)
	}
	binding, err := s.loadBinding(grant.ExecutionReviewSHA256, grant.ArtifactSHA256)
	if err != nil {
		return StageTransferResponse{}, err
	}
	if !stageGrantMatchesBinding(grant, binding) {
		return StageTransferResponse{}, newError(CodeVerificationFailed, "source stage handoff does not match the immutable reviewed build binding", nil)
	}

	stage, err := s.OpenStage(grant.ArtifactSHA256)
	if err != nil {
		if CodeOf(err) == CodePrerequisitesMissing {
			return StageTransferResponse{}, err
		}
		return StageTransferResponse{}, newError(CodeVerificationFailed, "verified source stage is missing, changed or no longer verifies", err)
	}
	if !stage.Signed || filepath.Base(stage.EntryPath) != SignedEntryFileName {
		return StageTransferResponse{}, newError(CodeVerificationFailed, "source stage is not a verified signed release", nil)
	}
	anchorPEM, err := readPublisherAnchor(s.publisherAnchorPath)
	if err != nil {
		return StageTransferResponse{}, newError(CodeVerificationFailed, "source stage publisher anchor is unavailable", err)
	}
	signedRaw, err := readRegularSmall(stage.EntryPath, maxEntryBytes)
	if err != nil {
		return StageTransferResponse{}, newError(CodeVerificationFailed, "source stage signed entry is unreadable", err)
	}
	if sha256Hex(signedRaw) != grant.EntrySHA256 {
		return StageTransferResponse{}, newError(CodeVerificationFailed, "source stage signed entry digest does not match the handoff", nil)
	}
	var signed component.SignedEntry
	if err := decodeStrict(signedRaw, &signed); err != nil {
		return StageTransferResponse{}, newError(CodeVerificationFailed, "source stage signed entry is damaged", err)
	}
	if err := signed.Verify(anchorPEM); err != nil {
		return StageTransferResponse{}, newError(CodeVerificationFailed, "source stage publisher proof does not verify", err)
	}
	entry := signed.Entry
	if entry.Kind != component.KindApp || entry.ID != grant.Scenario || entry.Owner != grant.Scenario ||
		entry.Version != grant.Version || entry.SHA256 != grant.ArtifactSHA256 ||
		entry.Size != grant.ArtifactSizeBytes || entry.TreeSHA256 != grant.TreeSHA256 {
		return StageTransferResponse{}, newError(CodeVerificationFailed, "source stage signed identity does not match the reviewed build", nil)
	}
	archiveRaw, err := readRegularSmall(stage.ArchivePath, maxPackageBytes)
	if err != nil || int64(len(archiveRaw)) != grant.ArtifactSizeBytes || sha256Hex(archiveRaw) != grant.ArtifactSHA256 {
		return StageTransferResponse{}, newError(CodeVerificationFailed, "source stage archive digest or size does not match the verified stage", err)
	}

	var startupRaw []byte
	if grant.StartupProof {
		if !entry.HasDesktopProof() {
			return StageTransferResponse{}, newError(CodeVerificationFailed, "source stage is missing its signed desktop startup attestation", nil)
		}
		if _, err := os.Lstat(filepath.Join(stage.Dir, StartCheckFileName)); err != nil {
			return StageTransferResponse{}, newError(CodeVerificationFailed, "source stage desktop startup proof is missing", err)
		}
		if err := component.RequireStarted(stage.Dir, entry); err != nil {
			return StageTransferResponse{}, newError(CodeVerificationFailed, "source stage desktop startup proof does not match the signed release", err)
		}
		startupRaw, err = readRegularSmall(filepath.Join(stage.Dir, StartCheckFileName), maxEntryBytes)
		if err != nil {
			return StageTransferResponse{}, newError(CodeVerificationFailed, "source stage desktop startup proof is unreadable", err)
		}
	} else {
		if entry.HasDesktopProof() {
			return StageTransferResponse{}, newError(CodeVerificationFailed, "source stage startup proof state does not match the signed release", nil)
		}
		if _, err := os.Lstat(filepath.Join(stage.Dir, StartCheckFileName)); err == nil {
			return StageTransferResponse{}, newError(CodeVerificationFailed, "source stage contains an unexpected startup proof", nil)
		} else if !os.IsNotExist(err) {
			return StageTransferResponse{}, newError(CodeVerificationFailed, "source stage startup proof state cannot be inspected", err)
		}
	}

	if err := s.claimStageGrant(req.StageHandle); err != nil {
		return StageTransferResponse{}, err
	}
	response := StageTransferResponse{
		SchemaVersion:          SchemaVersion,
		StageHandle:            grant.Handle,
		ExecutionReviewSHA256:  grant.ExecutionReviewSHA256,
		Scenario:               grant.Scenario,
		Version:                grant.Version,
		Target:                 grant.Target,
		Platform:               grant.Platform,
		ArtifactSHA256:         grant.ArtifactSHA256,
		ArtifactSizeBytes:      grant.ArtifactSizeBytes,
		EntryName:              grant.EntryName,
		EntrySHA256:            grant.EntrySHA256,
		StartupProof:           grant.StartupProof,
		EntrySigned:            json.RawMessage(signedRaw),
		ComponentArchiveBase64: base64.StdEncoding.EncodeToString(archiveRaw),
	}
	if len(startupRaw) > 0 {
		response.Startup = json.RawMessage(startupRaw)
	}
	return response, nil
}
