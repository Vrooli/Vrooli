package gitsource

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"

	component "github.com/vrooli/vrooli/packages/desktop-component"
)

const producerStageSchemaVersion = "1"

func (s *Service) fetchVerifiedStage(ctx context.Context, record reviewRecord, receipt Receipt) (StagePackage, error) {
	if receipt.Status != StatusArtifactVerified || !receipt.Artifact.Signed || receipt.Artifact.EntryName != entryFile {
		return StagePackage{}, refuse("failed_precondition", "Only a verified signed package can be handed off for installation.")
	}
	if !validHandle(receipt.StageHandle, "gitstage-") {
		return StagePackage{}, refuse("failed_precondition", "The verified package handoff is incomplete. Bind the signed release again.")
	}
	request := StageRequest{
		StageHandle:           receipt.StageHandle,
		ExecutionReviewSHA256: record.ReviewSHA256,
		ArtifactSHA256:        receipt.Artifact.SHA256,
		ArtifactSizeBytes:     receipt.Artifact.SizeBytes,
		EntryName:             receipt.Artifact.EntryName,
		EntrySHA256:           receipt.Artifact.EntrySHA256,
		StartupProof:          receipt.Artifact.App.StartupProof,
	}
	content, err := s.Client.Stage(ctx, request)
	if err != nil {
		return StagePackage{}, err
	}
	if content.SchemaVersion != producerStageSchemaVersion ||
		content.StageHandle != request.StageHandle ||
		content.ExecutionReviewSHA256 != record.ReviewSHA256 ||
		content.Scenario != record.Request.Scenario || (receipt.Scenario != "" && content.Scenario != receipt.Scenario) ||
		content.Version != receipt.Version || content.Target != receipt.Target || content.Platform != receipt.Platform ||
		content.ArtifactSHA256 != receipt.Artifact.SHA256 || content.ArtifactSizeBytes != receipt.Artifact.SizeBytes ||
		content.EntryName != receipt.Artifact.EntryName || content.EntrySHA256 != receipt.Artifact.EntrySHA256 ||
		content.StartupProof != receipt.Artifact.App.StartupProof {
		return StagePackage{}, refuse("failed_precondition", "The transferred package does not match the reviewed signed release. Nothing was installed.")
	}
	if len(content.EntrySigned) == 0 || len(content.EntrySigned) > maxEntryBytes || hashBytes(content.EntrySigned) != receipt.Artifact.EntrySHA256 {
		return StagePackage{}, refuse("failed_precondition", "The transferred package entry does not match its verified digest. Nothing was installed.")
	}
	var signed component.SignedEntry
	if err := json.Unmarshal(content.EntrySigned, &signed); err != nil {
		return StagePackage{}, refuse("failed_precondition", "The transferred signed entry is damaged. Nothing was installed.")
	}
	entry := signed.Entry
	if entry.Kind != component.KindApp || entry.ID != record.Request.Scenario || entry.Owner != record.Request.Scenario ||
		entry.Version != receipt.Version || entry.OS != receipt.Artifact.App.OS || entry.Arch != receipt.Artifact.App.Arch ||
		entry.SHA256 != receipt.Artifact.SHA256 || entry.Size != receipt.Artifact.SizeBytes ||
		entry.TreeSHA256 != receipt.Artifact.App.TreeSHA256 || entry.HasDesktopProof() != receipt.Artifact.App.StartupProof {
		return StagePackage{}, refuse("failed_precondition", "The transferred package identity does not match the reviewed source. Nothing was installed.")
	}
	encoded := strings.TrimSpace(content.ComponentArchiveBase64)
	if len(encoded) == 0 || len(encoded) > base64.StdEncoding.EncodedLen(int(maxArchiveBytes))+4 {
		return StagePackage{}, refuse("failed_precondition", "The transferred package archive is missing or too large. Nothing was installed.")
	}
	archive, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(archive) == 0 || int64(len(archive)) > maxArchiveBytes ||
		int64(len(archive)) != receipt.Artifact.SizeBytes || hashBytes(archive) != receipt.Artifact.SHA256 {
		return StagePackage{}, refuse("failed_precondition", "The transferred package archive does not match its verified digest or size. Nothing was installed.")
	}
	if len(content.Startup) > maxEntryBytes {
		return StagePackage{}, refuse("failed_precondition", "The transferred startup proof is too large. Nothing was installed.")
	}
	if receipt.Artifact.App.StartupProof && len(content.Startup) == 0 {
		return StagePackage{}, refuse("failed_precondition", "The transferred desktop package is missing its startup proof. Nothing was installed.")
	}
	if !receipt.Artifact.App.StartupProof && len(content.Startup) != 0 {
		return StagePackage{}, refuse("failed_precondition", "The transferred package contains an unexpected startup proof. Nothing was installed.")
	}
	return StagePackage{
		StageHandle:           receipt.StageHandle,
		ExecutionReviewSHA256: record.ReviewSHA256,
		Scenario:              record.Request.Scenario,
		Version:               receipt.Version,
		Target:                receipt.Target,
		Platform:              receipt.Platform,
		Digest:                receipt.Artifact.SHA256,
		SizeBytes:             receipt.Artifact.SizeBytes,
		EntryName:             receipt.Artifact.EntryName,
		EntrySHA256:           receipt.Artifact.EntrySHA256,
		Signed:                receipt.Artifact.Signed,
		StartupProof:          receipt.Artifact.App.StartupProof,
		App:                   receipt.Artifact.App,
		EntrySigned:           append([]byte(nil), content.EntrySigned...),
		Archive:               archive,
		Startup:               append([]byte(nil), content.Startup...),
	}, nil
}
