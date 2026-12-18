package hostreboot

import (
	"context"
	"errors"
	"fmt"
	"time"

	"connectrpc.com/connect"
	uuidgen "github.com/google/uuid"
	apilifecycle "github.com/vrooli/api-core/lifecycle"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"google.golang.org/protobuf/types/known/durationpb"
)

type scenarioOwner struct {
	scenario string
	connect  func(context.Context) (scenarioEndpoint, error)
}

type scenarioEndpoint struct {
	instance string
	client   *apilifecycle.Client
	close    func()
}

func (o scenarioOwner) check(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	endpoint, err := o.connect(ctx)
	if err != nil {
		return err
	}
	defer endpoint.close()
	_, err = endpoint.client.Status(ctx, &commonv1.LifecycleStatusRequest{OperationId: "probe-" + uuidgen.NewString()})
	if !exactOperationMissing(err) {
		return errors.Join(errors.New("owner did not confirm its exact-operation status protocol"), err)
	}
	return nil
}

func (o scenarioOwner) prepare(ctx context.Context, intent Intent) (Receipt, error) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	endpoint, err := o.connect(ctx)
	if err != nil {
		return Receipt{}, err
	}
	defer endpoint.close()
	begin, err := endpoint.client.Prepare(ctx, &commonv1.LifecyclePrepareRequest{
		OperationId: intent.ID, Reason: "coordinated host reboot on boot " + intent.BootID,
	})
	if err != nil {
		return Receipt{}, err
	}
	standing := begin.GetStanding()
	if err := o.validate(endpoint, intent, standing); err != nil {
		return Receipt{}, err
	}
	if !standing.GetAdmissionClosed() {
		return Receipt{}, errors.New("owner did not close admission")
	}
	deadline, _ := ctx.Deadline()
	budget := time.Until(deadline) - time.Second
	if budget <= 0 {
		return Receipt{}, errors.New("owner checkpoint deadline elapsed")
	}
	checkpoint := receiptFromStanding(standing)
	drain, err := endpoint.client.Drain(ctx, &commonv1.LifecycleDrainRequest{
		OperationId: intent.ID, FenceToken: checkpoint.Token, Revision: checkpoint.Revision, Timeout: durationpb.New(budget),
	})
	if err != nil {
		return Receipt{}, err
	}
	if err := o.validateCheckpoint(endpoint, intent, drain.GetStanding(), checkpoint); err != nil {
		return Receipt{}, err
	}
	return checkpoint, nil
}

func (o scenarioOwner) verify(ctx context.Context, intent Intent, checkpoint Receipt) error {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	endpoint, err := o.connect(ctx)
	if err != nil {
		return err
	}
	defer endpoint.close()
	status, err := endpoint.client.Status(ctx, &commonv1.LifecycleStatusRequest{
		OperationId: intent.ID, Revision: checkpoint.Revision,
	})
	if err != nil {
		return err
	}
	return o.validateCheckpoint(endpoint, intent, status.GetStanding(), checkpoint)
}

func (o scenarioOwner) release(ctx context.Context, intent Intent, checkpoint *Receipt) error {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	endpoint, err := o.connect(ctx)
	if err != nil {
		return err
	}
	defer endpoint.close()
	status, err := endpoint.client.Status(ctx, &commonv1.LifecycleStatusRequest{OperationId: intent.ID})
	// Only an explicit protocol-level NotFound from the attested owner
	// means there is no durable receipt for this operation.
	if exactOperationMissing(err) {
		if checkpoint != nil {
			return errors.New("recorded owner checkpoint is missing")
		}
		return nil
	}
	if err != nil {
		return err
	}
	standing := status.GetStanding()
	if err := o.validate(endpoint, intent, standing); err != nil {
		return err
	}
	if checkpoint != nil {
		expected := *checkpoint
		expected.Owner = ""
		if !standing.GetAdmissionClosed() {
			expected.Revision++
		}
		if receiptFromStanding(standing) != expected {
			return errors.New("owner release does not match the recorded checkpoint")
		}
	}
	if !standing.GetAdmissionClosed() {
		if standing.GetPhase() != commonv1.LifecycleMaintenancePhase_LIFECYCLE_MAINTENANCE_PHASE_OPEN {
			return errors.New("owner release receipt did not confirm open admission")
		}
		return nil
	}
	opened, err := endpoint.client.Resume(ctx, &commonv1.LifecycleResumeRequest{
		OperationId: intent.ID, FenceToken: standing.GetFenceToken(), Revision: standing.GetRevision(),
	})
	if err != nil {
		return err
	}
	released := opened.GetStanding()
	if err := o.validate(endpoint, intent, released); err != nil {
		return err
	}
	if released.GetAdmissionClosed() || released.GetPhase() != commonv1.LifecycleMaintenancePhase_LIFECYCLE_MAINTENANCE_PHASE_OPEN ||
		released.GetFenceToken() != standing.GetFenceToken() || released.GetRevision() != standing.GetRevision()+1 || released.GetInterlock() != standing.GetInterlock() {
		return errors.New("owner did not confirm release of the exact checkpoint")
	}
	return nil
}

func (o scenarioOwner) validate(endpoint scenarioEndpoint, intent Intent, standing *commonv1.LifecycleStanding) error {
	if standing.GetScenario() != o.scenario || standing.GetProvider() != o.scenario ||
		standing.GetProviderInstanceId() != endpoint.instance || standing.GetInstanceId() != endpoint.instance ||
		standing.GetFencePersistence() != commonv1.LifecycleFencePersistence_LIFECYCLE_FENCE_PERSISTENCE_OPERATION_DURABLE ||
		standing.GetOperationId() != intent.ID || standing.GetRevision() <= 0 ||
		standing.GetFenceToken() == "" || standing.GetInterlock() == "" {
		return fmt.Errorf("%s lifecycle receipt is missing exact durable owner identity", o.scenario)
	}
	return nil
}

func (o scenarioOwner) validateCheckpoint(endpoint scenarioEndpoint, intent Intent, standing *commonv1.LifecycleStanding, checkpoint Receipt) error {
	if err := o.validate(endpoint, intent, standing); err != nil {
		return err
	}
	checkpoint.Owner = ""
	if receiptFromStanding(standing) != checkpoint {
		return errors.New("owner changed checkpoint identity")
	}
	if !standing.GetAdmissionClosed() || !standing.GetInventoryComplete() || !standing.GetDrained() ||
		standing.GetPhase() != commonv1.LifecycleMaintenancePhase_LIFECYCLE_MAINTENANCE_PHASE_DRAINED ||
		standing.GetAdmitting() != 0 || standing.GetRemaining() != 0 || standing.GetQuiescencePending() ||
		len(standing.GetWork()) != 0 || len(standing.GetManagedComponents()) != 0 || len(standing.GetBlockers()) != 0 {
		return errors.New("owner did not prove complete quiescence")
	}
	return nil
}

func receiptFromStanding(standing *commonv1.LifecycleStanding) Receipt {
	return Receipt{
		Token: standing.GetFenceToken(), Revision: standing.GetRevision(), Interlock: standing.GetInterlock(),
	}
}

func exactOperationMissing(err error) bool {
	return connect.CodeOf(err) == connect.CodeNotFound && connect.IsWireError(err)
}
