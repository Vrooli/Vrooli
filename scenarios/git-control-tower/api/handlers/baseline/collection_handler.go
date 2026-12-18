package baseline

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect"

	bl "git-control-tower/internal/baseline"

	baselinesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/baselines"
)

// StartCollectionCapture creates or resumes a durable multi-scenario capture.
// It returns after child runs are started; each child remains finalized by the
// server even if this transport disconnects.
func (s *Server) StartCollectionCapture(ctx context.Context, req *connect.Request[baselinesv1.StartCollectionCaptureRequest]) (*connect.Response[baselinesv1.StartCollectionCaptureResponse], error) {
	m := req.Msg
	rid, repoDir, branch, err := s.resolveTarget(ctx, m.GetRepoId(), m.GetBranch(), false)
	if err != nil {
		return nil, s.wrap("StartCollectionCapture", err)
	}
	targets := make([]bl.CollectionTarget, 0, len(m.GetTargets()))
	for _, target := range m.GetTargets() {
		targets = append(targets, bl.CollectionTarget{Scenario: target.GetScenario(), BaselineName: target.GetBaselineName(), Required: target.GetRequired()})
	}
	started, err := s.svc.StartCollectionCapture(ctx, bl.StartCollectionCaptureRequest{
		RepoID: rid, RepoDir: repoDir, Branch: branch, Name: m.GetName(), Targets: targets, PathSelections: m.GetPathSelections(), PathPolicy: bl.PathSnapshotPolicy{IncludeIgnored: m.GetIncludeIgnored(), RetainContent: m.GetRetainContent()}, CreatedBy: m.GetCreatedBy(), Reason: m.GetReason(), AcknowledgeReanchor: m.GetAcknowledgeReanchor(), ParentReceiptID: m.GetParentReceiptId(),
	})
	if err != nil {
		var policyErr *bl.PathSnapshotPolicyError
		if errors.As(err, &policyErr) {
			return nil, pathSnapshotPolicyConnectError(policyErr)
		}
		return nil, s.wrap("StartCollectionCapture", err)
	}
	for _, pending := range started.Pending {
		s.finalizeCollectionCapture(ctx, rid, pending)
	}
	return connect.NewResponse(&baselinesv1.StartCollectionCaptureResponse{Collection: collectionToProto(started.Collection), Resumed: started.Resumed}), nil
}

func (s *Server) EstimatePathSnapshot(ctx context.Context, req *connect.Request[baselinesv1.EstimatePathSnapshotRequest]) (*connect.Response[baselinesv1.EstimatePathSnapshotResponse], error) {
	m := req.Msg
	_, repoDir, _, err := s.resolveTarget(ctx, m.GetRepoId(), "", false)
	if err != nil {
		return nil, s.wrap("EstimatePathSnapshot", err)
	}
	estimate, err := s.svc.EstimatePathSnapshot(ctx, repoDir, m.GetSelections(), bl.PathSnapshotPolicy{IncludeIgnored: m.GetIncludeIgnored(), RetainContent: m.GetRetainContent()})
	if err != nil {
		return nil, s.wrap("EstimatePathSnapshot", err)
	}
	return connect.NewResponse(&baselinesv1.EstimatePathSnapshotResponse{Estimate: pathSnapshotEstimateToProto(estimate)}), nil
}

// ExtendCollection appends newly discovered, pre-edit scenarios to an existing
// immutable collection. Existing members can never be changed through this RPC.
func (s *Server) ExtendCollection(ctx context.Context, req *connect.Request[baselinesv1.ExtendCollectionRequest]) (*connect.Response[baselinesv1.ExtendCollectionResponse], error) {
	m := req.Msg
	rid, repoDir, branch, err := s.resolveTarget(ctx, m.GetRepoId(), m.GetBranch(), false)
	if err != nil {
		return nil, s.wrap("ExtendCollection", err)
	}
	targets := make([]bl.CollectionTarget, 0, len(m.GetTargets()))
	for _, target := range m.GetTargets() {
		targets = append(targets, bl.CollectionTarget{Scenario: target.GetScenario(), BaselineName: target.GetBaselineName(), Required: target.GetRequired()})
	}
	started, err := s.svc.ExtendCollection(ctx, bl.ExtendCollectionRequest{RepoID: rid, RepoDir: repoDir, Branch: branch, Name: m.GetName(), Targets: targets, CreatedBy: m.GetCreatedBy(), Reason: m.GetReason()})
	if err != nil {
		return nil, s.wrap("ExtendCollection", err)
	}
	for _, pending := range started.Pending {
		s.finalizeCollectionCapture(ctx, rid, pending)
	}
	return connect.NewResponse(&baselinesv1.ExtendCollectionResponse{Collection: collectionToProto(started.Collection), AddedScenarios: started.AddedScenarios, Resumed: started.Resumed}), nil
}

func (s *Server) finalizeCollectionCapture(ctx context.Context, repoID int64, pending bl.PendingCollectionCapture) {
	if s.finalizeCollection != nil {
		s.finalizeCollection(ctx, repoID, pending)
		return
	}
	s.logger.Printf("baselines.CollectionCapture: finalizer started collection=%s scenario=%s run=%s", pending.CollectionName, pending.Scenario, pending.Pending.Run.RunID)
	tailCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), snapshotTailCeiling)
	go func() {
		defer cancel()
		collection, err := s.svc.FinalizeCollectionCapture(tailCtx, repoID, pending)
		if err != nil {
			s.logger.Printf("baselines.CollectionCapture: finalizer failed collection=%s scenario=%s run=%s: %v", pending.CollectionName, pending.Scenario, pending.Pending.Run.RunID, err)
		} else {
			coverage := collection.Coverage()
			s.logger.Printf("baselines.CollectionCapture: terminal commit collection=%s scenario=%s run=%s ready=%d pending=%d failed=%d", pending.CollectionName, pending.Scenario, pending.Pending.Run.RunID, coverage.Ready, coverage.Pending, coverage.Failed)
		}
		deferred, started, dispatchErr := s.svc.StartDeferredCollectionCapture(tailCtx, repoID, pending)
		if dispatchErr != nil {
			s.logger.Printf("baselines.CollectionCapture: deferred dispatch failed collection=%s after=%s: %v", pending.CollectionName, pending.Scenario, dispatchErr)
			return
		}
		if started {
			s.finalizeCollectionCapture(ctx, repoID, deferred)
		}
	}()
}

func (s *Server) GetCollectionStatus(ctx context.Context, req *connect.Request[baselinesv1.GetCollectionStatusRequest]) (*connect.Response[baselinesv1.GetCollectionStatusResponse], error) {
	m := req.Msg
	rid, repoDir, branch, err := s.resolveTarget(ctx, m.GetRepoId(), m.GetBranch(), false)
	if err != nil {
		return nil, s.wrap("GetCollectionStatus", err)
	}
	if err := s.svc.EnsureCollectionCaptureRepoDir(rid, branch, m.GetName(), repoDir); err != nil {
		return nil, s.wrap("GetCollectionStatus", err)
	}
	collection, err := s.svc.StorageLoadCollection(rid, branch, m.GetName())
	if err != nil {
		return nil, s.wrap("GetCollectionStatus", err)
	}
	return connect.NewResponse(&baselinesv1.GetCollectionStatusResponse{Collection: collectionToProto(collection), Standing: bl.CollectionCaptureStanding(collection)}), nil
}

func (s *Server) WaitCollectionCapture(ctx context.Context, req *connect.Request[baselinesv1.WaitCollectionCaptureRequest]) (*connect.Response[baselinesv1.WaitCollectionCaptureResponse], error) {
	m := req.Msg
	rid, repoDir, branch, err := s.resolveTarget(ctx, m.GetRepoId(), m.GetBranch(), false)
	if err != nil {
		return nil, s.wrap("WaitCollectionCapture", err)
	}
	if err := s.svc.EnsureCollectionCaptureRepoDir(rid, branch, m.GetName(), repoDir); err != nil {
		return nil, s.wrap("WaitCollectionCapture", err)
	}
	waitCtx := ctx
	var cancel context.CancelFunc
	if seconds := m.GetTimeoutSeconds(); seconds > 0 {
		waitCtx, cancel = context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
		defer cancel()
	}
	collection, waitErr := s.svc.ResumeCollectionCapture(waitCtx, rid, branch, m.GetName())
	detached := false
	if waitErr != nil {
		var incomplete *bl.CollectionIncompleteError
		if errors.As(waitErr, &incomplete) {
			detached = true
		} else {
			return nil, s.wrap("WaitCollectionCapture", waitErr)
		}
	}
	if collection.Name == "" {
		collection, err = s.svc.StorageLoadCollection(rid, branch, m.GetName())
		if err != nil {
			return nil, s.wrap("WaitCollectionCapture", err)
		}
	}
	return connect.NewResponse(&baselinesv1.WaitCollectionCaptureResponse{Collection: collectionToProto(collection), Standing: bl.CollectionCaptureStanding(collection), Detached: detached}), nil
}

// StartCollectionDiff starts durable child diffs for the explicit selection.
// The immediate response is intentionally a handle report, not a fabricated
// final verdict; callers reattach to each returned child run through the normal
// durable diff status endpoint while the server-owned finalizers persist them.
func (s *Server) StartCollectionDiff(ctx context.Context, req *connect.Request[baselinesv1.StartCollectionDiffRequest]) (*connect.Response[baselinesv1.StartCollectionDiffResponse], error) {
	m := req.Msg
	rid, repoDir, branch, err := s.resolveTarget(ctx, m.GetRepoId(), m.GetBranch(), false)
	if err != nil {
		return nil, s.wrap("StartCollectionDiff", err)
	}
	started, err := s.svc.StartCollectionDiff(ctx, bl.StartCollectionDiffRequest{RepoID: rid, RepoDir: repoDir, Branch: branch, Name: m.GetName(), OperationID: m.GetOperationId(), Scenarios: m.GetScenarios(), ParentReceiptID: m.GetParentReceiptId()})
	if err != nil {
		return nil, s.wrap("StartCollectionDiff", err)
	}
	for _, pending := range started.Pending {
		s.finalizeCollectionDiff(ctx, rid, pending)
	}
	aggregate := bl.AggregateCollectionDiff(started.Collection, started.Members)
	out := &baselinesv1.StartCollectionDiffResponse{Collection: collectionToProto(started.Collection), Classification: string(aggregate.Verdict), OperationId: started.Operation.ID, ParentReceiptId: started.Operation.ParentReceiptID}
	for _, member := range started.Members {
		out.Members = append(out.Members, collectionDiffMemberToProto(member))
	}
	return connect.NewResponse(out), nil
}

func (s *Server) GetCollectionDiffStatus(ctx context.Context, req *connect.Request[baselinesv1.GetCollectionDiffStatusRequest]) (*connect.Response[baselinesv1.GetCollectionDiffStatusResponse], error) {
	m := req.Msg
	rid, _, branch, err := s.resolveTarget(ctx, m.GetRepoId(), m.GetBranch(), false)
	if err != nil {
		return nil, s.wrap("GetCollectionDiffStatus", err)
	}
	collection, operation, standing, err := s.svc.GetCollectionDiffStatus(ctx, rid, branch, m.GetName(), m.GetOperationId())
	if err != nil {
		return nil, s.wrap("GetCollectionDiffStatus", err)
	}
	aggregate := operation.Aggregate(collection)
	out := &baselinesv1.GetCollectionDiffStatusResponse{Collection: collectionToProto(collection), Classification: string(aggregate.Verdict), OperationId: operation.ID, Standing: standing, ParentReceiptId: operation.ParentReceiptID}
	for _, member := range operation.Members {
		out.Members = append(out.Members, collectionDiffMemberToProto(member))
	}
	return connect.NewResponse(out), nil
}

func (s *Server) WaitCollectionDiff(ctx context.Context, req *connect.Request[baselinesv1.WaitCollectionDiffRequest]) (*connect.Response[baselinesv1.WaitCollectionDiffResponse], error) {
	m := req.Msg
	rid, _, branch, err := s.resolveTarget(ctx, m.GetRepoId(), m.GetBranch(), false)
	if err != nil {
		return nil, s.wrap("WaitCollectionDiff", err)
	}
	waitCtx := ctx
	var cancel context.CancelFunc
	if seconds := m.GetTimeoutSeconds(); seconds > 0 {
		waitCtx, cancel = context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
		defer cancel()
	}
	_, _, waitErr := s.svc.WaitCollectionDiff(waitCtx, rid, branch, m.GetName(), m.GetOperationId())
	detached := false
	if waitErr != nil {
		var incomplete *bl.CollectionIncompleteError
		if errors.As(waitErr, &incomplete) {
			detached = true
		} else {
			return nil, s.wrap("WaitCollectionDiff", waitErr)
		}
	}
	collection, operation, standing, statusErr := s.svc.GetCollectionDiffStatus(ctx, rid, branch, m.GetName(), m.GetOperationId())
	if statusErr != nil {
		return nil, s.wrap("WaitCollectionDiff", statusErr)
	}
	if detached && standing.GetDirective() == "" {
		standing.Directive = "wait"
	}
	aggregate := operation.Aggregate(collection)
	out := &baselinesv1.WaitCollectionDiffResponse{Collection: collectionToProto(collection), Classification: string(aggregate.Verdict), OperationId: operation.ID, Standing: standing, Detached: detached, ParentReceiptId: operation.ParentReceiptID}
	for _, member := range operation.Members {
		out.Members = append(out.Members, collectionDiffMemberToProto(member))
	}
	return connect.NewResponse(out), nil
}

func (s *Server) finalizeCollectionDiff(ctx context.Context, repoID int64, pending bl.PendingCollectionDiff) {
	if s.finalizeCollectionDiffFn != nil {
		s.finalizeCollectionDiffFn(ctx, repoID, pending)
		return
	}
	tailCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), snapshotTailCeiling)
	go func() {
		defer cancel()
		if _, err := s.svc.FinalizeCollectionDiff(tailCtx, repoID, pending); err != nil {
			s.logger.Printf("baselines.StartCollectionDiff: finalize failed collection=%s operation=%s scenario=%s: %v", pending.CollectionName, pending.OperationID, pending.Scenario, err)
		}
	}()
}

func (s *Server) DeleteCollection(ctx context.Context, req *connect.Request[baselinesv1.DeleteCollectionRequest]) (*connect.Response[baselinesv1.DeleteCollectionResponse], error) {
	m := req.Msg
	rid, _, branch, err := s.resolveTarget(ctx, m.GetRepoId(), m.GetBranch(), false)
	if err != nil {
		return nil, s.wrap("DeleteCollection", err)
	}
	if err := s.svc.DeleteCollection(ctx, rid, branch, m.GetName()); err != nil {
		return nil, s.wrap("DeleteCollection", err)
	}
	return connect.NewResponse(&baselinesv1.DeleteCollectionResponse{Deleted: true}), nil
}

func (s *Server) CapturePathSnapshot(ctx context.Context, req *connect.Request[baselinesv1.CapturePathSnapshotRequest]) (*connect.Response[baselinesv1.CapturePathSnapshotResponse], error) {
	m := req.Msg
	rid, repoDir, branch, err := s.resolveTarget(ctx, m.GetRepoId(), m.GetBranch(), false)
	if err != nil {
		return nil, s.wrap("CapturePathSnapshot", err)
	}
	captured, err := s.svc.CapturePathSnapshot(ctx, bl.CapturePathSnapshotRequest{RepoID: rid, RepoDir: repoDir, Branch: branch, Name: m.GetName(), Selections: m.GetSelections(), Retention: time.Duration(m.GetRetentionSeconds()) * time.Second, Policy: bl.PathSnapshotPolicy{IncludeIgnored: m.GetIncludeIgnored(), RetainContent: m.GetRetainContent()}})
	if err != nil {
		var policyErr *bl.PathSnapshotPolicyError
		if errors.As(err, &policyErr) {
			return nil, pathSnapshotPolicyConnectError(policyErr)
		}
		return nil, s.wrap("CapturePathSnapshot", err)
	}
	return connect.NewResponse(&baselinesv1.CapturePathSnapshotResponse{Snapshot: pathSnapshotToProto(captured.Snapshot), Resumed: captured.Resumed}), nil
}

func pathSnapshotPolicyConnectError(policyErr *bl.PathSnapshotPolicyError) error {
	cerr := connect.NewError(connect.CodeFailedPrecondition, policyErr)
	if detail, err := connect.NewErrorDetail(&baselinesv1.PathSnapshotPolicyViolation{Estimate: pathSnapshotEstimateToProto(policyErr.Estimate)}); err == nil {
		cerr.AddDetail(detail)
	}
	return cerr
}

func (s *Server) GetPathSnapshot(ctx context.Context, req *connect.Request[baselinesv1.GetPathSnapshotRequest]) (*connect.Response[baselinesv1.GetPathSnapshotResponse], error) {
	m := req.Msg
	rid, _, branch, err := s.resolveTarget(ctx, m.GetRepoId(), m.GetBranch(), false)
	if err != nil {
		return nil, s.wrap("GetPathSnapshot", err)
	}
	snapshot, err := s.svc.StorageLoadPathSnapshot(rid, branch, m.GetName())
	if err != nil {
		return nil, s.wrap("GetPathSnapshot", err)
	}
	return connect.NewResponse(&baselinesv1.GetPathSnapshotResponse{Snapshot: pathSnapshotToProto(snapshot)}), nil
}

func (s *Server) DiffPathSnapshots(ctx context.Context, req *connect.Request[baselinesv1.DiffPathSnapshotsRequest]) (*connect.Response[baselinesv1.DiffPathSnapshotsResponse], error) {
	m := req.Msg
	rid, _, branch, err := s.resolveTarget(ctx, m.GetRepoId(), m.GetBranch(), false)
	if err != nil {
		return nil, s.wrap("DiffPathSnapshots", err)
	}
	before, err := s.svc.StorageLoadPathSnapshot(rid, branch, m.GetBeforeName())
	if err != nil {
		return nil, s.wrap("DiffPathSnapshots", err)
	}
	after, err := s.svc.StorageLoadPathSnapshot(rid, branch, m.GetAfterName())
	if err != nil {
		return nil, s.wrap("DiffPathSnapshots", err)
	}
	out := &baselinesv1.DiffPathSnapshotsResponse{Classification: "informational-source-evidence"}
	deltas, err := bl.FilterSourceDeltas(bl.DiffPathSnapshots(before, after), m.GetSelections())
	if err != nil {
		return nil, s.wrap("DiffPathSnapshots", err)
	}
	for _, delta := range deltas {
		out.Deltas = append(out.Deltas, sourceDeltaToProto(delta))
	}
	return connect.NewResponse(out), nil
}

func (s *Server) DeletePathSnapshot(ctx context.Context, req *connect.Request[baselinesv1.DeletePathSnapshotRequest]) (*connect.Response[baselinesv1.DeletePathSnapshotResponse], error) {
	m := req.Msg
	rid, _, branch, err := s.resolveTarget(ctx, m.GetRepoId(), m.GetBranch(), false)
	if err != nil {
		return nil, s.wrap("DeletePathSnapshot", err)
	}
	if err := s.svc.DeletePathSnapshot(ctx, rid, branch, m.GetName()); err != nil {
		return nil, s.wrap("DeletePathSnapshot", err)
	}
	return connect.NewResponse(&baselinesv1.DeletePathSnapshotResponse{Deleted: true}), nil
}
