package browser

import (
	"bytes"
	"context"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"strings"

	"github.com/google/uuid"
	domain "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/domain"
	manifest "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/evidence"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/evidence"
)

// Read the writer's committed index after finalization. GetExecution on
// the public service also joins the runner, which cannot complete until
// this in-process comparison returns.
type frameIndex interface {
	GetExecution(context.Context, uuid.UUID) (*database.ExecutionIndex, error)
}

var unavailableFrame = errors.New("local browser frame unavailable")

// ReviewedFrame is called only after Workbench matches the private operator
// and immutable program revision. Resolve a unique node through the persisted
// execution, timeline and writer-owned manifest. Accept no caller-supplied URL.
func (s *StudioPrograms) ReviewedFrame(ctx context.Context, id uuid.UUID, node string) (*evidence.ReviewedFrame, error) {
	if s == nil || s.frameIndex == nil || s.screenshots == nil || s.ExecutionService == nil || node == "" || id == uuid.Nil {
		return nil, unavailableFrame
	}
	run, err := s.frameIndex.GetExecution(ctx, id)
	if err != nil || run == nil || run.ID != id || run.Status != database.ExecutionStatusCompleted || run.AdhocProjectID != nil || run.ResumedFromID != nil {
		return nil, unavailableFrame
	}
	pack, err := s.GetExecutionReplayPackage(ctx, id)
	if err != nil || pack.GetExecutionId() != id.String() || pack.GetEvidence().GetExecutionId() != id.String() {
		return nil, unavailableFrame
	}
	var expected *domain.TimelineScreenshot
	for _, entry := range pack.GetTimeline() {
		if entry.GetNodeId() != node {
			continue
		}
		img := entry.GetTelemetry().GetScreenshot()
		if expected != nil || uuid.Validate(img.GetArtifactId()) != nil {
			return nil, unavailableFrame
		}
		expected = img
	}
	if expected == nil {
		return nil, unavailableFrame
	}
	var artifact *manifest.ArtifactManifest
	for _, item := range pack.Evidence.Artifacts {
		if item.GetId() != expected.ArtifactId {
			continue
		}
		if artifact != nil || item.GetExecutionId() != id.String() || item.GetKind() != manifest.ArtifactKind_ARTIFACT_KIND_SCREENSHOT ||
			item.GetClassification() != manifest.ContentClassification_CONTENT_CLASSIFICATION_INTERNAL ||
			item.GetAccessPolicy() != manifest.AccessPolicy_ACCESS_POLICY_PROJECT_MEMBERS ||
			item.GetSizeBytes() <= 0 || item.GetSizeBytes() > evidence.DefaultMaxArtifactSizeBytes {
			return nil, unavailableFrame
		}
		artifact = item
	}
	if artifact == nil {
		return nil, unavailableFrame
	}
	images, err := s.GetExecutionScreenshots(ctx, id)
	if err != nil {
		return nil, unavailableFrame
	}
	var src string
	for _, img := range images {
		if img.GetNodeId() != node {
			continue
		}
		shot := img.GetScreenshot()
		if src != "" || shot.GetArtifactId() != artifact.Id || shot.GetWidth() != expected.Width || shot.GetHeight() != expected.Height {
			return nil, unavailableFrame
		}
		src = shot.GetUrl()
	}
	const prefix = "/api/v1/browser/screenshots/"
	filename, ok := strings.CutPrefix(src, prefix+id.String()+"/artifacts/screenshots/")
	if !ok || filename == "" || filename == "." || filename == ".." || strings.ContainsAny(filename, "/\\?#%\x00") {
		return nil, unavailableFrame
	}
	reader, info, err := s.screenshots.GetScreenshot(ctx, strings.TrimPrefix(src, prefix))
	if err != nil {
		return nil, unavailableFrame
	}
	defer reader.Close()
	if info == nil || info.Size != artifact.SizeBytes || info.ContentType != artifact.MediaType {
		return nil, unavailableFrame
	}
	data, err := io.ReadAll(io.LimitReader(reader, artifact.SizeBytes+1))
	if err != nil || int64(len(data)) != artifact.SizeBytes || ctx.Err() != nil {
		return nil, unavailableFrame
	}
	descriptor := evidence.Describe("screenshot", info.ContentType, data, nil)
	cfg, kind, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || kind != "png" && kind != "jpeg" || info.ContentType != "image/"+kind || descriptor.SHA256 != artifact.Sha256 ||
		cfg.Width != int(expected.Width) || cfg.Height != int(expected.Height) || cfg.Width < 1 || cfg.Height < 1 || int64(cfg.Width)*int64(cfg.Height) > 40_000_000 {
		clear(data)
		return nil, unavailableFrame
	}
	return &evidence.ReviewedFrame{Bytes: data, ArtifactID: artifact.Id, SHA256: artifact.Sha256, Width: cfg.Width, Height: cfg.Height}, nil
}
