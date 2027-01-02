package neighbours

import (
	"context"

	"connectrpc.com/connect"
	recipientsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/recipients"
	recipientsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/recipients/recipients_v1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/setup"
)

// Bell asks the app that rings when it must not.
type Bell struct{ App }

func (b Bell) QuietTimes(ctx context.Context) ([]setup.QuietTime, error) {
	base, err := b.base(ctx)
	if err != nil {
		return nil, err
	}
	answer, err := recipientsconnect.NewRecipientsServiceClient(b.client(), base).ListQuietWindows(ctx, connect.NewRequest(&recipientsv1.ListQuietWindowsRequest{}))
	if err != nil {
		return nil, err
	}
	var times []setup.QuietTime
	for _, window := range answer.Msg.GetWindows() {
		times = append(times, setup.QuietTime{Weekday: int(window.GetWeekday()), Start: window.GetStart(), End: window.GetEnd()})
	}
	return times, nil
}
