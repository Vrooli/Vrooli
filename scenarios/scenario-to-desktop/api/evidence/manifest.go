package evidence

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/vrooli/api-core/targetmodel"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/vrooli/api-core/storage"
	"scenario-to-desktop-api/artifactcustody"

	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	"scenario-to-desktop-api/captures"
	"scenario-to-desktop-api/screenrecording"
	"scenario-to-desktop-api/smoketest"
)

// ManifestWriter persists the producer-owned manifest beside the recording.
// The capture store remains the source of truth for the referenced bytes.
type ManifestWriter struct {
	captures *captures.Service
}

func NewManifestWriter(service *captures.Service) *ManifestWriter {
	return &ManifestWriter{captures: service}
}

var _ smoketest.EvidenceManifestWriter = (*ManifestWriter)(nil)

func (w *ManifestWriter) WriteManifest(ctx context.Context, input smoketest.EvidenceManifestInput) error {
	profile, startedAt, completedAt, artifactDigest, items, err := prepareManifestInput(w, input)
	if err != nil {
		return err
	}
	manifest := newManifest(input, profile, artifactDigest, startedAt, completedAt)
	if err := populateTimeline(&manifest, input); err != nil {
		return err
	}
	recordingOK, persistenceOK, err := w.appendCaptureArtifacts(ctx, &manifest, input, items)
	if err != nil {
		return err
	}
	if len(manifest.Artifacts) < 2 {
		return fmt.Errorf("journey and recording captures are both required")
	}
	demo := appendPerformanceArtifacts(&manifest, input)
	setPerformanceSummary(&manifest, input)
	manifest.Gates = manifestGates(ctx, input, artifactDigest, profile, demo, recordingOK, persistenceOK, startedAt, completedAt)
	return commitAndReport(manifest, items, input.Report)
}

func prepareManifestInput(w *ManifestWriter, input smoketest.EvidenceManifestInput) (deliveryramp.Profile, time.Time, time.Time, string, []captures.Capture, error) {
	if w == nil || w.captures == nil {
		return "", time.Time{}, time.Time{}, "", nil, fmt.Errorf("capture service is unavailable")
	}
	if input.Journey == nil {
		return "", time.Time{}, time.Time{}, "", nil, fmt.Errorf("journey is required")
	}
	if strings.TrimSpace(input.RunID) == "" || strings.TrimSpace(input.ScenarioName) == "" ||
		input.Journey.SmokeTestID != input.RunID || input.Journey.ScenarioName != input.ScenarioName || input.Journey.Platform != input.Platform {
		return "", time.Time{}, time.Time{}, "", nil, fmt.Errorf("the captured journey must identify this run, scenario and platform")
	}
	// This writer describes the local Xvfb runner. Native observations for
	// other platforms belong to the target owned validation adapter.
	osName, arch, err := targetmodel.ProjectDesktopPlatform(input.Platform)
	if err != nil || runtime.GOOS != targetmodel.DesktopOSLinux || osName != targetmodel.DesktopOSLinux || (arch != "" && arch != runtime.GOARCH) {
		return "", time.Time{}, time.Time{}, "", nil, fmt.Errorf("the local visual runner cannot attest this platform")
	}
	profile := deliveryramp.Profile(strings.TrimSpace(input.Profile))
	if profile == "" {
		profile = deliveryramp.ProfileVisual
	}
	startedAt := input.StartedAt
	if startedAt.IsZero() {
		startedAt = input.Journey.CreatedAt
	}
	completedAt := input.CompletedAt
	if startedAt.IsZero() || completedAt.IsZero() || completedAt.Before(startedAt) ||
		input.Journey.CreatedAt.Before(startedAt) || input.Journey.CompletedAt.Before(input.Journey.CreatedAt) ||
		input.Journey.CompletedAt.After(completedAt) {
		return "", time.Time{}, time.Time{}, "", nil, fmt.Errorf("measured journey times must be inside this run")
	}
	artifactDigest, err := artifactcustody.FileDigest(input.ArtifactPath)
	if err != nil {
		return "", time.Time{}, time.Time{}, "", nil, fmt.Errorf("hash built artifact: %w", err)
	}
	items := capturesForRun(input.Captures, input.RunID)
	if err := rejectCrossRunReferences(input.Journey, input.Captures, input.RunID); err != nil {
		return "", time.Time{}, time.Time{}, "", nil, err
	}
	if err := validateCapturePair(items, input.JourneyCaptureID, input.RecordingCaptureID); err != nil {
		return "", time.Time{}, time.Time{}, "", nil, err
	}
	for _, item := range items {
		if item.ScenarioName != input.ScenarioName || item.VoidedAt != nil || item.SupersededBy != "" || item.FileSizeBytes <= 0 || !sha256ID.MatchString(item.Checksum) {
			return "", time.Time{}, time.Time{}, "", nil, fmt.Errorf("capture %q is unavailable or belongs to another scenario", item.ID)
		}
		capturedAt := item.CapturedAt
		if capturedAt.IsZero() {
			capturedAt = item.CreatedAt
		}
		if capturedAt.Before(startedAt) || capturedAt.After(completedAt) {
			return "", time.Time{}, time.Time{}, "", nil, fmt.Errorf("capture %q was created outside run window", item.ID)
		}
	}
	if err := validateRecoveryCount(input.Journey, input.IsolationObservations); err != nil {
		return "", time.Time{}, time.Time{}, "", nil, err
	}
	return profile, startedAt, completedAt, artifactDigest, items, nil
}

func validateRecoveryCount(journey *deliveryramp.JourneyResult, observations []deliveryramp.IsolationObservation) error {
	if journey == nil || len(observations) == 0 {
		return nil
	}
	recoverySurface := false
	for _, step := range journey.Steps {
		value := strings.ToLower(step.ObservedState + " " + step.Error)
		if strings.Contains(value, "sessions awaiting recovery") || strings.Contains(value, "session recovery") {
			recoverySurface = true
			break
		}
	}
	if !recoverySurface {
		return nil
	}
	for _, observation := range observations {
		if observation.AdoptedSessionCount == 0 {
			return fmt.Errorf("adopted_session_count=0 contradicts recovered-session surface")
		}
	}
	return nil
}

func rejectCrossRunReferences(journey *deliveryramp.JourneyResult, items []captures.Capture, runID string) error {
	if journey == nil {
		return nil
	}
	byID := make(map[string]captures.Capture, len(items))
	for _, item := range items {
		byID[item.ID] = item
	}
	for _, step := range journey.Steps {
		for _, captureID := range []string{step.BeforeCaptureID, step.AfterCaptureID} {
			if captureID == "" {
				continue
			}
			item, ok := byID[captureID]
			if ok && item.SourceSession != "smoke-test:"+runID {
				return fmt.Errorf("capture %q belongs to original run %q, current run %q cannot reuse it", captureID, item.SourceSession, runID)
			}
		}
	}
	return nil
}

func newManifest(input smoketest.EvidenceManifestInput, profile deliveryramp.Profile, artifactDigest string, startedAt, completedAt time.Time) deliveryramp.Manifest {
	return deliveryramp.Manifest{
		SchemaVersion: deliveryramp.ManifestSchemaVersion, RunID: input.RunID, Profile: profile, State: deliveryramp.StateFailed,
		Target:     deliveryramp.EvidenceTarget{ID: input.Journey.TargetID, Ramp: "scenario-to-desktop", Platform: strings.ToLower(strings.TrimSpace(input.Platform)), OS: "linux", DeviceKind: "host"},
		CellID:     input.Journey.CellID,
		Runner:     deliveryramp.Runner{ID: "linux-xvfb-openbox", Kind: "native", HostOS: "linux", TargetOS: "linux", Isolation: "xvfb", Capabilities: []string{"xvfb", "openbox", "xdotool", "ffmpeg", "electron"}},
		Provenance: deliveryramp.Provenance{ArtifactDigest: artifactDigest, GitCommit: gitCommit(), StartedAt: startedAt, CompletedAt: completedAt},
	}
}

func populateTimeline(manifest *deliveryramp.Manifest, input smoketest.EvidenceManifestInput) error {
	if err := smoketest.ValidateJourneyTimeline(*input.Journey); err != nil {
		return fmt.Errorf("validate journey timeline: %w", err)
	}
	journey := input.Journey
	redactionStatus := "unverified"
	// ValidateJourneyTimeline checks the serialized journey for forbidden
	// material. This status covers only that timeline, never the video.
	if journey.Disposition == deliveryramp.DispositionPass && strings.TrimSpace(input.ScreenContentSource) != "" && input.ScreenContentSource != "unknown" {
		redactionStatus = "verified"
	}
	manifest.Timeline = deliveryramp.TimelineSummary{Version: journey.EvidenceVersion, Capability: journey.Capability, EventCount: len(journey.Events), Ordered: true, RedactionStatus: redactionStatus, ScreenContentSource: strings.TrimSpace(input.ScreenContentSource), WorkflowRequired: journey.WorkflowRequired, IsolationObservations: input.IsolationObservations}
	if workflowReference := journey.WorkflowReference; workflowReference != nil {
		manifest.Timeline.Workflow = &deliveryramp.WorkflowManifestReference{Provider: workflowReference.Provider, AssetID: workflowReference.AssetID, ExecutionID: workflowReference.ExecutionID, RunID: workflowReference.RunID, ArtifactDigest: workflowReference.ArtifactDigest, TargetID: workflowReference.TargetID, CellID: workflowReference.CellID, Disposition: workflowReference.Disposition}
		for _, artifact := range workflowReference.Artifacts {
			manifest.Timeline.Workflow.Artifacts = append(manifest.Timeline.Workflow.Artifacts, deliveryramp.WorkflowManifestArtifact(artifact))
		}
	}
	if journey.ProviderObservation != nil {
		manifest.Timeline.ProviderTier = journey.ProviderObservation.ProviderTier
		manifest.Timeline.SafeRouteClass = journey.ProviderObservation.SafeRouteClass
		manifest.Timeline.FallbackDecision = journey.ProviderObservation.FallbackDecision
	}
	if manifest.Timeline.Version == "" {
		manifest.Timeline.Version = "journey-evidence.v1"
	}
	for _, step := range journey.Steps {
		chapterID := step.ID
		if chapterID == "" {
			chapterID = step.Name
		}
		manifest.Timeline.ChapterIDs = append(manifest.Timeline.ChapterIDs, chapterID)
	}
	return nil
}

func (w *ManifestWriter) appendCaptureArtifacts(ctx context.Context, manifest *deliveryramp.Manifest, input smoketest.EvidenceManifestInput, items []captures.Capture) (bool, bool, error) {
	recordingOK := false
	persistenceOK := true
	for _, item := range items {
		path, err := w.captures.CaptureFilePath(input.ScenarioName, item.ID)
		if err != nil {
			return false, false, fmt.Errorf("resolve %s capture %q: %w", item.Type, item.ID, err)
		}
		digest, readErr := artifactcustody.FileDigest(path)
		info, statErr := os.Stat(path)
		if readErr != nil || digest != item.Checksum || statErr != nil || !info.Mode().IsRegular() || info.Size() != item.FileSizeBytes {
			persistenceOK = false
		}
		switch item.Type {
		case captures.CaptureRecording:
			inspection, inspectErr := screenrecording.InspectVideo(ctx, path)
			recordingOK = recordingOK || (inspectErr == nil && inspection.UsefulFrame)
			manifest.Artifacts = append(manifest.Artifacts, artifactFromCapture(item, path, inspection))
		case captures.CaptureJourney:
			data, err := smoketest.MarshalJourneyCapture(*input.Journey)
			if err != nil || checksumBytes(data) != item.Checksum {
				persistenceOK = false
				manifest.Timeline.RedactionStatus = "unverified"
			}
			manifest.Timeline.JourneyRef = "capture:" + item.ID
			manifest.Artifacts = append(manifest.Artifacts, artifactFromCapture(item, path, screenrecording.MediaInspection{}))
		}
	}
	return recordingOK, persistenceOK, nil
}

func checksumBytes(data []byte) string {
	digest := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(digest[:])
}

func appendPerformanceArtifacts(manifest *deliveryramp.Manifest, input smoketest.EvidenceManifestInput) demoLaunchProof {
	var demo demoLaunchProof
	for _, source := range []struct {
		path string
		kind smoketest.LaunchRunKind
	}{
		{input.ProtocolTracePath, smoketest.LaunchRunProtocol},
		{input.DemoTracePath, smoketest.LaunchRunDemo},
	} {
		if strings.TrimSpace(source.path) == "" {
			continue
		}
		trace, err := readValidatedLaunchTrace(source.path, source.kind, input)
		if err != nil {
			manifest.Performance.Status, manifest.Performance.Reason = "degraded", err.Error()
			if source.kind == smoketest.LaunchRunDemo {
				demo.missing = "demo trace could not be validated"
			}
			continue
		}
		artifact, err := persistPerformanceArtifact(source.path, recordingPathFor(manifest.Artifacts), trace.data)
		if err != nil {
			manifest.Performance.Status, manifest.Performance.Reason = "degraded", err.Error()
			if source.kind == smoketest.LaunchRunDemo {
				demo.missing = "demo trace could not be persisted"
			}
			continue
		}
		artifact.Kind = trace.kind
		manifest.Artifacts = append(manifest.Artifacts, artifact)
		manifest.Performance.TraceRefs = append(manifest.Performance.TraceRefs, artifact.ImmutableRef)
		if source.kind == smoketest.LaunchRunProtocol {
			manifest.Performance.ProtocolPhases = trace.phases
		} else {
			manifest.Performance.DemoPhases = trace.phases
			demo = trace.demo
		}
	}
	for _, profileDir := range []string{input.ProtocolProfileDir, input.DemoProfileDir} {
		appendProfileArtifacts(manifest, input, profileDir)
	}
	return demo
}

func appendProfileArtifacts(manifest *deliveryramp.Manifest, input smoketest.EvidenceManifestInput, profileDir string) {
	if strings.TrimSpace(profileDir) == "" {
		return
	}
	entries, err := os.ReadDir(profileDir)
	if err != nil {
		if input.ProfileMode != "" && input.ProfileMode != "disabled" {
			manifest.Performance.Status, manifest.Performance.Reason = "degraded", fmt.Sprintf("profile directory unavailable: %v", err)
		}
		return
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		artifact, err := performanceArtifact(filepath.Join(profileDir, entry.Name()), recordingPathFor(manifest.Artifacts))
		if err != nil {
			manifest.Performance.Status, manifest.Performance.Reason = "degraded", err.Error()
			continue
		}
		artifact.Kind = "profile"
		manifest.Artifacts = append(manifest.Artifacts, artifact)
		manifest.Performance.ProfileRefs = append(manifest.Performance.ProfileRefs, artifact.ImmutableRef)
	}
}

func setPerformanceSummary(manifest *deliveryramp.Manifest, input smoketest.EvidenceManifestInput) {
	manifest.Performance.ProtocolSummary, manifest.Performance.ProtocolProcessTree, manifest.Performance.DemoSummary, manifest.Performance.DemoProcessTree = input.ProtocolResourceSummary, input.ProtocolProcessTree, input.DemoResourceSummary, input.DemoProcessTree
	if manifest.Performance.Status != "" {
		return
	}
	switch {
	case input.ProfileMode != "" && input.ProfileMode != "disabled" && len(manifest.Performance.ProfileRefs) == 0:
		manifest.Performance.Status, manifest.Performance.Reason = "degraded", "profiling was requested but no profile artifact was available"
	case len(manifest.Performance.TraceRefs) == 2 && input.ProtocolResourceSummary != nil && input.DemoResourceSummary != nil:
		manifest.Performance.Status = "measured"
	case len(manifest.Performance.TraceRefs) > 0:
		manifest.Performance.Status, manifest.Performance.Reason = "degraded", "one or more performance phases lack complete metrics"
	default:
		manifest.Performance.Status, manifest.Performance.Reason = "unavailable", "launch traces were not persisted"
	}
}

func manifestGates(ctx context.Context, input smoketest.EvidenceManifestInput, artifactDigest string, profile deliveryramp.Profile, demo demoLaunchProof, recordingOK, persistenceOK bool, startedAt, completedAt time.Time) []deliveryramp.GateResult {
	journeyReason := "platform-smoke journey"
	if input.Journey != nil && input.Journey.WorkflowReference != nil {
		journeyReason = "provider-workflow:" + input.ScenarioName
	}
	gates := []deliveryramp.GateResult{
		protocolGate(ctx, input, artifactDigest, startedAt, completedAt),
		demo.gate(input.Journey, recordingOK, startedAt, completedAt),
		gate(deliveryramp.GateJourney, input.Journey != nil && input.Journey.Disposition == deliveryramp.DispositionPass, journeyReason, startedAt, completedAt),
		gate(deliveryramp.GateCapture, recordingOK, "MP4 decoded with useful frames", startedAt, completedAt),
		gate(deliveryramp.GatePersistence, persistenceOK && strings.TrimSpace(input.JourneyCaptureID) != "" && strings.TrimSpace(input.RecordingCaptureID) != "", "journey and recording captures persisted and checksummed", startedAt, completedAt),
	}
	if profile == deliveryramp.ProfileReleaseVisual {
		gates = append(gates, gate(deliveryramp.GateGovernance, false, "deployment-manager report unconfirmed", startedAt, completedAt))
	}
	return gates
}

func persistManifest(manifest deliveryramp.Manifest) error {
	recordingPath := recordingPathFor(manifest.Artifacts)
	if recordingPath == "" {
		return fmt.Errorf("recording path is missing")
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal evidence manifest: %w", err)
	}
	if err := storage.WriteFileAtomic(recordingPath+".manifest.json", append(data, '\n'), 0o600); err != nil {
		return fmt.Errorf("persist evidence manifest: %w", err)
	}
	return nil
}

func capturesForRun(items []captures.Capture, runID string) []captures.Capture {
	result := make([]captures.Capture, 0, 2)
	source := "smoke-test:" + runID
	for _, item := range items {
		if item.SourceSession == source && (item.Type == captures.CaptureJourney || item.Type == captures.CaptureRecording) {
			result = append(result, item)
		}
	}
	return result
}

func artifactFromCapture(item captures.Capture, path string, inspection screenrecording.MediaInspection) deliveryramp.Artifact {
	return deliveryramp.Artifact{
		ImmutableRef: "capture:" + item.ID,
		LocalPath:    path,
		Kind:         string(item.Type),
		Checksum:     item.Checksum,
		SizeBytes:    item.FileSizeBytes,
		Width:        inspection.Width,
		Height:       inspection.Height,
		DurationMs:   inspection.DurationMs,
		Container:    inspection.Container,
		Codec:        inspection.Codec,
		UsefulFrames: item.Type != captures.CaptureRecording || inspection.UsefulFrame,
		CreatedAt:    item.CreatedAt,
	}
}

func recordingPathFor(artifacts []deliveryramp.Artifact) string {
	for _, artifact := range artifacts {
		if artifact.Kind == string(captures.CaptureRecording) {
			return artifact.LocalPath
		}
	}
	return ""
}

func performanceArtifact(sourcePath, recordingPath string) (deliveryramp.Artifact, error) {
	data, err := os.ReadFile(sourcePath)
	if err != nil {
		return deliveryramp.Artifact{}, fmt.Errorf("read performance artifact %q: %w", sourcePath, err)
	}
	return persistPerformanceArtifact(sourcePath, recordingPath, data)
}

func persistPerformanceArtifact(sourcePath, recordingPath string, data []byte) (deliveryramp.Artifact, error) {
	if len(data) == 0 {
		return deliveryramp.Artifact{}, fmt.Errorf("performance artifact %q is empty", sourcePath)
	}
	checksum := checksumBytes(data)
	destination := sourcePath
	if recordingPath != "" {
		destination = recordingPath + "." + filepath.Base(filepath.Dir(sourcePath)) + "." + filepath.Base(sourcePath)
		if err := storage.WriteFileAtomic(destination, data, 0o600); err != nil {
			return deliveryramp.Artifact{}, fmt.Errorf("persist performance artifact: %w", err)
		}
	}
	return deliveryramp.Artifact{
		ImmutableRef: "performance:" + checksum,
		LocalPath:    destination,
		Kind:         "performance",
		Checksum:     checksum,
		SizeBytes:    int64(len(data)),
		UsefulFrames: true,
		CreatedAt:    time.Now().UTC(),
	}, nil
}

func gitCommit() string {
	if value := strings.TrimSpace(os.Getenv("VROOLI_GIT_COMMIT")); value != "" {
		return value
	}
	return "working-tree"
}

func gate(name deliveryramp.GateName, passed bool, reason string, startedAt, completedAt time.Time) deliveryramp.GateResult {
	disposition := deliveryramp.GateFailed
	if passed {
		disposition = deliveryramp.GatePassed
	}
	return deliveryramp.GateResult{Name: name, Disposition: disposition, Required: true, Reason: reason, StartedAt: startedAt, CompletedAt: completedAt}
}

// Persist both outcomes. A durable failure must still fail its matrix
// cell, even when the application's protocol reported a successful launch.
func commitManifest(manifest deliveryramp.Manifest) error {
	manifest.State = deliveryramp.StatePassed
	var failed *smoketest.EvidenceGateError
	for _, gate := range manifest.Gates {
		if gate.Required && gate.Disposition != deliveryramp.GatePassed {
			manifest.State = deliveryramp.StateFailed
			failed = &smoketest.EvidenceGateError{Name: gate.Name, Disposition: gate.Disposition}
			break
		}
	}
	// Validate also rejects missing or incorrectly optional profile gates.
	if err := manifest.Validate(); err != nil {
		return fmt.Errorf("validate evidence manifest: %w", err)
	}
	if err := persistManifest(manifest); err != nil {
		return err
	}
	if failed != nil {
		return failed
	}
	return nil
}

// Persist a closed release gate first. No remote readiness event may precede
// the actual, durable local proof. A rejected report leaves the gate closed.
func commitAndReport(m deliveryramp.Manifest, items []captures.Capture, report func(string, []captures.Capture) bool) error {
	governance := -1
	for i, g := range m.Gates {
		if g.Name == deliveryramp.GateGovernance {
			governance = i
			m.Gates[i].Disposition = deliveryramp.GateFailed
			m.Gates[i].Reason = "deployment-manager report unconfirmed"
		} else if g.Required && g.Disposition != deliveryramp.GatePassed {
			return commitManifest(m)
		}
	}
	err := commitManifest(m)
	if err != nil {
		if failure, ok := err.(*smoketest.EvidenceGateError); !ok || failure.Name != deliveryramp.GateGovernance {
			return err
		}
	}
	if report == nil || !report(m.Provenance.ArtifactDigest, items) || governance < 0 {
		return err
	}
	m.Gates[governance].Disposition = deliveryramp.GatePassed
	m.Gates[governance].Reason = "deployment-manager evidence reported"
	return commitManifest(m)
}

func validateCapturePair(items []captures.Capture, journeyID, recordingID string) error {
	if len(items) != 2 || journeyID == "" || recordingID == "" || journeyID == recordingID {
		return fmt.Errorf("expected one identified journey and recording for this run")
	}
	var journey, recording bool
	for _, item := range items {
		switch item.Type {
		case captures.CaptureJourney:
			journey = item.ID == journeyID
		case captures.CaptureRecording:
			recording = item.ID == recordingID
		}
	}
	if !journey || !recording {
		return fmt.Errorf("capture identities do not match this journey and recording")
	}
	return nil
}
