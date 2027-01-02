package neighbours

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	destinationsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/destinations"
	destinationsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/destinations/destinations_v1connect"
	drillsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/drills"
	drillsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/drills/drills_v1connect"
	plansv1 "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/plans"
	plansconnect "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/plans/plans_v1connect"
	runsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/runs"
	runsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/runs/runs_v1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/setup"
)

// Copies asks the app that makes copies.
type Copies struct{ App }

func (c Copies) Plans(ctx context.Context) ([]setup.CopyPlan, error) {
	base, err := c.base(ctx)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	destinations := destinationsconnect.NewDestinationsServiceClient(c.client(), base)
	for token := ""; ; {
		page, err := destinations.ListDestinations(ctx, connect.NewRequest(&destinationsv1.ListDestinationsRequest{PageToken: token}))
		if err != nil {
			return nil, err
		}
		for _, place := range page.Msg.GetDestinations() {
			names[place.GetId()] = place.GetName()
		}
		if token = page.Msg.GetNextPageToken(); token == "" {
			break
		}
	}
	var plans []setup.CopyPlan
	client := plansconnect.NewPlansServiceClient(c.client(), base)
	for token := ""; ; {
		page, err := client.ListPlans(ctx, connect.NewRequest(&plansv1.ListPlansRequest{PageToken: token}))
		if err != nil {
			return nil, err
		}
		for _, plan := range page.Msg.GetPlans() {
			one := setup.CopyPlan{ID: plan.GetId(), On: plan.GetEnabled() && plan.GetSchedule() != ""}
			for _, id := range plan.GetDestinationIds() {
				if name := names[id]; name != "" {
					one.Places = append(one.Places, name)
				}
			}
			plans = append(plans, one)
		}
		if token = page.Msg.GetNextPageToken(); token == "" {
			return plans, nil
		}
	}
}

func (c Copies) Health(ctx context.Context) (setup.CopyHealth, error) {
	base, err := c.base(ctx)
	if err != nil {
		return setup.CopyHealth{}, err
	}
	answer, err := runsconnect.NewRunsServiceClient(c.client(), base).ListTargetStatus(ctx, connect.NewRequest(&runsv1.ListTargetStatusRequest{}))
	if err != nil {
		return setup.CopyHealth{}, err
	}
	var health setup.CopyHealth
	for _, status := range answer.Msg.GetStatuses() {
		switch status.GetLastRunStatus() {
		case runsv1.RunStatus_RUN_STATUS_FAILED, runsv1.RunStatus_RUN_STATUS_PARTIAL_FAILED:
			health.Failed = true
		}
		if status.GetOverdue() {
			health.Late++
		}
		if at := status.GetLastSuccessAt(); at != nil && at.AsTime().After(health.LastAt) {
			health.LastAt = at.AsTime()
		}
	}
	return health, nil
}

// lookBack is how many practices are read. The newest come first.
const lookBack = 100

func (c Copies) Practices(ctx context.Context) ([]setup.Practice, error) {
	base, err := c.base(ctx)
	if err != nil {
		return nil, err
	}
	answer, err := drillsconnect.NewRecoveryDrillsServiceClient(c.client(), base).ListDrills(ctx, connect.NewRequest(&drillsv1.ListDrillsRequest{PageSize: lookBack}))
	if err != nil {
		return nil, err
	}
	var practices []setup.Practice
	for _, drill := range answer.Msg.GetDrills() {
		// One that ended before it could test anything says nothing about the copies.
		if drill.GetRetiredAt() != nil || drill.GetStatus() == drillsv1.DrillStatus_DRILL_STATUS_NOT_TESTED {
			continue
		}
		practice := setup.Practice{At: drill.GetRequestedAt().AsTime()}
		if at := drill.GetFinishedAt(); at != nil {
			practice.At = at.AsTime()
		}
		switch drill.GetStatus() {
		case drillsv1.DrillStatus_DRILL_STATUS_REQUESTED, drillsv1.DrillStatus_DRILL_STATUS_RUNNING:
			practice.Running = true
		case drillsv1.DrillStatus_DRILL_STATUS_VERIFIED:
			practice.Worked = true
		}
		practices = append(practices, practice)
	}
	return practices, nil
}

// Practise runs until the practice ended, which can take minutes.
func (c Copies) Practise(ctx context.Context, plan, key string) error {
	base, err := c.base(ctx)
	if err != nil {
		return err
	}
	client := drillsconnect.NewRecoveryDrillsServiceClient(noLimit(c.client()), base)
	preview, err := client.PreviewDrill(ctx, connect.NewRequest(&drillsv1.PreviewDrillRequest{PlanId: plan}))
	if err != nil {
		return err
	}
	if !preview.Msg.GetEligible() {
		return errors.New(preview.Msg.GetReason())
	}
	_, err = client.RunDrill(ctx, connect.NewRequest(&drillsv1.RunDrillRequest{
		PlanId: plan, TargetId: preview.Msg.GetTargetId(), DestinationId: preview.Msg.GetDestinationId(), IdempotencyKey: key,
	}))
	return err
}
