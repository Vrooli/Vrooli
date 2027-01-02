package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"git-control-tower/internal/sourceexport"
	sourcev1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-repository/v1/source"
)

type StagedSourceExport struct {
	Distribution        *sourcev1.Distribution
	LayoutProfile       string
	Root                string
	Files               []sourceexport.ExtractedFile
	Unresolved          []string
	RuntimeRequirements []string
	privateRoot         string
}

func (e *StagedSourceExport) Close() error {
	if e == nil || strings.TrimSpace(e.privateRoot) == "" {
		return nil
	}
	return os.RemoveAll(e.privateRoot)
}

func (e *StagedSourceExport) PlanDestination(targetIdentity, repoRoot, prefix string) (sourceexport.DestinationPlan, error) {
	if e == nil || strings.TrimSpace(e.Root) == "" {
		return sourceexport.DestinationPlan{}, fmt.Errorf("verified source snapshot is required")
	}
	profile := strings.TrimSpace(e.LayoutProfile)
	if profile == "" && e.Distribution != nil {
		profile = strings.TrimSpace(e.Distribution.GetLayoutProfile())
	}
	if profile == "" {
		profile = sourceMirrorVrooliWorkspaceSlice
	}
	if profile != sourceMirrorVrooliWorkspaceSlice {
		return sourceexport.DestinationPlan{}, fmt.Errorf("unsupported source layout profile %q", profile)
	}
	return sourceexport.BuildDestinationPlan(targetIdentity, repoRoot, prefix, e.Root, e.Files)
}

const sourceMirrorVrooliWorkspaceSlice = "vrooli_workspace_slice_v1"

// StageVerifiedSourceExport obtains owner evidence, verifies the bounded
// stream and manifest, and extracts into a private temporary snapshot. It does
// not inspect or mutate any destination repository.
func (s *Server) StageVerifiedSourceExport(ctx context.Context, distributionID string) (*StagedSourceExport, error) {
	if s == nil || s.sourceDistributions == nil || strings.TrimSpace(distributionID) == "" {
		return nil, fmt.Errorf("source distribution reader and distribution id are required")
	}
	distribution, err := s.sourceDistributions.Get(ctx, strings.TrimSpace(distributionID))
	if err != nil {
		return nil, fmt.Errorf("read source distribution: %w", err)
	}
	if distribution == nil || distribution.GetDistributionId() != strings.TrimSpace(distributionID) || strings.TrimSpace(distribution.GetArtifactId()) == "" || strings.TrimSpace(distribution.GetArtifactDigest()) == "" {
		return nil, fmt.Errorf("source distribution identity is incomplete")
	}
	if distribution.GetVerificationStatus() != "passed" || strings.TrimSpace(distribution.GetVerificationReceipt()) == "" {
		return nil, fmt.Errorf("source artifact does not have a passing verification receipt")
	}
	layoutProfile := strings.TrimSpace(distribution.GetLayoutProfile())
	// Older source-ramp distributions predate the explicit profile field. Their
	// only supported archive layout was this exact canonical workspace slice.
	if layoutProfile == "" {
		layoutProfile = sourceMirrorVrooliWorkspaceSlice
	}
	if layoutProfile != sourceMirrorVrooliWorkspaceSlice {
		return nil, fmt.Errorf("source distribution uses unsupported layout profile %q", layoutProfile)
	}
	contents, err := s.sourceDistributions.Contents(ctx, distributionID)
	if err != nil {
		return nil, fmt.Errorf("read source distribution contents: %w", err)
	}
	if contents == nil || contents.GetDistributionId() != distributionID {
		return nil, fmt.Errorf("source contents are not bound to the selected distribution")
	}
	expected := make([]sourceexport.ExpectedFile, 0, len(contents.GetContents()))
	for _, content := range contents.GetContents() {
		if content == nil || content.GetSizeBytes() > uint64(sourceexport.MaxUncompressedBytes) {
			return nil, fmt.Errorf("source contents include an invalid or oversized file")
		}
		expected = append(expected, sourceexport.ExpectedFile{Path: content.GetPath(), SHA256: content.GetDigest(), SizeBytes: int64(content.GetSizeBytes())})
	}
	privateRoot, err := os.MkdirTemp("", "gct-source-export-")
	if err != nil {
		return nil, fmt.Errorf("create private source staging directory: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(privateRoot) }
	streamCtx, cancelStream := context.WithCancel(ctx)
	defer cancelStream()
	stream, err := s.sourceDistributions.Download(streamCtx, distribution.GetArtifactId(), distribution.GetArtifactDigest())
	if err != nil {
		cleanup()
		return nil, fmt.Errorf("download verified source artifact: %w", err)
	}
	archivePath := filepath.Join(privateRoot, "artifact.tar.gz")
	archive, err := os.OpenFile(archivePath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		cleanup()
		return nil, fmt.Errorf("create private source archive file: %w", err)
	}
	if _, err := CopyVerifiedExport(stream, distribution.GetArtifactDigest(), archive); err != nil {
		_ = archive.Close()
		cleanup()
		return nil, fmt.Errorf("verify source artifact stream: %w", err)
	}
	if err := archive.Sync(); err != nil {
		_ = archive.Close()
		cleanup()
		return nil, fmt.Errorf("sync private source artifact: %w", err)
	}
	if err := archive.Close(); err != nil {
		cleanup()
		return nil, fmt.Errorf("close private source artifact: %w", err)
	}
	archive, err = os.Open(archivePath)
	if err != nil {
		cleanup()
		return nil, fmt.Errorf("reopen private source artifact: %w", err)
	}
	filesRoot := filepath.Join(privateRoot, "files")
	files, err := sourceexport.ExtractVerifiedArchive(archive, filesRoot, expected)
	closeErr := archive.Close()
	if err != nil {
		cleanup()
		return nil, fmt.Errorf("verify and extract source manifest: %w", err)
	}
	if closeErr != nil {
		cleanup()
		return nil, fmt.Errorf("close staged source archive: %w", closeErr)
	}
	if err := os.Remove(archivePath); err != nil {
		cleanup()
		return nil, fmt.Errorf("remove staged source archive after extraction: %w", err)
	}
	return &StagedSourceExport{
		Distribution: distribution, LayoutProfile: layoutProfile, Root: filesRoot, Files: files,
		Unresolved:          append([]string(nil), contents.GetUnresolvedObligations()...),
		RuntimeRequirements: append([]string(nil), contents.GetRuntimeRequirements()...),
		privateRoot:         privateRoot,
	}, nil
}
