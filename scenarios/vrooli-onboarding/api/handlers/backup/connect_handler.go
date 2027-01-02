package backup

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	backupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/backup"
	backupconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/backup/backup_v1connect"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/workbackup"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type connectHandler struct {
	backupconnect.UnimplementedWorkBackupServiceHandler
	service  *workbackup.Service
	computer func() *libraryv1.Computer
}

func NewConnectHandler(service *workbackup.Service) backupconnect.WorkBackupServiceHandler {
	var computer func() *libraryv1.Computer
	if service != nil {
		computer = service.Computer
	}
	return &connectHandler{service: service, computer: computer}
}

func (h *connectHandler) localOnly(target string) error {
	if target != "" && target != "local" {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("saving your app data happens on the computer itself"))
	}
	return nil
}

func (h *connectHandler) GetWorkBackup(ctx context.Context, req *connect.Request[backupv1.GetWorkBackupRequest]) (*connect.Response[backupv1.GetWorkBackupResponse], error) {
	if err := h.localOnly(req.Msg.GetTarget()); err != nil {
		return nil, err
	}
	if h.service == nil {
		return connect.NewResponse(&backupv1.GetWorkBackupResponse{Computer: h.computerNow(), Trouble: "The backup service is not available."}), nil
	}
	read := h.service.Get(ctx)
	answer := &backupv1.GetWorkBackupResponse{
		Computer: h.computerNow(), Available: read.Available, HasWork: read.HasWork,
		Trouble: read.Trouble, ManageHref: read.ManageHref, RestoreHref: read.RestoreHref,
	}
	if !read.LastCopyAt.IsZero() {
		answer.LastCopyAt = timestamppb.New(read.LastCopyAt)
	}
	for _, one := range read.Destinations {
		answer.Destinations = append(answer.Destinations, &backupv1.WorkDestination{Id: one.ID, Name: one.Name})
	}
	return connect.NewResponse(answer), nil
}

func (h *connectHandler) PlanWorkBackup(ctx context.Context, req *connect.Request[backupv1.PlanWorkBackupRequest]) (*connect.Response[backupv1.PlanWorkBackupResponse], error) {
	if err := h.localOnly(req.Msg.GetTarget()); err != nil {
		return nil, err
	}
	if h.service == nil {
		return nil, connect.NewError(connect.CodeUnavailable, workbackup.ErrUnavailable)
	}
	preview, err := h.service.Plan(ctx, req.Msg.GetDestinationId())
	if err != nil {
		return nil, asConnect(err)
	}
	return connect.NewResponse(&backupv1.PlanWorkBackupResponse{
		Computer: h.computerNow(), PlanDigest: preview.Digest, DestinationId: preview.DestinationID,
		DestinationName: preview.Destination, TargetLabel: workbackup.TargetLabel, Sentence: preview.Sentence,
		Blocked: preview.Blocked, Reason: preview.Reason, PlanId: preview.PlanID,
		CreatesPlan: preview.CreatesPlan, Warnings: preview.Warnings,
	}), nil
}

func (h *connectHandler) StartWorkBackup(ctx context.Context, req *connect.Request[backupv1.StartWorkBackupRequest]) (*connect.Response[backupv1.StartWorkBackupResponse], error) {
	if err := h.localOnly(req.Msg.GetTarget()); err != nil {
		return nil, err
	}
	if h.service == nil {
		return nil, connect.NewError(connect.CodeUnavailable, workbackup.ErrUnavailable)
	}
	runID, reused, err := h.service.Start(ctx, req.Msg.GetDestinationId(), req.Msg.GetPlanDigest(), req.Msg.GetIdempotencyKey())
	if err != nil {
		return nil, asConnect(err)
	}
	return connect.NewResponse(&backupv1.StartWorkBackupResponse{Computer: h.computerNow(), RunId: runID, Reused: reused}), nil
}

func (h *connectHandler) GetWorkBackupRun(ctx context.Context, req *connect.Request[backupv1.GetWorkBackupRunRequest]) (*connect.Response[backupv1.GetWorkBackupRunResponse], error) {
	if err := h.localOnly(req.Msg.GetTarget()); err != nil {
		return nil, err
	}
	if h.service == nil {
		return nil, connect.NewError(connect.CodeUnavailable, workbackup.ErrUnavailable)
	}
	run, err := h.service.Run(ctx, req.Msg.GetRunId())
	if err != nil {
		return nil, asConnect(err)
	}
	answer := &backupv1.GetWorkBackupRunResponse{
		Computer: h.computerNow(), RunId: run.ID, PlanId: run.PlanID, Status: run.Status,
		Finished: run.Finished, Succeeded: run.Succeeded, Message: messageOf(run),
	}
	targetID := h.service.TargetID(ctx)
	for _, one := range run.Outcomes {
		label := workbackup.TargetLabel
		if targetID != "" && one.TargetID != "" && one.TargetID != targetID {
			label = "Another saved item"
		}
		reason := one.Error
		if reason == "" {
			reason = one.Warning
		}
		answer.Outcomes = append(answer.Outcomes, &backupv1.WorkBackupOutcome{
			Label: label, Status: one.Status, Reason: reason, Bytes: one.Bytes,
		})
	}
	return connect.NewResponse(answer), nil
}

func (h *connectHandler) GetWorkBackupCheck(ctx context.Context, req *connect.Request[backupv1.GetWorkBackupCheckRequest]) (*connect.Response[backupv1.GetWorkBackupCheckResponse], error) {
	if err := h.localOnly(req.Msg.GetTarget()); err != nil {
		return nil, err
	}
	if h.service == nil {
		return connect.NewResponse(&backupv1.GetWorkBackupCheckResponse{
			Computer: h.computerNow(), Status: "unavailable", Message: "The backup service is not available.",
		}), nil
	}
	check := h.service.Check(ctx, req.Msg.GetDestinationId())
	answer := &backupv1.GetWorkBackupCheckResponse{
		Computer: h.computerNow(), Available: check.Available, Saved: check.Saved,
		DestinationId: check.DestinationID, DestinationName: check.DestinationName,
		VerifiedSnapshotId: check.VerifiedSnapshotID, LatestSnapshotId: check.LatestSnapshotID,
		Current: check.Current, Status: check.Status, Message: check.Message,
		NextAction: check.NextAction, CheckId: check.CheckID, CanCheck: check.CanCheck, Reason: check.Reason,
	}
	if !check.SavedAt.IsZero() {
		answer.SavedAt = timestamppb.New(check.SavedAt)
	}
	if !check.VerifiedAt.IsZero() {
		answer.VerifiedAt = timestamppb.New(check.VerifiedAt)
	}
	return connect.NewResponse(answer), nil
}

func (h *connectHandler) StartWorkBackupCheck(ctx context.Context, req *connect.Request[backupv1.StartWorkBackupCheckRequest]) (*connect.Response[backupv1.StartWorkBackupCheckResponse], error) {
	if err := h.localOnly(req.Msg.GetTarget()); err != nil {
		return nil, err
	}
	if h.service == nil {
		return nil, connect.NewError(connect.CodeUnavailable, workbackup.ErrUnavailable)
	}
	checkID, reused, err := h.service.StartCheck(ctx, req.Msg.GetDestinationId(), req.Msg.GetPlanDigest(), req.Msg.GetIdempotencyKey())
	if err != nil {
		return nil, asConnect(err)
	}
	return connect.NewResponse(&backupv1.StartWorkBackupCheckResponse{
		Computer: h.computerNow(), CheckId: checkID, Reused: reused,
	}), nil
}

func messageOf(run workbackup.Run) string {
	switch {
	case run.Status == "complete" && run.Succeeded:
		return "Your app data is saved."
	case run.Finished && run.Succeeded:
		return "Your app data is saved."
	case run.Status == "partial":
		return "Some of your app data could not be saved. The rest is saved."
	case run.Status == "failed":
		return "Your app data could not be saved."
	case run.Error != "":
		return run.Error
	default:
		return "Saving your app data."
	}
}

func (h *connectHandler) computerNow() *libraryv1.Computer {
	if h.computer == nil {
		return nil
	}
	return h.computer()
}

func asConnect(err error) error {
	var already *connect.Error
	if errors.As(err, &already) {
		return err
	}
	switch {
	case errors.Is(err, workbackup.ErrRunNotFound):
		return connect.NewError(connect.CodeNotFound, workbackup.ErrRunNotFound)
	case errors.Is(err, workbackup.ErrUnavailable):
		return connect.NewError(connect.CodeUnavailable, workbackup.ErrUnavailable)
	case errors.Is(err, workbackup.ErrBlocked), errors.Is(err, workbackup.ErrPreviewChanged),
		errors.Is(err, workbackup.ErrNotSaved), errors.Is(err, workbackup.ErrUnsupported),
		errors.Is(err, workbackup.ErrCheckActive), errors.Is(err, workbackup.ErrStale):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	default:
		return connect.NewError(connect.CodeInternal, err)
	}
}
