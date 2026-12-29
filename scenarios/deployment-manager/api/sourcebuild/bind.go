package sourcebuild

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	component "github.com/vrooli/vrooli/packages/desktop-component"
)

// Bind imports an existing signed release and binds it to an exact existing
// pinned source stage. It never signs, never accepts server paths and never
// trusts media-supplied identity without the configured publisher anchor.
func (s *Service) Bind(ctx context.Context, bindReq BindRequest) (Receipt, error) {
	if s == nil || s.authorize == nil {
		return Receipt{}, newError(CodeUnauthorized, "source build work authorization is not configured", nil)
	}
	req := bindReq.sourceRequest()
	if err := s.authorize(ctx, req); err != nil {
		return Receipt{}, &Error{Code: CodeUnauthorized, Message: "source build requires work authorization", Err: err}
	}
	req, location, err := validateRequest(req, s.localRoots)
	if err != nil {
		return Receipt{}, err
	}
	if req.ExecutionReviewSHA256 == "" {
		return Receipt{}, newError(CodeExecutionReviewRequired, "explicit execution review is required: inspect the source and pass execution_review_sha256", nil)
	}
	if len(bindReq.EntrySigned) == 0 || bindReq.ComponentArchiveB64 == "" {
		return Receipt{}, newError(CodeInvalidRequest, "signed release entry and component archive content are required", nil)
	}
	if len(bindReq.EntrySigned) > maxEntryBytes {
		return Receipt{}, newError(CodeInvalidRequest, "signed release entry exceeds the bounded size", nil)
	}
	maxEncoded := base64.StdEncoding.EncodedLen(int(maxPackageBytes)) + 1024
	if len(bindReq.ComponentArchiveB64) > maxEncoded {
		return Receipt{}, newError(CodeInvalidRequest, "signed release archive exceeds the bounded size", nil)
	}
	if s.stateDir == "" {
		return Receipt{}, newPrerequisite("deployment-manager source-build state storage is unavailable")
	}
	anchorPEM, err := readPublisherAnchor(s.publisherAnchorPath)
	if err != nil {
		return Receipt{}, newPrerequisite("source-build publisher anchor is not configured or readable for signed release import")
	}
	archiveBytes, err := base64.StdEncoding.DecodeString(bindReq.ComponentArchiveB64)
	if err != nil || len(archiveBytes) == 0 || int64(len(archiveBytes)) > maxPackageBytes {
		return Receipt{}, newError(CodeInvalidRequest, "signed release archive is not valid bounded base64", err)
	}
	tempBase := s.tempRoot
	if tempBase == "" {
		tempBase = filepath.Join(s.stateDir, "tmp")
	}
	if err := os.MkdirAll(tempBase, 0700); err != nil {
		return Receipt{}, newPrerequisite("source-build temporary workspace is unavailable: " + err.Error())
	}
	pin, repoReceipt, sourceReceipt, err := s.pin(ctx, req, location, tempBase)
	if err != nil {
		return Receipt{}, err
	}
	defer pin.cleanup()
	req.Version = sourceReceipt.ScenarioVersion
	plan := buildPlan(req)
	expectedReview, err := reviewDigest(normalizedReviewRequest(req), location, repoReceipt, sourceReceipt, plan, s.requirements(ctx, plan))
	if err != nil {
		return Receipt{}, newError(CodeInvalidRequest, "compute source build execution review digest failed", err)
	}
	if req.ExecutionReviewSHA256 != expectedReview {
		return Receipt{}, newError(CodeExecutionReviewMismatch, "source build execution review does not match the current pinned source and plan; inspect and build the pinned source first", nil)
	}

	preview, err := decodeAndVerifySigned(bindReq.EntrySigned, anchorPEM, req, plan)
	if err != nil {
		return Receipt{}, err
	}
	digest := preview.Entry.SHA256
	if len(digest) != 64 || strings.Trim(digest, "0123456789abcdef") != "" {
		return Receipt{}, newError(CodeVerificationFailed, "signed release archive digest is invalid", nil)
	}
	storedStageDir := filepath.Join(s.stateDir, "artifacts", digest)
	if _, err := openStageAt(storedStageDir, digest); err != nil {
		return Receipt{}, newError(CodeVerificationFailed, "no pinned source stage matches the signed release artifact", err)
	}
	storedEntryBytes, err := readRegularSmall(filepath.Join(storedStageDir, EntryFileName), maxEntryBytes)
	if err != nil {
		return Receipt{}, newError(CodeVerificationFailed, "read pinned source stage entry failed", err)
	}
	binding, err := s.loadBinding(expectedReview, digest)
	if err != nil {
		return Receipt{}, err
	}
	if err := checkBinding(binding, expectedReview, req, plan, repoReceipt, sourceReceipt, preview, storedStageDir, storedEntryBytes); err != nil {
		return Receipt{}, err
	}

	var providedStartup []byte
	if len(bindReq.Startup) > 0 {
		if !plan.RequiresStartupProof {
			return Receipt{}, newError(CodeInvalidRequest, "startup proof is only valid for a desktop target", nil)
		}
		providedStartup = bytes.TrimSpace(bindReq.Startup)
		if len(providedStartup) == 0 || len(providedStartup) > maxEntryBytes || !json.Valid(providedStartup) {
			return Receipt{}, newError(CodeInvalidRequest, "startup proof content is invalid or exceeds the bounded size", nil)
		}
	}
	var startupRaw []byte
	if raw, readErr := readRegularSmall(filepath.Join(storedStageDir, StartCheckFileName), maxEntryBytes); readErr == nil {
		startupRaw = raw
	} else if !os.IsNotExist(readErr) {
		return Receipt{}, newError(CodeVerificationFailed, "read pinned startup proof failed", readErr)
	}
	if len(providedStartup) > 0 && len(startupRaw) > 0 && !bytes.Equal(providedStartup, startupRaw) {
		return Receipt{}, newError(CodeVerificationFailed, "provided startup proof differs from the pinned source stage", nil)
	}
	if len(startupRaw) == 0 {
		startupRaw = providedStartup
	}
	verifyStageDir := filepath.Join(pin.workDir, "stored-stage")
	if err := os.MkdirAll(verifyStageDir, 0700); err != nil {
		return Receipt{}, newPrerequisite("signed release verification workspace is unavailable: " + err.Error())
	}
	if err := os.WriteFile(filepath.Join(verifyStageDir, EntryFileName), storedEntryBytes, 0600); err != nil {
		return Receipt{}, newError(CodeVerificationFailed, "prepare stored source stage entry failed", err)
	}
	if len(startupRaw) > 0 {
		if err := os.WriteFile(filepath.Join(verifyStageDir, StartCheckFileName), startupRaw, 0600); err != nil {
			return Receipt{}, newError(CodeVerificationFailed, "prepare stored source stage startup proof failed", err)
		}
	}

	mediaDir := filepath.Join(pin.workDir, "media")
	if err := os.MkdirAll(mediaDir, 0700); err != nil {
		return Receipt{}, newPrerequisite("signed release verification workspace is unavailable: " + err.Error())
	}
	if err := os.WriteFile(filepath.Join(mediaDir, SignedEntryFileName), bindReq.EntrySigned, 0600); err != nil {
		return Receipt{}, newError(CodeVerificationFailed, "prepare signed release entry failed", err)
	}
	if err := os.WriteFile(filepath.Join(mediaDir, PackageFileName), archiveBytes, 0600); err != nil {
		return Receipt{}, newError(CodeVerificationFailed, "prepare signed release archive failed", err)
	}
	if len(startupRaw) > 0 {
		if err := os.WriteFile(filepath.Join(mediaDir, StartCheckFileName), startupRaw, 0600); err != nil {
			return Receipt{}, newError(CodeVerificationFailed, "prepare verified source stage startup proof failed", err)
		}
	}
	signed, _, signedDigest, err := validateSignedMedia(ctx, mediaDir, verifyStageDir, digest, req, plan, anchorPEM)
	if err != nil {
		return Receipt{}, err
	}
	if err := os.WriteFile(filepath.Join(mediaDir, EntryFileName), storedEntryBytes, 0600); err != nil {
		return Receipt{}, newError(CodeVerificationFailed, "prepare verified source stage entry failed", err)
	}
	storageFiles := []string{EntryFileName, PackageFileName, SignedEntryFileName}
	if len(startupRaw) > 0 {
		storageFiles = append(storageFiles, StartCheckFileName)
	}
	if err := s.storeStage(ctx, mediaDir, digest, storageFiles); err != nil {
		return Receipt{}, err
	}

	startupProof := signed.Entry.HasDesktopProof()
	if binding.StartupProof != startupProof {
		if binding.StartupProof || !startupProof {
			return Receipt{}, newError(CodeVerificationFailed, "pinned source startup proof state differs from the signed release", nil)
		}
		binding.StartupProof = true
		if err := s.saveBinding(ctx, binding); err != nil {
			return Receipt{}, err
		}
	}
	stageHandle := ""
	if actor, ok := currentStageActor(ctx); ok {
		issued, err := s.issueStageGrant(ctx, actor, signedDigest, binding, startupProof)
		if err != nil {
			return Receipt{}, err
		}
		stageHandle = issued
	}
	receipt := Receipt{
		SchemaVersion:         SchemaVersion,
		Status:                StatusArtifactVerified,
		ExecutionReviewSHA256: expectedReview,
		Scenario:              req.Scenario,
		Version:               req.Version,
		Target:                req.Target,
		Platform:              req.Platform,
		Repository:            repoReceipt,
		Source:                sourceReceipt,
		Artifact: ArtifactReceipt{
			Kind:        "signed-app-package",
			Name:        PackageFileName,
			SHA256:      digest,
			SizeBytes:   signed.Entry.Size,
			EntryName:   SignedEntryFileName,
			EntrySHA256: signedDigest,
			Signed:      true,
			App: ArtifactEntry{
				ID:           signed.Entry.ID,
				Version:      signed.Entry.Version,
				OS:           signed.Entry.OS,
				Arch:         signed.Entry.Arch,
				SHA256:       signed.Entry.SHA256,
				TreeSHA256:   signed.Entry.TreeSHA256,
				SizeBytes:    signed.Entry.Size,
				Signed:       true,
				StartupProof: startupProof,
			},
		},
		Isolation:   IsolationReceipt{Kind: "existing-signed-release-import"},
		StageHandle: stageHandle,
	}
	if req.Target == TargetDesktop {
		receipt.Candidate = &CandidateSource{
			Contract:              CandidateDesktopContract,
			Status:                CandidateStatusVerified,
			Scenario:              req.Scenario,
			Version:               req.Version,
			Platform:              req.Platform,
			SourceSnapshot:        SourceSnapshotPinned,
			SourceCommit:          repoReceipt.Commit,
			ContentManifestSHA256: sourceReceipt.ContentManifestSHA256,
			ScenarioTreeSHA256:    sourceReceipt.ScenarioTreeSHA256,
			EntryName:             SignedEntryFileName,
			EntrySHA256:           signedDigest,
			PackageSHA256:         digest,
			PackageBytes:          signed.Entry.Size,
			Signed:                true,
			SignedVerified:        true,
			StartupProof:          startupProof,
		}
	}
	return receipt, nil
}

func checkBinding(binding buildBinding, review string, req Request, plan BuildPlan, repo RepositoryReceipt, source SourceReceipt, signed component.SignedEntry, storedStageDir string, storedEntryBytes []byte) error {
	if binding.SchemaVersion != SchemaVersion || binding.ExecutionReviewSHA256 != review ||
		binding.Scenario != req.Scenario || binding.Version != req.Version || binding.Target != req.Target ||
		binding.Platform != req.Platform || binding.Commit != repo.Commit ||
		binding.ContentManifestSHA256 != source.ContentManifestSHA256 || binding.ScenarioTreeSHA256 != source.ScenarioTreeSHA256 ||
		binding.ArchiveSHA256 != signed.Entry.SHA256 || binding.ArchiveSize != signed.Entry.Size ||
		binding.TreeSHA256 != signed.Entry.TreeSHA256 || binding.EntrySHA256 != sha256Hex(storedEntryBytes) {
		return newError(CodeVerificationFailed, "signed release does not match the pinned source build binding", nil)
	}
	_, proofErr := os.Lstat(filepath.Join(storedStageDir, StartCheckFileName))
	if (proofErr == nil) != binding.StartupProof {
		return newError(CodeVerificationFailed, "pinned source startup proof state differs from its binding", nil)
	}
	if proofErr != nil && !os.IsNotExist(proofErr) {
		return newError(CodeVerificationFailed, "inspect pinned source startup proof state failed", proofErr)
	}
	return nil
}
