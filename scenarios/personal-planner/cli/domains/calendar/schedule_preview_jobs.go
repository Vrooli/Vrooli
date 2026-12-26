package calendar

import (
	"context"
	"fmt"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar"
)

func (h *handlers) startSchedulePreviewCall(c cliapp.OperationContext) (*v.SchedulePreviewJobResponse, error) {
	scope, err := schedulePreviewFlags(c, 90)
	if err != nil {
		return nil, err
	}
	res, err := h.client.StartSchedulePreview(context.Background(), connect.NewRequest(&v.StartSchedulePreviewRequest{
		RequestKey: c.Flag("request-key"), LocalDate: scope.LocalDate, StartMinutes: scope.StartMinutes,
		WorkItemIds: scope.WorkItemIds, HorizonDays: scope.HorizonDays, WorkPolicies: scope.WorkPolicies,
	}))
	if err != nil {
		return nil, cliapp.WrapAPIError("start schedule preview", err, nil)
	}
	return res.Msg, nil
}

func (h *handlers) getSchedulePreviewJobCall(c cliapp.OperationContext) (*v.SchedulePreviewJobResponse, error) {
	res, err := h.client.GetSchedulePreviewJob(context.Background(), connect.NewRequest(&v.GetSchedulePreviewJobRequest{JobId: c.Flag("job-id")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("read schedule preview job", err, nil)
	}
	return res.Msg, nil
}

func (h *handlers) cancelSchedulePreviewJobCall(c cliapp.OperationContext) (*v.SchedulePreviewJobResponse, error) {
	res, err := h.client.CancelSchedulePreviewJob(context.Background(), connect.NewRequest(&v.CancelSchedulePreviewJobRequest{JobId: c.Flag("job-id")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("cancel schedule preview", err, nil)
	}
	return res.Msg, nil
}

func schedulePreviewJobSummary(job *v.SchedulePreviewJob) []string {
	if job == nil {
		return []string{"No current background preview."}
	}
	lines := []string{fmt.Sprintf("Background preview %s is %s (%d of %d items processed).", job.Id, job.State, job.Completed, job.Total)}
	if job.Failure != "" {
		lines = append(lines, job.Failure)
	}
	return lines
}

func (h *handlers) schedulePreviewMutationReport(_ cliapp.OperationContext, res *v.SchedulePreviewJobResponse) cliapp.MutationReport {
	report := cliapp.MutationReport{Result: schedulePreviewJobSummary(res.Job)}
	if job := res.Job; job != nil && (job.State == "queued" || job.State == "running" || job.State == "ready") {
		report.NextCommand = []string{fmt.Sprintf("`calendar schedule-preview-job --job-id %s`", job.Id)}
	}
	return report
}

func (h *handlers) schedulePreviewJobReport(c cliapp.OperationContext, res *v.SchedulePreviewJobResponse) cliapp.ListReport {
	summary := schedulePreviewJobSummary(res.Job)
	if proposal := res.GetJob().GetProposal(); proposal != nil {
		report := h.previewScheduleReport(c, &v.PreviewScheduleResponse{Proposal: proposal})
		report.Summary = append(summary, report.Summary...)
		report.Summary = append(report.Summary, fmt.Sprintf("Review before applying proposal %s at revision %d.", proposal.Id, proposal.BaseRevision))
		return report
	}
	return cliapp.ListReport{Summary: summary}
}
