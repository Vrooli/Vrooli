// Package firstjob serves ready-made first jobs and their repeats.
package firstjob

import (
	"context"
	"errors"
	"net/http"

	"connectrpc.com/connect"
	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/operatorstate"
	firstjobv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/firstjob"
	firstjobconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/firstjob/firstjobv1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/authz"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/firstjob"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/module"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Module mounts FirstJobService.
func Module(service *firstjob.Service, targetInterceptors ...connect.Interceptor) module.Module {
	interceptors := append([]connect.Interceptor{authz.MutationInterceptor()}, targetInterceptors...)
	path, handler := firstjobconnect.NewFirstJobServiceHandler(&connectHandler{service: service}, connect.WithInterceptors(interceptors...))
	return module.Connect("firstjob", path, handler, Endpoints)
}

func endpoint(id, procedure, summary, description string, errs ...module.ErrorDesc) module.EndpointDescriptor {
	return module.EndpointDescriptor{ID: id, Path: procedure, Method: http.MethodPost, Summary: summary, Description: description, Category: "firstjob", Errors: errs}
}

var (
	noRun     = module.ErrorDesc{Status: 404, Code: "not_found", Description: "No job, run or repeat has this id"}
	notNow    = module.ErrorDesc{Status: 400, Code: "failed_precondition", Description: "Something is missing, or the run is in another state. The message says what"}
	newReview = module.ErrorDesc{Status: 409, Code: "aborted", Description: "The decision cannot be applied to this review. Review the current changes or run the job again."}
)

// Endpoints describes every route of this module.
var Endpoints = []module.EndpointDescriptor{
	endpoint("firstjob_form", firstjobconnect.FirstJobServiceGetJobFormProcedure, "Read an app's first job", "The paragraph to agree to, filled in for this computer, and what stands in the way. Empty for an app without a job."),
	endpoint("firstjob_start", firstjobconnect.FirstJobServiceStartJobProcedure, "Start a first job", "Works on a copy. The project is not touched until it is kept.", noRun, notNow),
	endpoint("firstjob_get", firstjobconnect.FirstJobServiceGetJobRunProcedure, "Follow a first job", "The work in plain words, the changed files, and the project's own tests before and after.", noRun),
	endpoint("firstjob_decide", firstjobconnect.FirstJobServiceDecideJobProcedure, "Keep, throw away or undo", "Keep and discard require the exact reviewed changes. Undo is refused when the saved files changed.", noRun, notNow, newReview),
	endpoint("firstjob_stop", firstjobconnect.FirstJobServiceStopJobProcedure, "Stop a first job", "Ends the work and throws the copy away.", noRun, notNow),
	endpoint("firstjob_list_repeats", firstjobconnect.FirstJobServiceListRepeatsProcedure, "List repeats", "First jobs on the shared clock, with their next time and last result."),
	endpoint("firstjob_save_repeat", firstjobconnect.FirstJobServiceSaveRepeatProcedure, "Do it again by itself", "Puts a first job on the shared clock, or changes one that is there.", noRun, notNow),
	endpoint("firstjob_remove_repeat", firstjobconnect.FirstJobServiceRemoveRepeatProcedure, "Stop repeating", "Takes a first job off the shared clock.", noRun),
}

type connectHandler struct{ service *firstjob.Service }

func answer[T any](message *T, err error) (*connect.Response[T], error) {
	if err != nil {
		return nil, wireError(err)
	}
	return connect.NewResponse(message), nil
}

func (h *connectHandler) GetJobForm(ctx context.Context, request *connect.Request[firstjobv1.GetJobFormRequest]) (*connect.Response[firstjobv1.GetJobFormResponse], error) {
	return answer(h.service.Form(ctx, request.Msg.GetAppId()))
}

func (h *connectHandler) StartJob(ctx context.Context, request *connect.Request[firstjobv1.StartJobRequest]) (*connect.Response[firstjobv1.StartJobResponse], error) {
	run, err := h.service.Start(ctx, request.Msg.GetJobId(), request.Msg.GetChoices(), request.Msg.GetIdempotencyKey())
	return answer(&firstjobv1.StartJobResponse{RunId: run.ID}, err)
}

func (h *connectHandler) GetJobRun(ctx context.Context, request *connect.Request[firstjobv1.GetJobRunRequest]) (*connect.Response[firstjobv1.GetJobRunResponse], error) {
	run, err := h.service.Get(ctx, request.Msg.GetRunId())
	return answer(h.wire(ctx, run), err)
}

func (h *connectHandler) DecideJob(ctx context.Context, request *connect.Request[firstjobv1.DecideJobRequest]) (*connect.Response[firstjobv1.DecideJobResponse], error) {
	decide := map[firstjobv1.Decision]func(context.Context, string) (firstjob.Run, error){
		firstjobv1.Decision_DECISION_KEEP: h.service.Keep, firstjobv1.Decision_DECISION_DISCARD: h.service.Discard, firstjobv1.Decision_DECISION_UNDO: h.service.Undo,
	}[request.Msg.GetDecision()]
	if decide == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("say whether to keep it, throw it away or undo it"))
	}
	run, err := decide(ctx, request.Msg.GetRunId())
	return answer(&firstjobv1.DecideJobResponse{Run: h.wire(ctx, run)}, err)
}

func (h *connectHandler) StopJob(ctx context.Context, request *connect.Request[firstjobv1.StopJobRequest]) (*connect.Response[firstjobv1.StopJobResponse], error) {
	run, err := h.service.Stop(ctx, request.Msg.GetRunId())
	return answer(&firstjobv1.StopJobResponse{Run: h.wire(ctx, run)}, err)
}

func (h *connectHandler) ListRepeats(ctx context.Context, request *connect.Request[firstjobv1.ListRepeatsRequest]) (*connect.Response[firstjobv1.ListRepeatsResponse], error) {
	repeats, err := h.service.Repeats(ctx, request.Msg.GetAppId())
	list := &firstjobv1.ListRepeatsResponse{}
	for _, repeat := range repeats {
		list.Repeats = append(list.Repeats, wireRepeat(repeat))
	}
	return answer(list, err)
}

func (h *connectHandler) SaveRepeat(ctx context.Context, request *connect.Request[firstjobv1.SaveRepeatRequest]) (*connect.Response[firstjobv1.SaveRepeatResponse], error) {
	asked := request.Msg
	repeat, err := h.service.SaveRepeat(ctx, asked.GetId(), asked.GetJobId(), asked.GetChoices(), operatorstate.ClockTimes{At: asked.GetAt(), Days: asked.GetDays()}, asked.GetOn())
	return answer(&firstjobv1.SaveRepeatResponse{Repeat: wireRepeat(repeat)}, err)
}

func (h *connectHandler) RemoveRepeat(ctx context.Context, request *connect.Request[firstjobv1.RemoveRepeatRequest]) (*connect.Response[firstjobv1.RemoveRepeatResponse], error) {
	return answer(&firstjobv1.RemoveRepeatResponse{}, h.service.RemoveRepeat(ctx, request.Msg.GetId()))
}

var states = map[firstjob.State]firstjobv1.JobState{
	firstjob.Working: firstjobv1.JobState_JOB_STATE_WORKING, firstjob.Ready: firstjobv1.JobState_JOB_STATE_READY, firstjob.Kept: firstjobv1.JobState_JOB_STATE_KEPT,
	firstjob.Discarded: firstjobv1.JobState_JOB_STATE_DISCARDED, firstjob.Undone: firstjobv1.JobState_JOB_STATE_UNDONE,
	firstjob.Failed: firstjobv1.JobState_JOB_STATE_FAILED, firstjob.Stopped: firstjobv1.JobState_JOB_STATE_STOPPED,
}

func (h *connectHandler) wire(ctx context.Context, run firstjob.Run) *firstjobv1.GetJobRunResponse {
	wired := &firstjobv1.GetJobRunResponse{
		RunId: run.ID, State: states[run.State], Summary: run.Summary, Before: wireChecks(run.Before), After: wireChecks(run.After),
		CanUndo: h.service.CanUndo(ctx, run), Error: run.Error, NextAction: run.Next,
	}
	if run.State == firstjob.Ready && len(run.Files) > 0 {
		wired.CanKeep = run.PatchSHA256 != ""
		if !wired.CanKeep {
			wired.NextAction = "This older review cannot confirm the exact changes. Review the job in the app that runs your coding agent or start again."
		}
	}
	if !run.StartedAt.IsZero() {
		wired.StartedAt = timestamppb.New(run.StartedAt)
	}
	if !run.FinishedAt.IsZero() {
		wired.FinishedAt = timestamppb.New(run.FinishedAt)
	}
	for _, line := range run.Lines {
		wired.Work = append(wired.Work, &firstjobv1.WorkLine{Text: line.Text, At: timestamppb.New(line.At)})
	}
	for _, file := range run.Files {
		wired.Files = append(wired.Files, &firstjobv1.FileChange{Path: file.Path, LinesAdded: int32(file.Added), LinesRemoved: int32(file.Removed), Diff: file.Diff})
	}
	return wired
}

func wireChecks(checks *firstjob.Checks) *firstjobv1.Checks {
	if checks == nil || !checks.Counted {
		return nil
	}
	return &firstjobv1.Checks{Passed: int32(checks.Passed), Failed: int32(checks.Failed)}
}

func wireRepeat(repeat firstjob.Repeat) *firstjobv1.Repeat {
	wired := &firstjobv1.Repeat{Id: repeat.ID, AppId: repeat.App, Title: repeat.Title, At: repeat.Schedule.At, Days: repeat.Schedule.Days, On: repeat.On, LastResult: repeat.LastResult, LastWorked: repeat.LastWorked}
	if !repeat.NextAt.IsZero() {
		wired.NextAt = timestamppb.New(repeat.NextAt)
	}
	if !repeat.LastAt.IsZero() {
		wired.LastAt = timestamppb.New(repeat.LastAt)
	}
	return wired
}

// wireError gives an error its code. The words stay: they are for a person.
func wireError(err error) error {
	var blocked *firstjob.Blocked
	var changed *firstjob.ChangedSince
	code := connect.CodeInternal
	switch {
	case errors.Is(err, context.Canceled):
		code = connect.CodeCanceled
	case errors.Is(err, context.DeadlineExceeded):
		code = connect.CodeDeadlineExceeded
	case errors.Is(err, firstjob.ErrNoJob), errors.Is(err, firstjob.ErrNoRun), errors.Is(err, firstjob.ErrNoRepeat), errors.Is(err, controlplane.ErrNotFound):
		code = connect.CodeNotFound
	case errors.Is(err, firstjob.ErrChoice), errors.Is(err, firstjob.ErrProject):
		code = connect.CodeInvalidArgument
	case errors.Is(err, firstjob.ErrReviewChanged), errors.Is(err, firstjob.ErrReviewUnavailable):
		code = connect.CodeAborted
	case errors.Is(err, firstjob.ErrState), errors.As(err, &blocked), errors.As(err, &changed):
		code = connect.CodeFailedPrecondition
	}
	return connect.NewError(code, err)
}
