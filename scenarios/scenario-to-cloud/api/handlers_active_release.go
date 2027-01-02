package main

import (
	"context"
	"errors"
	"time"

	"scenario-to-cloud/bundle"
	"scenario-to-cloud/domain"
	"scenario-to-cloud/evidence"
	"scenario-to-cloud/execplan"
)

// Ask the target owner for the deployment-scoped pointer and its inventory
// together. A switch in progress is never evidence of a completed activation.
func (s *Server) activeRelease(ctx context.Context, dc *DeploymentContext) (*bundle.TargetReleaseListing, error) {
	listing, err := bundle.ListTargetReleases(ctx, s.reachFor(dc), s.targetFor(dc), dc.ID)
	if err != nil {
		return nil, errors.New("target release inventory unavailable")
	}
	if listing.DeploymentID != dc.ID || listing.InterruptedActivation != nil || listing.Active == nil || listing.Active.ActiveRelease == "" {
		return nil, errors.New("target has no confirmed active release for this deployment")
	}
	return &listing, nil
}

type releaseTargetReader struct{ server *Server }

func (r releaseTargetReader) ReadActiveRelease(ctx context.Context, id string) (evidence.TargetReceipt, error) {
	dc, loadErr := r.server.loadDeploymentContext(ctx, id)
	if loadErr != nil {
		return evidence.TargetReceipt{}, loadErr
	}
	listing, err := r.server.activeRelease(ctx, dc)
	if err != nil {
		return evidence.TargetReceipt{}, err
	}
	a := listing.Active
	return evidence.TargetReceipt{ActiveRelease: a.ActiveRelease, PreviousRelease: a.PreviousRelease, OperationID: a.OperationID, Fence: a.Fence, ActivatedAt: a.ActivatedAt}, nil
}

// A stale activation remains historical. A new signed observation requires
// proof from the machine and an unchanged local generation across the read.
func (s *Server) observeDeploymentActivation(ctx context.Context, dep *domain.Deployment, op *domain.CloudOperation, rel domain.ReceiptRelease, expected domain.ReceiptExpectation) (time.Time, error) {
	if expected.OperationID != op.ID || rel.ReleaseDigest == "" || !sameReceiptDigest(expected.ReleaseDigest, rel.ReleaseDigest) {
		return time.Time{}, errors.New("an exact operation and release are required to observe the active deployment")
	}
	dc, loadErr := s.loadDeploymentContext(ctx, dep.ID)
	if loadErr != nil || dc.Deployment.Fence != dep.Fence || dc.Deployment.Target != dep.Target {
		return time.Time{}, errors.New("deployment changed before reading the target")
	}
	listing, err := s.activeRelease(ctx, dc)
	if err != nil {
		return time.Time{}, err
	}
	step, ok := op.Receipt(execplan.OpReleaseActivate)
	if !ok || listing.Active.OperationID != op.ID || listing.Active.Fence != step.Fence {
		return time.Time{}, errors.New("target activation differs from the committed operation")
	}
	if _, _, ok := observedTargetRelease(*listing, rel.ReleaseDigest, *dep.BundleSHA256); !ok {
		return time.Time{}, errors.New("target release or archive differs from the recorded deployment")
	}
	at := s.publication().now().UTC()
	current, err := s.repo.DeployedOperation(ctx, dep)
	if err != nil || current.ID != op.ID || current.Fence != op.Fence || current.PlanDigest != op.PlanDigest {
		return time.Time{}, errors.New("deployment changed while reading the active release")
	}
	return at, nil
}
