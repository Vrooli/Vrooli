package workbench

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	visual "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/visualhealth"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/evidence"
)

type fixtureFrames struct {
	prior     string
	artifact  string
	fault     string
	afterNext func()
	reads     int
	current   bool
}

func (f *fixtureFrames) ReviewedFrame(_ context.Context, id uuid.UUID, node string) (*evidence.ReviewedFrame, error) {
	f.reads++
	if node != "open" {
		return nil, errors.New("unapproved node")
	}
	frame := &evidence.ReviewedFrame{Bytes: []byte("baseline-private"), Width: 80, Height: 50, ArtifactID: f.artifact, SHA256: strings.Repeat("1", 64)}
	if id.String() != f.prior {
		f.current = true
		frame.Bytes = []byte("current-private")
		frame.ArtifactID = uuid.NewString()
		frame.SHA256 = strings.Repeat("2", 64)
		if f.fault == "viewport" {
			frame.Width++
		}
		if f.afterNext != nil {
			f.afterNext()
		}
	} else if f.current {
		if f.fault == "erased" {
			return nil, errors.New("no retained frame")
		}
		if f.fault == "replaced" {
			frame.SHA256 = strings.Repeat("3", 64)
		}
	}
	return frame, nil
}

type fixtureComparator struct {
	t     *testing.T
	fault string
	count int
	sent  *visual.CompareArtifactsRequest
}

func (f *fixtureComparator) CompareArtifacts(ctx context.Context, req *connect.Request[visual.CompareArtifactsRequest]) (*connect.Response[visual.CompareArtifactsResponse], error) {
	f.count++
	f.sent = req.Msg
	_, bounded := ctx.Deadline()
	require.True(f.t, bounded)
	require.Empty(f.t, req.Msg.BaseRunId+req.Msg.CurrentRunId+req.Msg.Scenario)
	for i, pair := range [][]*visual.CompareArtifact{req.Msg.Base, req.Msg.Current} {
		require.Len(f.t, pair, 1)
		require.Equal(f.t, "frame", pair[0].Page)
		require.Empty(f.t, pair[0].Label)
		require.Nil(f.t, pair[0].ScreenshotRef)
		require.Equal(f.t, []string{"baseline-private", "current-private"}[i], string(pair[0].ScreenshotPng))
	}
	d := &visual.VisualDelta{Page: "frame", Status: "changed", ChangedFraction: 0.25}
	switch f.fault {
	case "owner":
		return nil, errors.New("private address")
	case "same":
		d.Status = "identical"
		d.ChangedFraction = 0
	case "wrong":
		d.Page = "another page"
	case "nan":
		d.ChangedFraction = math.NaN()
	case "false_pass":
		d.Status = "identical"
	case "unavailable":
		d.Status = "pixels-unavailable"
	}
	return connect.NewResponse(&visual.CompareArtifactsResponse{Deltas: []*visual.VisualDelta{d}}), nil
}

func visualSetup(t *testing.T) (*studioFixture, program, launch, *fixtureFrames, *fixtureComparator) {
	f, web, request := studioSetup(t)
	frames := &fixtureFrames{prior: uuid.NewString(), artifact: uuid.NewString()}
	ok, err := f.claimBrowserRun(t.Context(), "mine", origin{ExecutionID: frames.prior, ProgramID: web.ID, Version: 1}, nil, 0)
	require.NoError(t, err)
	require.True(t, ok)
	comparator := &fixtureComparator{t: t}
	f.frames = frames
	f.comparator = comparator
	f.browser = &checkedBrowser{studioFixture: f, observed: &contracts.JourneyObservation{Steps: []contracts.JourneyStep{{NodeID: "open"}}}}
	request.Browser.Validation = &checkPlan{checkPolicy: checkPolicy{Accessibility: "off", Lighthouse: "off", Console: "off", Network: "off", Effort: "off", Prediction: "off", MaxClicks: 1, MaxDistance: 1, MaxDifficulty: 1},
		Visual: &visualCheck{Mode: "block", Consent: true, ExecutionID: frames.prior, NodeID: "open", ArtifactID: frames.artifact, SHA256: strings.Repeat("1", 64), Width: 80, Height: 50}}
	return f, web, request, frames, comparator
}

func TestVisualReviewExactApprovalAndAttribution(t *testing.T) {
	f, web, request, frames, owner := visualSetup(t)
	v := request.Browser.Validation.Visual
	path := "programs/" + web.ID
	deny := func() { t.Helper(); f.request(t, "POST", path+"/review", request, 400, nil) }
	f.mode = "denied"
	f.request(t, "POST", path+"/review", request, 403, nil)
	f.mode = ""
	v.Consent = false
	deny()
	v.Consent = true
	v.NodeID = "other"
	deny()
	v.NodeID = "open"
	request.Browser.Profile = "validation"
	deny()
	request.Browser.Profile = "minimal"
	v.ExecutionID = uuid.NewString()
	deny()
	v.ExecutionID = frames.prior
	require.Zero(t, frames.reads)
	v.SHA256 = strings.Repeat("2", 64)
	deny()
	v.SHA256 = strings.Repeat("1", 64)
	v.Width++
	deny()
	v.Width--
	v.ArtifactID = uuid.NewString()
	deny()
	v.ArtifactID = frames.artifact
	approved := f.approve(t, web, request)
	v.Mode = "report"
	f.request(t, "POST", path+"/run", approved, 428, nil)
	v.Mode = "block"
	for _, column := range []string{"version=2", "owner='other'", "program_id='other'"} {
		_, err := f.db.ExecContext(t.Context(), "UPDATE workbench_browser_origins SET "+column)
		require.NoError(t, err)
		deny()
		_, err = f.db.ExecContext(t.Context(), "UPDATE workbench_browser_origins SET owner='mine',version=1,program_id=?", web.ID)
		require.NoError(t, err)
	}
	require.Zero(t, owner.count)
	require.Zero(t, f.opened.Load())
}

func TestVisualApprovalEndToEnd(t *testing.T) {
	for _, tc := range []struct {
		fault, mode, quality, detail string
		calls, native                int
	}{
		{"changed", "block", "blocked", "\"fraction\":0.25", 1, 0},
		{"same", "block", "passed", "\"fraction\":0", 1, 1},
		{"changed", "report", "findings", "\"fraction\":0.25", 1, 1},
		{"owner", "report", "not_evaluated", "visual_owner", 1, 1},
		{"false_pass", "block", "blocked", "visual_result", 1, 0},
		{"unavailable", "block", "blocked", "visual_result", 1, 0},
		{"wrong", "block", "blocked", "visual_result", 1, 0},
		{"nan", "block", "blocked", "visual_result", 1, 0},
		{"viewport", "block", "blocked", "visual_viewport", 0, 0},
		{"erased", "block", "blocked", "visual_evidence", 0, 0},
		{"replaced", "block", "blocked", "visual_evidence", 0, 0},
		{"expires", "block", "blocked", "expired", 0, 0},
	} {
		t.Run(tc.mode+"_"+tc.fault, func(t *testing.T) {
			f, web, request, frames, owner := visualSetup(t)
			frames.fault = tc.fault
			owner.fault = tc.fault
			if tc.fault == "expires" {
				frames.afterNext = func() { f.clock.Advance(6 * time.Minute) }
			}
			request.Browser.Validation.Visual.Mode = tc.mode
			approval := f.approve(t, web, request)
			require.Zero(t, owner.count)
			f.request(t, "POST", "programs/"+web.ID+"/run", approval, 200, nil)
			require.Equal(t, tc.calls, owner.count)
			require.Equal(t, int32(tc.native), f.native.Load())
			detail := f.request(t, "GET", "origins?execution_id="+approval.Approval.ID, nil, 200, nil)
			require.Contains(t, detail, "\"quality\":\""+tc.quality+"\"")
			require.Contains(t, detail, tc.detail)
			for _, field := range []string{"-private", "consent", "sha256", "private address", frames.artifact, "screenshot_png"} {
				require.NotContains(t, detail, field)
			}
			if owner.sent != nil {
				for _, im := range []*visual.CompareArtifact{owner.sent.Base[0], owner.sent.Current[0]} {
					require.Equal(t, make([]byte, len(im.ScreenshotPng)), im.ScreenshotPng)
				}
			}
			if tc.fault == "same" {
				f.request(t, "POST", "programs/"+web.ID+"/run", approval, 200, nil)
				require.Equal(t, 1, owner.count)
				require.Equal(t, int32(1), f.opened.Load())
			}
		})
	}
}
