package mocks

import (
	"context"
	"time"

	"data-backup-manager/internal/destinationreadiness"
	"data-backup-manager/internal/destinations"
	"data-backup-manager/internal/engine"
)

// FakeService satisfies destinations.Service for handler tests that should not
// pull validation/repository/engine plumbing into scope. Records inputs and
// returns canned values gated on per-method error knobs.
type FakeService struct {
	// CreateDestination
	CreateInputs []destinations.CreateInput
	CreateOut    destinations.Destination
	CreateErr    error
	ImportInput  destinations.ImportExistingInput
	ImportOut    destinations.Destination
	ImportErr    error

	// GetDestination
	GetID      string
	GetOut     destinations.Destination
	GetErr     error
	ResolveOut destinations.Destination
	ResolveErr error

	// ListDestinations
	ListOut []destinations.Destination
	ListErr error

	// UpdateDestination
	UpdateInputs []destinations.UpdateInput
	UpdateOut    destinations.Destination
	UpdateErr    error

	BindRecoveryID    string
	BindIdentityInput destinationreadiness.DeviceIdentity
	RelocationPath    string
	BindRecoveryOut   destinations.Destination
	BindRecoveryErr   error

	// DeleteDestination
	DeleteIDs []string
	DeleteOut bool
	DeleteErr error

	MeasurementOut destinations.Measurement
	MaintenanceOut destinations.Maintenance

	// GetDestinationUsage
	UsageID  string
	UsageOut destinations.UsageReport
	UsageErr error

	// WouldBlock
	WouldBlockID      string
	WouldBlockPending int64
	WouldBlockOut     bool
	WouldBlockReason  string
	WouldBlockErr     error

	ReconcileErr error
}

// Compile-time guarantee.
var _ destinations.Service = (*FakeService)(nil)

func (f *FakeService) CreateDestination(_ context.Context, in destinations.CreateInput) (destinations.Destination, error) {
	f.CreateInputs = append(f.CreateInputs, in)
	if f.CreateErr != nil {
		return destinations.Destination{}, f.CreateErr
	}
	return f.CreateOut, nil
}

func (f *FakeService) ImportExistingDestination(_ context.Context, in destinations.ImportExistingInput) (destinations.Destination, error) {
	f.ImportInput = in
	if f.ImportErr != nil {
		return destinations.Destination{}, f.ImportErr
	}
	return f.ImportOut, nil
}

func (f *FakeService) GetDestination(_ context.Context, id string) (destinations.Destination, error) {
	f.GetID = id
	if f.GetErr != nil {
		return destinations.Destination{}, f.GetErr
	}
	return f.GetOut, nil
}

func (f *FakeService) ResolveForUse(_ context.Context, id string) (destinations.Destination, error) {
	f.GetID = id
	if f.ResolveErr != nil {
		return destinations.Destination{}, f.ResolveErr
	}
	if f.ResolveOut.ID != "" {
		return f.ResolveOut, nil
	}
	return f.GetOut, f.GetErr
}

func (f *FakeService) WithResolvedDestination(ctx context.Context, id string, use func(destinations.Destination) error) error {
	d, err := f.ResolveForUse(ctx, id)
	if err != nil {
		return err
	}
	if use == nil {
		return nil
	}
	return use(d)
}

func (f *FakeService) WithResolvedDestinationForRead(ctx context.Context, id string, use func(destinations.Destination) error) error {
	return f.WithResolvedDestination(ctx, id, use)
}

func (f *FakeService) ProveStore(ctx context.Context, id string) (destinations.Destination, error) {
	return f.ResolveForUse(ctx, id)
}

func (f *FakeService) Reachable(ctx context.Context, id string) error {
	_, err := f.ResolveForUse(ctx, id)
	return err
}

func (f *FakeService) MeasureUsage(context.Context, string) (destinations.Measurement, error) {
	return f.MeasurementOut, f.UsageErr
}

func (f *FakeService) Maintain(context.Context, string) (destinations.Maintenance, error) {
	return f.MaintenanceOut, nil
}

func (f *FakeService) LastMaintenance(context.Context, string) (destinations.Maintenance, error) {
	return f.MaintenanceOut, nil
}

func (f *FakeService) LastOpening(context.Context, string) (time.Duration, error) {
	return 0, nil
}

func (f *FakeService) LastMeasurement(context.Context, string) (destinations.Measurement, bool, error) {
	return f.MeasurementOut, !f.MeasurementOut.MeasuredAt.IsZero(), nil
}

func (f *FakeService) WithResolvedDestinationForWrite(ctx context.Context, id string, use func(destinations.Destination) error) error {
	return f.WithResolvedDestination(ctx, id, use)
}

func (f *FakeService) ListDestinations(_ context.Context, _ int) ([]destinations.Destination, error) {
	if f.ListErr != nil {
		return nil, f.ListErr
	}
	return f.ListOut, nil
}

func (f *FakeService) ListTargetSnapshots(context.Context, string, string, string) ([]engine.Snapshot, error) {
	return nil, nil
}

func (f *FakeService) UpdateDestination(_ context.Context, in destinations.UpdateInput) (destinations.Destination, error) {
	f.UpdateInputs = append(f.UpdateInputs, in)
	if f.UpdateErr != nil {
		return destinations.Destination{}, f.UpdateErr
	}
	return f.UpdateOut, nil
}

func (f *FakeService) BindRecoveryIdentity(_ context.Context, id string, identity destinationreadiness.DeviceIdentity) (destinations.Destination, error) {
	f.BindRecoveryID = id
	f.BindIdentityInput = identity
	if f.BindRecoveryErr != nil {
		return destinations.Destination{}, f.BindRecoveryErr
	}
	return f.BindRecoveryOut, nil
}

func (f *FakeService) RelocateFilesystemDestination(ctx context.Context, id, location string, identity destinationreadiness.DeviceIdentity) (destinations.Destination, error) {
	f.RelocationPath = location
	return f.BindRecoveryIdentity(ctx, id, identity)
}

func (f *FakeService) DeleteDestination(_ context.Context, id string, _ bool) (bool, error) {
	f.DeleteIDs = append(f.DeleteIDs, id)
	if f.DeleteErr != nil {
		return false, f.DeleteErr
	}
	return f.DeleteOut, nil
}

func (f *FakeService) GetDestinationUsage(_ context.Context, id string) (destinations.UsageReport, error) {
	f.UsageID = id
	if f.UsageErr != nil {
		return destinations.UsageReport{}, f.UsageErr
	}
	return f.UsageOut, nil
}

func (f *FakeService) WouldBlock(_ context.Context, destinationID string, pendingBytes int64) (bool, string, error) {
	f.WouldBlockID = destinationID
	f.WouldBlockPending = pendingBytes
	if f.WouldBlockErr != nil {
		return false, "", f.WouldBlockErr
	}
	return f.WouldBlockOut, f.WouldBlockReason, nil
}

func (f *FakeService) ReconcileCredentialReferences(_ context.Context) error {
	return f.ReconcileErr
}
