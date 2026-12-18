package visual

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	uxcapture "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/uxcapture"
	visualpb "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/visualhealth"
	"google.golang.org/protobuf/encoding/protojson"
)

// replaySetInput is a read-only adapter envelope for retained EX9 manifests.
// The EX9 source schema currently defines one Bundle; the set envelope remains
// an adapter input until the EX9 owner publishes the authoritative set schema.
type replaySetInput struct {
	SchemaVersion          string            `json:"schema_version"`
	BundleSetSchemaVersion string            `json:"bundle_set_schema_version"`
	ID                     string            `json:"bundle_set_id"`
	Scenario               string            `json:"scenario"`
	RunID                  string            `json:"run_id"`
	Provenance             string            `json:"provenance"`
	Members                []replaySetMember `json:"members"`
}

type replaySetMember struct {
	Route        string `json:"route"`
	State        string `json:"state"`
	ManifestPath string `json:"manifest_path"`
}

type replayBundleMember struct {
	Route     string
	State     string
	Bundle    *uxcapture.Bundle
	Artifacts map[string][]byte
	Digests   []replayArtifactIdentity
	Step      *visualpb.VisualStepArtifact
	Missing   []string
}

type replayArtifactIdentity struct {
	Kind      string `json:"kind"`
	Path      string `json:"path"`
	SizeBytes int64  `json:"size_bytes"`
	SHA256    string `json:"sha256"`
}

type replaySetReport struct {
	SchemaVersion string                    `json:"schema_version"`
	Scenario      string                    `json:"scenario"`
	BundleSetID   string                    `json:"bundle_set_id"`
	RunID         string                    `json:"run_id"`
	Provenance    string                    `json:"provenance"`
	Verdict       string                    `json:"verdict"`
	Journeys      []replayJourneyVerdict    `json:"journeys"`
	Missing       []string                  `json:"missing_evidence"`
	Findings      []*visualpb.VisualFinding `json:"findings,omitempty"`
}

type replayJourneyVerdict struct {
	BundleID   string                    `json:"bundle_id"`
	SessionID  string                    `json:"capture_session_id,omitempty"`
	CapturedAt string                    `json:"captured_at"`
	BuildID    string                    `json:"build_id,omitempty"`
	Revision   string                    `json:"revision,omitempty"`
	Route      string                    `json:"route"`
	State      string                    `json:"state"`
	Viewport   string                    `json:"viewport"`
	Status     string                    `json:"status"`
	Missing    []string                  `json:"missing_evidence,omitempty"`
	Artifacts  []replayArtifactIdentity  `json:"artifacts"`
	Findings   []*visualpb.VisualFinding `json:"findings,omitempty"`
}

func readReplaySet(path string) (replaySetInput, []*replayBundleMember, error) {
	var input replaySetInput
	path = strings.TrimSpace(path)
	if path == "" {
		return input, nil, errors.New("--request is required")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return input, nil, fmt.Errorf("read replay request %q: %w", path, err)
	}
	if err := json.Unmarshal(raw, &input); err != nil {
		return input, nil, fmt.Errorf("decode replay request: %w", err)
	}
	input.SchemaVersion = strings.TrimSpace(input.SchemaVersion)
	input.BundleSetSchemaVersion = strings.TrimSpace(input.BundleSetSchemaVersion)
	input.ID = strings.TrimSpace(input.ID)
	input.Scenario = strings.TrimSpace(input.Scenario)
	input.RunID = strings.TrimSpace(input.RunID)
	input.Provenance = strings.TrimSpace(input.Provenance)
	if input.SchemaVersion != "ui-health.experience-replay-input/v1" || input.BundleSetSchemaVersion != "ux-capture-set.v1" || input.ID == "" || input.Scenario == "" || input.RunID == "" || input.Provenance != "replay" {
		return input, nil, errors.New("replay request requires schema_version ui-health.experience-replay-input/v1, bundle_set_schema_version ux-capture-set.v1, bundle_set_id, scenario, run_id, and provenance replay")
	}
	if len(input.Members) == 0 {
		return input, nil, errors.New("bundle set has no route/state members")
	}
	baseDir, err := filepath.Abs(filepath.Dir(path))
	if err != nil {
		return input, nil, err
	}
	baseDir, err = filepath.EvalSymlinks(baseDir)
	if err != nil {
		return input, nil, fmt.Errorf("resolve replay request directory: %w", err)
	}
	members := make([]*replayBundleMember, 0, len(input.Members))
	for index, item := range input.Members {
		item.Route = strings.TrimSpace(item.Route)
		item.State = strings.TrimSpace(item.State)
		item.ManifestPath = strings.TrimSpace(item.ManifestPath)
		if item.Route == "" || item.State == "" || item.ManifestPath == "" {
			return input, nil, fmt.Errorf("member %d requires route, state and manifest_path", index)
		}
		manifestPath := filepath.Clean(filepath.FromSlash(item.ManifestPath))
		if filepath.IsAbs(manifestPath) || manifestPath == "." || manifestPath == ".." || strings.HasPrefix(manifestPath, ".."+string(filepath.Separator)) {
			return input, nil, fmt.Errorf("manifest path %q must stay within the replay request directory", item.ManifestPath)
		}
		manifestPath, err = filepath.Abs(filepath.Join(baseDir, manifestPath))
		if err != nil {
			return input, nil, err
		}
		manifestPath, err = filepath.EvalSymlinks(manifestPath)
		if err != nil {
			return input, nil, fmt.Errorf("resolve bundle manifest %q: %w", item.ManifestPath, err)
		}
		manifestRel, err := filepath.Rel(baseDir, manifestPath)
		if err != nil || manifestRel == ".." || strings.HasPrefix(manifestRel, ".."+string(filepath.Separator)) {
			return input, nil, fmt.Errorf("manifest path %q escapes replay request directory", item.ManifestPath)
		}
		manifest, err := os.ReadFile(manifestPath)
		if err != nil {
			return input, nil, fmt.Errorf("read bundle manifest %q: %w", item.ManifestPath, err)
		}
		bundle := &uxcapture.Bundle{}
		if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(manifest, bundle); err != nil {
			return input, nil, fmt.Errorf("decode bundle manifest %q: %w", item.ManifestPath, err)
		}
		if bundle.GetSchemaVersion() != "ux-capture.v1" || bundle.GetId() == "" || bundle.GetSource() == nil || bundle.GetSession() == nil || bundle.GetSession().GetId() == "" || bundle.GetViewport() == nil || bundle.GetViewport().GetWidth() < 1 || bundle.GetViewport().GetHeight() < 1 || strings.TrimSpace(bundle.GetSource().GetBuildId()) == "" || strings.TrimSpace(bundle.GetSource().GetRevision()) == "" {
			return input, nil, fmt.Errorf("member %q has an invalid ux-capture.v1 identity", item.Route)
		}
		if bundle.GetSource().GetKind() != "scenario" || bundle.GetSource().GetScenario() != input.Scenario || bundle.GetSource().GetRoute() != item.Route {
			return input, nil, fmt.Errorf("bundle %q scenario/route identity does not match the set member", bundle.GetId())
		}
		key := item.Route + "\x00" + item.State + "\x00" + viewportKey(bundle.GetViewport())
		for _, existing := range members {
			if existing.Route+"\x00"+existing.State+"\x00"+viewportKey(existing.Bundle.GetViewport()) == key {
				return input, nil, fmt.Errorf("duplicate route/state/viewport member %q %q %s", item.Route, item.State, viewportKey(bundle.GetViewport()))
			}
			if existing.Bundle.GetSource().GetBuildId() != bundle.GetSource().GetBuildId() || existing.Bundle.GetSource().GetRevision() != bundle.GetSource().GetRevision() {
				return input, nil, errors.New("bundle set mixes build or revision identities")
			}
		}
		if bundle.GetPrivacy() == nil || bundle.GetPrivacy().GetRedactionStatus() != "complete" {
			return input, nil, fmt.Errorf("bundle %q is not fully redacted", bundle.GetId())
		}
		artifacts, err := readBundleArtifacts(filepath.Dir(manifestPath), bundle.GetArtifacts())
		if err != nil {
			return input, nil, fmt.Errorf("bundle %q: %w", bundle.GetId(), err)
		}
		member := &replayBundleMember{Route: item.Route, State: item.State, Bundle: bundle, Artifacts: artifacts, Digests: artifactIdentities(bundle.GetArtifacts())}
		member.Step, err = replayStep(member, artifacts)
		if err != nil {
			return input, nil, fmt.Errorf("bundle %q: %w", bundle.GetId(), err)
		}
		member.Missing = missingReplayEvidence(member, artifacts)
		members = append(members, member)
	}
	return input, members, nil
}

func readBundleArtifacts(root string, refs []*uxcapture.Artifact) (map[string][]byte, error) {
	files := make(map[string][]byte, len(refs))
	for _, ref := range refs {
		if ref == nil || strings.TrimSpace(ref.GetPath()) == "" || ref.GetSizeBytes() < 0 || ref.GetSizeBytes() > 32*1024*1024 {
			return nil, errors.New("invalid or oversized artifact entry")
		}
		rel := filepath.Clean(filepath.FromSlash(ref.GetPath()))
		if filepath.IsAbs(rel) || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("unsafe artifact path %q", ref.GetPath())
		}
		full := filepath.Join(root, rel)
		resolved, err := filepath.EvalSymlinks(full)
		if err != nil {
			return nil, fmt.Errorf("resolve artifact %q: %w", ref.GetPath(), err)
		}
		rootAbs, err := filepath.Abs(root)
		if err != nil {
			return nil, err
		}
		resolved, err = filepath.Abs(resolved)
		if err != nil {
			return nil, err
		}
		inside, err := filepath.Rel(rootAbs, resolved)
		if err != nil || inside == ".." || strings.HasPrefix(inside, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("artifact %q escapes bundle root", ref.GetPath())
		}
		file, err := os.Open(resolved)
		if err != nil {
			return nil, fmt.Errorf("open artifact %q: %w", ref.GetPath(), err)
		}
		info, statErr := file.Stat()
		if statErr != nil || !info.Mode().IsRegular() || info.Size() != ref.GetSizeBytes() {
			file.Close()
			return nil, fmt.Errorf("artifact %q size or file type mismatch", ref.GetPath())
		}
		data, readErr := io.ReadAll(io.LimitReader(file, ref.GetSizeBytes()+1))
		file.Close()
		if readErr != nil {
			return nil, readErr
		}
		if int64(len(data)) != ref.GetSizeBytes() || !validArtifactSHA(ref.GetSha256(), data) {
			return nil, fmt.Errorf("artifact %q failed size/digest verification", ref.GetPath())
		}
		kind := strings.ToLower(strings.TrimSpace(ref.GetKind()))
		if _, duplicate := files[kind]; duplicate {
			return nil, fmt.Errorf("bundle has duplicate artifact kind %q", kind)
		}
		files[kind] = data
	}
	return files, nil
}

func validArtifactSHA(want string, data []byte) bool {
	want = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(want)), "sha256:")
	if len(want) != sha256.Size*2 {
		return false
	}
	if _, err := hex.DecodeString(want); err != nil {
		return false
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]) == want
}

func replayStep(member *replayBundleMember, artifacts map[string][]byte) (*visualpb.VisualStepArtifact, error) {
	bundle := member.Bundle
	viewport := bundle.GetViewport()
	width, height := int32(0), int32(0)
	deviceScale := float64(0)
	if viewport != nil {
		width, height, deviceScale = viewport.GetWidth(), viewport.GetHeight(), viewport.GetDeviceScaleFactor()
	}
	stepID := bundle.GetId() + ":" + member.State
	step := &visualpb.VisualStepArtifact{StepId: stepID, Label: member.Route + " [" + member.State + "]", Url: bundle.GetSource().GetRoute(), Viewport: &visualpb.Viewport{Width: width, Height: height, DeviceScaleFactor: deviceScale}}
	for kind, data := range artifacts {
		switch strings.ToLower(kind) {
		case "screenshot", "screenshot_png", "screen.png":
			step.ScreenshotPng = data
		case "dom", "dom_html", "outline":
			step.DomHtml = string(data)
		case "layout", "layout_json", "geometry":
			step.LayoutJson = string(data)
		case "network", "network_json":
			if err := json.Unmarshal(data, &step.Network); err != nil {
				return nil, fmt.Errorf("decode network evidence: %w", err)
			}
		case "console", "console_json":
			if err := json.Unmarshal(data, &step.Console); err != nil {
				return nil, fmt.Errorf("decode console evidence: %w", err)
			}
		case "page_errors", "page-errors":
			if err := json.Unmarshal(data, &step.PageErrors); err != nil {
				return nil, fmt.Errorf("decode page-error evidence: %w", err)
			}
		}
	}
	return step, nil
}

func missingReplayEvidence(member *replayBundleMember, artifacts map[string][]byte) []string {
	missing := make([]string, 0)
	if len(artifacts["screenshot"]) == 0 && len(artifacts["screenshot_png"]) == 0 && len(artifacts["screen.png"]) == 0 {
		missing = append(missing, "screenshot")
	}
	if len(artifacts["dom"]) == 0 && len(artifacts["dom_html"]) == 0 && len(artifacts["outline"]) == 0 {
		missing = append(missing, "dom")
	}
	if len(artifacts["layout"]) == 0 && len(artifacts["layout_json"]) == 0 && len(artifacts["geometry"]) == 0 {
		missing = append(missing, "layout")
	}
	for lens, result := range member.Bundle.GetLenses() {
		if result == nil || result.GetStatus() != "present" {
			missing = append(missing, "lens:"+lens)
		}
	}
	// A replay of saved bytes never proves a fresh runtime or Test Genie L0-L6
	// maturity result. Those dimensions remain explicit even on a clean visual
	// artifact analysis.
	missing = append(missing, "runtime:fresh-run", "maturity:L0-L6")
	return missing
}

func (h *handlers) replayBundleSet(ctx cliapp.RunContext) error {
	input, members, err := readReplaySet(ctx.Flag("request"))
	if err != nil {
		return err
	}
	request := &visualpb.AnalyzeArtifactsRequest{Scenario: input.Scenario, RunId: input.RunID}
	missing := make([]string, 0)
	journeys := make([]replayJourneyVerdict, 0, len(members))
	for _, member := range members {
		request.Steps = append(request.Steps, member.Step)
		missing = append(missing, member.Missing...)
		journeys = append(journeys, replayJourneyVerdict{BundleID: member.Bundle.GetId(), SessionID: member.Bundle.GetSession().GetId(), CapturedAt: member.Bundle.GetCapturedAt(), BuildID: member.Bundle.GetSource().GetBuildId(), Revision: member.Bundle.GetSource().GetRevision(), Route: member.Route, State: member.State, Viewport: viewportName(member.Bundle.GetViewport()), Status: "not-evaluated", Missing: append([]string(nil), member.Missing...), Artifacts: member.Digests})
	}
	resp, err := h.client.AnalyzeArtifacts(context.Background(), connect.NewRequest(request))
	if err != nil {
		return fmt.Errorf("analyze retained UX bundle set: %w", err)
	}
	failedIDs := map[string]struct{}{}
	globalFailure := false
	findingsByStep := map[string][]*visualpb.VisualFinding{}
	for _, finding := range resp.Msg.GetFindings() {
		findingsByStep[finding.GetStepId()] = append(findingsByStep[finding.GetStepId()], finding)
		if finding.GetSeverity() == visualpb.VisualSeverity_VISUAL_SEVERITY_ERROR {
			if finding.GetStepId() == "" {
				globalFailure = true
			} else {
				failedIDs[finding.GetStepId()] = struct{}{}
			}
		}
	}
	for i, member := range members {
		journeys[i].Findings = append(journeys[i].Findings, findingsByStep[member.Step.GetStepId()]...)
		journeys[i].Findings = append(journeys[i].Findings, findingsByStep[""]...)
		_, failed := failedIDs[member.Step.GetStepId()]
		if failed || globalFailure {
			journeys[i].Status = "failed"
		} else if len(member.Missing) == 0 {
			journeys[i].Status = "passed"
		}
	}
	verdict := "not-evaluated"
	if len(failedIDs) > 0 || globalFailure {
		verdict = "failed"
	} else if len(missing) == 0 && resp.Msg.GetVerdict() == "passed" {
		verdict = "passed"
	}
	report := replaySetReport{SchemaVersion: "ui-health.experience-replay/v1", Scenario: input.Scenario, BundleSetID: input.ID, RunID: input.RunID, Provenance: "replay", Verdict: verdict, Journeys: journeys, Missing: uniqueStrings(missing), Findings: resp.Msg.GetFindings()}
	rows := make([]string, 0, len(journeys)+len(report.Missing))
	for _, journey := range journeys {
		rows = append(rows, fmt.Sprintf("%s state=%s viewport=%s status=%s findings=%d bundle=%s session=%s captured=%s build=%s revision=%s", journey.Route, journey.State, journey.Viewport, journey.Status, len(journey.Findings), journey.BundleID, journey.SessionID, journey.CapturedAt, journey.BuildID, journey.Revision))
	}
	for _, absent := range report.Missing {
		rows = append(rows, "not-evaluated: "+absent)
	}
	list := cliapp.ListReport{Summary: []string{fmt.Sprintf("EX9 bundle set %s replayed as %s; capture identity retained, fresh runtime and L0-L6 remain not-evaluated.", input.ID, verdict)}, ResultsHeading: "Route × state × viewport journeys", Results: rows}
	if ctx.JSON() {
		return cliapp.PrintJSON(ctx.Stdout(), report)
	}
	return cliapp.RenderListReport(ctx.Stdout(), list)
}

func viewportKey(viewport *uxcapture.Viewport) string { return viewportName(viewport) }

func artifactIdentities(artifacts []*uxcapture.Artifact) []replayArtifactIdentity {
	out := make([]replayArtifactIdentity, 0, len(artifacts))
	for _, artifact := range artifacts {
		if artifact != nil {
			out = append(out, replayArtifactIdentity{Kind: artifact.GetKind(), Path: artifact.GetPath(), SizeBytes: artifact.GetSizeBytes(), SHA256: artifact.GetSha256()})
		}
	}
	return out
}

func viewportName(viewport *uxcapture.Viewport) string {
	if viewport == nil {
		return "unknown"
	}
	return fmt.Sprintf("%dx%d@%.6f", viewport.GetWidth(), viewport.GetHeight(), viewport.GetDeviceScaleFactor())
}

func uniqueStrings(items []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		out = append(out, item)
	}
	return out
}
