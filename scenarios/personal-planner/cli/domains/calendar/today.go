package calendar

import (
	"context"
	"fmt"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar"
)

func (h *handlers) todayCall(c cliapp.OperationContext) (*v.ListTodayAllocationsResponse, error) {
	response, err := h.client.ListTodayAllocations(context.Background(), connect.NewRequest(&v.ListTodayAllocationsRequest{
		LocalDate: c.Flag("date"),
	}))
	if err != nil {
		return nil, cliapp.WrapAPIError("read day plan", err, nil)
	}
	return response.Msg, nil
}

func (h *handlers) todayReport(_ cliapp.OperationContext, response *v.ListTodayAllocationsResponse) cliapp.ListReport {
	summary := []string{fmt.Sprintf("%s · %s", response.GetLocalDate(), response.GetTimezone())}
	scope, totals := "Whole day", response.GetWholeDay()
	if remaining := response.GetRemainingToday(); remaining != nil {
		scope, totals = "Remaining today", remaining
	}
	if totals != nil {
		summary = append(summary, fmt.Sprintf("%s · %d min occupied · %d min safe spare", scope, totals.PlannedOccupancyMinutes, totals.SafeSpareMinutes))
	}
	if freshness := response.GetExternalFreshness(); freshness != "" {
		summary = append(summary, "External calendar "+freshness)
	}
	rows := make([]string, 0, len(response.GetHolds())+len(response.GetAllocations()))
	for _, hold := range response.GetHolds() {
		when := "All day"
		if !hold.GetAllDay() {
			when = fmt.Sprintf("%s–%s", timelineClock(hold.GetStartMinutes()), timelineClock(hold.GetEndMinutes()))
		}
		label := hold.GetTitle()
		if label == "" {
			label = map[string]string{"calendar": "Fixed calendar time", "routine": "Routine commitment",
				"imported": "Imported calendar hold", "protected": "Protected time"}[hold.GetKind()]
		}
		rows = append(rows, fmt.Sprintf("%s · %s", when, label))
	}
	for _, work := range response.GetAllocations() {
		when := "Date assigned"
		if !work.GetDated() {
			when = timelineClock(work.GetStartMinutes())
		}
		detail := fmt.Sprintf("%d min work", work.GetDurationMinutes())
		if setup := work.GetSetupMinutes(); setup > 0 {
			detail += fmt.Sprintf(" + %d min setup", setup)
		}
		rows = append(rows, fmt.Sprintf("%s · %s · %s", when, work.GetTitle(), detail))
	}
	return cliapp.ListReport{Summary: summary, ResultsHeading: "Day plan", Results: rows}
}

func timelineClock(minutes int32) string {
	return fmt.Sprintf("%02d:%02d", minutes/60, minutes%60)
}
