package nodereach

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/nodereach/jobcase"
	artifactsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/artifacts"
	artifactsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/artifacts/artifacts_v1connect"
	runsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/runs"
	runsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/runs/runs_v1connect"
)

// CaseRequest uses the same typed inputs the reviewer supplied to Job.Scope.
func CaseRequest(j jobcase.Job) DispatchRequest {
	return DispatchRequest{NodeID: j.NodeID, Scenario: j.Scenario, Verb: j.Verb, Args: append([]string(nil), j.Args...), RequestID: j.RequestID, Timeout: time.Duration(j.TimeoutSeconds) * time.Second}
}

// Abort requests cancellation. A successful request can still return
// CANCEL_REQUESTED or UNCERTAIN. Wait for confirmed termination before retrying.
func (c *Client) Abort(ctx context.Context, runID string, timeout time.Duration) (*runsv1.Run, error) {
	if strings.TrimSpace(runID) == "" || timeout <= 0 {
		return nil, &Error{Kind: ErrInvalidRequest, Err: errors.New("run id and positive timeout required")}
	}
	ctx, cancel := c.requestContext(ctx, timeout)
	defer cancel()
	base, err := c.endpoint(ctx)
	if err != nil {
		return nil, err
	}
	client := runsconnect.NewRunsServiceClient(c.transport(ctx, base), base)
	resp, err := client.AbortRun(ctx, connect.NewRequest(&runsv1.AbortRunRequest{Id: runID}))
	if err != nil {
		return nil, &Error{Kind: ErrTransport, Err: err}
	}
	if resp == nil || resp.Msg.GetRun().GetId() != runID {
		return nil, &Error{Kind: ErrTransport, Err: errors.New("Bridge returned no matching run")}
	}
	return resp.Msg.GetRun(), nil
}

// CaseEvidence requests the small JSON receipt. It never downloads a raw
// artifact, extracts an archive or picks a filesystem path on the caller.
// Use receipt.Check with the saved approval before acting on a result.
func (c *Client) CaseEvidence(ctx context.Context, runID string, timeout time.Duration) (*jobcase.Evidence, error) {
	if strings.TrimSpace(runID) == "" || timeout <= 0 {
		return nil, &Error{Kind: ErrInvalidRequest, Err: errors.New("run id and positive timeout required")}
	}
	ctx, cancel := c.requestContext(ctx, timeout)
	defer cancel()
	base, err := c.endpoint(ctx)
	if err != nil {
		return nil, err
	}
	client := artifactsconnect.NewArtifactsServiceClient(c.transport(ctx, base), base, connect.WithReadMaxBytes(16<<10))
	resp, err := client.GetRunArtifact(ctx, connect.NewRequest(&artifactsv1.GetRunArtifactRequest{RunId: runID, Name: jobcase.Receipt}))
	if err != nil {
		return nil, &Error{Kind: ErrTransport, Err: err}
	}
	var receipt jobcase.Evidence
	if resp == nil || resp.Msg.GetRunId() != runID || resp.Msg.GetName() != jobcase.Receipt || resp.Msg.GetMediaType() != "application/json" ||
		resp.Msg.GetArtifactRef() != "bridge://run/"+runID+"/"+jobcase.Receipt || json.Unmarshal(resp.Msg.GetData(), &receipt) != nil || receipt.RunID != runID ||
		receipt.Scope == "" || receipt.RequestID == "" || receipt.NodeID == "" || receipt.SourceDigest == "" || receipt.FinishedAt.IsZero() {
		return nil, &Error{Kind: ErrTransport, Err: errors.New("Bridge returned no matching case receipt")}
	}
	return &receipt, nil
}
