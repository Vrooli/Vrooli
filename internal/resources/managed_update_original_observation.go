package resources

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/process"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

func observeManagedUpdateOriginal(ctx context.Context, u ManagedServiceUpdate) (*ManagedUpdateProof, error) {
	if u.Original.InitialLaunch != nil {
		a, _, err := readOpenRGBInitialServing(u.Original)
		if err != nil {
			return nil, err
		}
		owner := &Controller{Root: a.Runtime.Root, Home: a.Runtime.Home}
		state, err := owner.observeOpenRGBInitialProcess(ctx, a)
		if err != nil || !sameOpenRGBInitialState(state, u.Original) {
			return nil, errors.Join(errors.New("initial OpenRGB original changed during update qualification"), err)
		}
		return &ManagedUpdateProof{PID: state.PID, Incarnation: state.Incarnation, InstanceID: state.InstanceID, ArtifactSHA256: state.ArtifactSHA256, ObservedAt: time.Now().UTC(), OwnedListener: true, Ready: true}, nil
	}
	if u.Original.UpdateLaunch != nil {
		old, p, contract, err := managedUpdateRecordedOriginal(u)
		if err != nil {
			return nil, err
		}
		observed, err := observeManagedUpdateProcess(ctx, old, p, contract)
		return observed.Proof, err
	}
	if u.OriginalScope == nil {
		return nil, fmt.Errorf("original verification requires an exact native scope")
	}
	before, err := platform.InspectServiceScope(ctx, *u.OriginalScope)
	if err != nil {
		return nil, err
	}
	if !before.RootAlive || !before.TreePopulated {
		return nil, fmt.Errorf("original native service is not running")
	}
	if err := verifyManagedServiceOwnership(u.Original); err != nil {
		return nil, err
	}
	image, err := platform.OpenProcessExecutable(u.Original.PID)
	if err != nil {
		return nil, err
	}
	digest, err := managedUpdateImageDigest(ctx, image)
	_ = image.Close()
	if err != nil {
		return nil, err
	}
	if digest != u.Rollback.Artifact.SHA256 {
		return nil, fmt.Errorf("original image differs from retained rollback")
	}
	port := u.Rollback.Manifest.Ports[0].Host
	if err := managedUpdateOwnedListener(port, u.Original.PID); err != nil {
		return nil, err
	}
	key := resourcedeployment.ServicePortEnvironmentName(u.Rollback.Manifest.ManagedService.UpdatePolicy.CandidatePort)
	values := map[string]string{key: strconv.Itoa(port)}
	client, err := observeManagedUpdateReadiness(ctx, u.Rollback, port, values, nil)
	if err != nil {
		return nil, fmt.Errorf("original readiness failed: %w", err)
	}
	defer client.CloseIdleConnections()
	metrics, err := observeManagedUpdateMetrics(ctx, client, port, u.Rollback)
	if err != nil {
		return nil, err
	}
	incarnation, err := process.Incarnation(u.Original.PID)
	if err != nil || incarnation != u.Original.Incarnation {
		return nil, fmt.Errorf("original incarnation changed during verification")
	}
	after, err := platform.InspectServiceScope(ctx, *u.OriginalScope)
	if err != nil || !after.RootAlive || !after.TreePopulated {
		return nil, fmt.Errorf("original native owner changed during verification")
	}
	return &ManagedUpdateProof{PID: u.Original.PID, Incarnation: incarnation, InstanceID: u.Original.InstanceID, ArtifactSHA256: digest, ObservedAt: time.Now().UTC(), OwnedListener: true, Ready: true, Metrics: metrics}, nil
}
