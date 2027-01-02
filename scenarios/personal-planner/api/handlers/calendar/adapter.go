package calendar

import (
	"time"

	"connectrpc.com/connect"
	calendar "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar"
	"google.golang.org/protobuf/types/known/timestamppb"

	d "personal-planner/internal/calendar"
	"personal-planner/internal/httpx"
)

// wireProjection owns the validation of an entire Calendar response. Keep
// the first conversion failure and return no partial response to the client.
type wireProjection struct {
	err error
}

func (p *wireProjection) number(value int, field string) int32 {
	if p.err != nil {
		return 0
	}
	if value < 0 {
		p.err = d.ToConnectError(d.ErrInvalidCalendarData{Field: field})
		return 0
	}
	var wire int32
	wire, p.err = httpx.Int32(value, field)
	return wire
}

func wireResponse[T any](p *wireProjection, message *T) (*connect.Response[T], error) {
	if p.err != nil {
		return nil, p.err
	}
	return connect.NewResponse(message), nil
}

func (p *wireProjection) allocation(a d.Allocation) *calendar.Allocation {
	return &calendar.Allocation{
		Id: a.ID, WorkItemId: a.WorkItemID, Title: a.Title, SourceLabel: a.SourceLabel, LocalDate: a.LocalDate,
		StartMinutes: p.number(a.StartMinutes, "allocation.start_minutes"), DurationMinutes: p.number(a.DurationMinutes, "allocation.duration_minutes"),
		SetupMinutes: p.number(a.SetupMinutes, "allocation.setup_minutes"), State: a.State, CreatedAt: timestamp(a.CreatedAt),
		CarriedFromId: a.CarriedFromID, Dated: a.Dated, Revision: a.Revision, ParentAllocationId: a.ParentAllocationID,
		WorkCompleted: a.WorkCompleted, Locked: a.Locked, Flexible: a.Flexible,
	}
}
func timestamp(t time.Time) *timestamppb.Timestamp { return timestamppb.New(t) }
