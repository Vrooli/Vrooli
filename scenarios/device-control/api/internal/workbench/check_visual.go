package workbench

import (
	"context"
	"net/http"
	"regexp"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/vrooli/api-core/localhttp"
	browser "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	visual "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/visualhealth"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/visualhealth/visualhealth_v1connect"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/evidence"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/retention"
)

type frameReader interface {
	ReviewedFrame(context.Context, uuid.UUID, string) (*evidence.ReviewedFrame, error)
}

type frameComparator interface {
	CompareArtifacts(context.Context, *connect.Request[visual.CompareArtifactsRequest]) (*connect.Response[visual.CompareArtifactsResponse], error)
}

const visualCompareBudget = 10 * time.Second

func localComparatorClient() *http.Client {
	return &http.Client{
		Transport:     localhttp.NewTransport(localhttp.ScenarioNamespace("ui-health"), false),
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Timeout:       visualCompareBudget,
	}
}

func localComparator() frameComparator {
	return rpc.NewVisualHealthServiceClient(localComparatorClient(), localhttp.BaseURL, connect.WithReadMaxBytes(64<<10))
}

// Only the two execution IDs and a node reference can resolve the images.
// An explicit approval commits to the exact bytes previewed by the operator.
type visualCheck struct {
	Mode        string `json:"mode"`
	ExecutionID string `json:"execution_id"`
	NodeID      string `json:"node_id"`
	ArtifactID  string `json:"artifact_id"`
	SHA256      string `json:"sha256"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	Consent     bool   `json:"consent"`
}

type visualResult struct {
	Baseline string  `json:"baseline"`
	NodeID   string  `json:"node_id"`
	Width    int     `json:"width"`
	Height   int     `json:"height"`
	Fraction float64 `json:"fraction"`
}

var frameDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)

func (v *visualCheck) valid() bool {
	return v != nil && v.Consent && (v.Mode == "report" || v.Mode == "block") && uuid.Validate(v.ExecutionID) == nil && uuid.Validate(v.ArtifactID) == nil &&
		checkNode.MatchString(v.NodeID) && frameDigest.MatchString(v.SHA256) && v.Width > 0 && v.Height > 0
}

func (v *visualCheck) matches(f *evidence.ReviewedFrame) bool {
	return f != nil && len(f.Bytes) > 0 && f.ArtifactID == v.ArtifactID && f.SHA256 == v.SHA256 && f.Width == v.Width && f.Height == v.Height
}

func (s *service) validateVisual(ctx context.Context, owner, program string, version int, def *browser.WorkflowDefinitionV2, options *browserOptions) error {
	v := options.Validation.Visual
	if !v.valid() {
		return invalid("Review and approve one screenshot for this visual check.")
	}
	if options.Profile != "minimal" && options.Profile != "standard" && !(options.Profile == "custom" && options.Screenshots) {
		return invalid("Keep screenshots for successful steps to compare the new run.")
	}
	found := false
	for _, n := range def.GetNodes() {
		if n.Id == v.NodeID {
			found = true
			break
		}
	}
	unavailable := invalid("Select an available local screenshot from the same saved program revision.")
	if !found || s.frames == nil {
		return unavailable
	}
	var ok int
	if err := s.db.QueryRowContext(ctx, `SELECT 1 FROM workbench_browser_origins WHERE owner=? AND execution_id=? AND program_id=? AND version=?`, owner, v.ExecutionID, program, version).Scan(&ok); err != nil {
		return unavailable
	}
	frame, err := s.frames.ReviewedFrame(ctx, uuid.MustParse(v.ExecutionID), v.NodeID)
	if err != nil || frame == nil {
		return unavailable
	}
	defer clear(frame.Bytes)
	if !v.matches(frame) {
		return unavailable
	}
	return nil
}

func (s *service) compareFrame(ctx context.Context, owner string, receipt approval, v *visualCheck) (*visualResult, string) {
	remaining := time.Duration(receipt.ExpiresAt-s.now().UnixMilli()) * time.Millisecond
	if ctx.Err() != nil || remaining <= 0 {
		return nil, "expired"
	}
	if s.comparator == nil || s.frames == nil {
		return nil, "visual_owner"
	}
	if !v.valid() || v.ExecutionID == receipt.ID || uuid.Validate(receipt.ID) != nil {
		return nil, "visual_evidence"
	}
	work, cancel := context.WithTimeout(ctx, min(remaining, visualCompareBudget))
	defer cancel()
	// Both runs must still belong to the same immutable revision. Erased,
	// expired or replaced artifacts cannot be reused after a review.
	var ok int
	err := s.db.QueryRowContext(work, `SELECT 1 FROM workbench_browser_origins a JOIN workbench_browser_origins b
 ON a.owner=b.owner AND a.program_id=b.program_id AND a.version=b.version
 WHERE a.owner=? AND a.execution_id=? AND b.execution_id=?`, owner, v.ExecutionID, receipt.ID).Scan(&ok)
	if err != nil {
		return nil, "visual_evidence"
	}
	defer retention.BeginEvidenceActivity("execution:" + v.ExecutionID)()
	next, err := s.frames.ReviewedFrame(work, uuid.MustParse(receipt.ID), v.NodeID)
	if err != nil || next == nil || len(next.Bytes) == 0 {
		return nil, "visual_evidence"
	}
	defer clear(next.Bytes)
	if next.Width != v.Width || next.Height != v.Height {
		return nil, "visual_viewport"
	}
	base, err := s.frames.ReviewedFrame(work, uuid.MustParse(v.ExecutionID), v.NodeID)
	if err != nil || base == nil {
		return nil, "visual_evidence"
	}
	defer clear(base.Bytes)
	if !v.matches(base) {
		return nil, "visual_evidence"
	}
	if work.Err() != nil || s.now().UnixMilli() >= receipt.ExpiresAt {
		return nil, "expired"
	}
	// No run names, URLs, IDs or reference paths cross this socket. UI Health
	// computes its luminance comparison in memory and returns one scalar.
	frame := func(data []byte) []*visual.CompareArtifact {
		return []*visual.CompareArtifact{{Page: "frame", ScreenshotPng: data}}
	}
	res, err := s.comparator.CompareArtifacts(work, connect.NewRequest(&visual.CompareArtifactsRequest{Base: frame(base.Bytes), Current: frame(next.Bytes)}))
	if err != nil || res == nil || work.Err() != nil {
		return nil, "visual_owner"
	}
	if len(res.Msg.GetDeltas()) != 1 {
		return nil, "visual_result"
	}
	delta := res.Msg.Deltas[0]
	if delta.GetPage() != "frame" || delta.GetLabel() != "" || !(delta.ChangedFraction >= 0 && delta.ChangedFraction <= 1) ||
		!(delta.Status == "identical" && delta.ChangedFraction == 0 || delta.Status == "changed" && delta.ChangedFraction > 0) {
		return nil, "visual_result"
	}
	return &visualResult{Baseline: v.ExecutionID, NodeID: v.NodeID, Width: v.Width, Height: v.Height, Fraction: delta.ChangedFraction}, ""
}
