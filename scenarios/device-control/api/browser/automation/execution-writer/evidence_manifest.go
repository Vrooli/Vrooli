package executionwriter

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	corestorage "github.com/vrooli/api-core/storage"
	basdomain "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/domain"
	bastimeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/evidence"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const evidenceManifestFileName = "evidence.proto.json"

// writeEvidenceManifest persists the renderer-neutral package inventory beside
// result.json. It is deliberately generated from safe metadata; neither
// capture paths nor object-store keys can enter this document.
func (r *FileWriter) writeEvidenceManifest(ctx context.Context, executionID uuid.UUID, result *ExecutionResultData, timeline *executionTimelineData) error {
	if result == nil {
		return nil
	}
	result.mu.Lock()
	workflowID := result.WorkflowID
	artifacts := append([]ArtifactData(nil), result.Artifacts...)
	result.mu.Unlock()

	inputs := make([]evidence.ArtifactInput, 0, len(artifacts))
	for _, artifact := range artifacts {
		if evidence.KindFor(artifact.ArtifactType).String() == "ARTIFACT_KIND_UNSPECIFIED" {
			continue
		}
		sha := strings.TrimSpace(artifact.SHA256)
		if sha == "" {
			return fmt.Errorf("artifact %s (%s) has no byte-derived SHA-256", artifact.ArtifactID, artifact.ArtifactType)
		}
		size := int64(0)
		if artifact.SizeBytes != nil {
			size = *artifact.SizeBytes
		}
		inputs = append(inputs, evidence.ArtifactInput{ID: artifact.ArtifactID, Kind: artifact.ArtifactType, MediaType: evidenceMediaType(artifact), SizeBytes: size, SHA256: sha, Producer: "execution-writer", CapturedAt: time.Now().UTC(), Provenance: evidence.ArtifactProvenanceInput{ArtifactType: artifact.ArtifactType}})
	}

	entries := []*bastimeline.TimelineEntry(nil)
	if timeline != nil {
		timeline.mu.Lock()
		if timeline.pb != nil {
			entries = make([]*bastimeline.TimelineEntry, 0, len(timeline.pb.Entries))
			for _, entry := range timeline.pb.Entries {
				if entry != nil {
					portable := proto.Clone(entry).(*bastimeline.TimelineEntry)
					sanitizeReplayEntryForEvidence(portable)
					entries = append(entries, portable)
				}
			}
		}
		timeline.mu.Unlock()
	}
	packageData, err := evidence.BuildReplayPackage(executionID.String(), workflowID, evidence.DefaultPolicy(), inputs, entries, evidence.ReplayPresentationInput{}, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("build replay package: %w", err)
	}
	raw, err := protojson.MarshalOptions{UseProtoNames: true}.Marshal(packageData)
	if err != nil {
		return fmt.Errorf("marshal evidence manifest: %w", err)
	}
	path, err := r.executionFile(ctx, executionID, evidenceManifestFileName)
	if err != nil {
		return err
	}
	if err := corestorage.WriteFileAtomic(path, raw, 0o600); err != nil {
		return fmt.Errorf("write evidence manifest: %w", err)
	}
	r.root.RecordWrite(ctx)
	return nil
}

// sanitizeReplayEntryForEvidence keeps typed artifact identity and display
// metadata while removing storage locations and payload contents. The evidence
// manifest is portable: object keys, local paths and download URLs stay behind
// the authorized artifact resolver.
func sanitizeReplayEntryForEvidence(entry *bastimeline.TimelineEntry) {
	if entry == nil {
		return
	}
	if aggregates := entry.GetAggregates(); aggregates != nil {
		for _, artifact := range aggregates.Artifacts {
			if artifact == nil {
				continue
			}
			artifact.StorageUrl = ""
			artifact.ThumbnailUrl = nil
			artifact.Payload = map[string]*commonv1.JsonValue{}
		}
	}
	telemetry := entry.GetTelemetry()
	if telemetry == nil {
		return
	}
	if screenshot := telemetry.GetScreenshot(); screenshot != nil {
		screenshot.Url = ""
		screenshot.ThumbnailUrl = ""
		screenshot.Path = nil
	}
	for _, artifact := range []*basdomain.TelemetryArtifact{
		telemetry.GetDomSnapshot(), telemetry.GetConsoleLogArtifact(), telemetry.GetNetworkEventArtifact(),
	} {
		if artifact == nil {
			continue
		}
		artifact.StorageUrl = ""
		artifact.Path = nil
	}
}

func evidenceMediaType(artifact ArtifactData) string {
	if contentType := strings.TrimSpace(artifact.ContentType); contentType != "" {
		return contentType
	}
	switch evidence.KindFor(artifact.ArtifactType).String() {
	case "ARTIFACT_KIND_SCREENSHOT":
		return "image/png"
	case "ARTIFACT_KIND_VIDEO":
		return "video/webm"
	case "ARTIFACT_KIND_TRACE":
		return "application/zip"
	default:
		return "application/json"
	}
}
