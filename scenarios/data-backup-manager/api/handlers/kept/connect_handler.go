package kept

import (
	"context"
	"log"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	keptv1 "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/kept"

	internalkept "data-backup-manager/internal/kept"
)

type connectHandler struct {
	svc    *internalkept.Service
	logger *log.Logger
}

func NewConnectHandler(svc *internalkept.Service, logger *log.Logger) *connectHandler {
	if logger == nil {
		logger = log.Default()
	}
	return &connectHandler{svc: svc, logger: logger}
}

func (h *connectHandler) CheckKeptRoom(ctx context.Context, req *connect.Request[keptv1.CheckKeptRoomRequest]) (*connect.Response[keptv1.CheckKeptRoomResponse], error) {
	room, err := h.svc.CheckRoom(ctx, req.Msg.Bytes)
	if err != nil {
		return nil, h.translate("CheckKeptRoom", err)
	}
	return connect.NewResponse(&keptv1.CheckKeptRoomResponse{
		Usable: room.Usable, Reason: string(room.Reason), DestinationId: room.DestinationID,
		DestinationName: room.DestinationName, NeedsBytes: room.Needs, HasBytes: room.Has,
	}), nil
}

func (h *connectHandler) KeepFolder(ctx context.Context, req *connect.Request[keptv1.KeepFolderRequest]) (*connect.Response[keptv1.KeptCopyResponse], error) {
	c, err := h.svc.Keep(ctx, req.Msg.IdempotencyKey, req.Msg.Folder, req.Msg.Name, int(req.Msg.Days))
	return h.copy("KeepFolder", c, err)
}

func (h *connectHandler) GetKeptCopy(ctx context.Context, req *connect.Request[keptv1.KeptCopyRequest]) (*connect.Response[keptv1.KeptCopyResponse], error) {
	c, err := h.svc.Get(ctx, req.Msg.Id)
	return h.copy("GetKeptCopy", c, err)
}

func (h *connectHandler) LetGoKeptCopy(ctx context.Context, req *connect.Request[keptv1.KeptCopyRequest]) (*connect.Response[keptv1.KeptCopyResponse], error) {
	c, err := h.svc.LetGo(ctx, req.Msg.Id)
	return h.copy("LetGoKeptCopy", c, err)
}

func (h *connectHandler) ListKeptCopies(ctx context.Context, req *connect.Request[keptv1.ListKeptCopiesRequest]) (*connect.Response[keptv1.ListKeptCopiesResponse], error) {
	list, err := h.svc.List(ctx, req.Msg.All)
	if err != nil {
		return nil, h.translate("ListKeptCopies", err)
	}
	out := &keptv1.ListKeptCopiesResponse{}
	for _, c := range list {
		out.Copies = append(out.Copies, copyToProto(c))
	}
	return connect.NewResponse(out), nil
}

func (h *connectHandler) RestoreKeptCopy(ctx context.Context, req *connect.Request[keptv1.RestoreKeptCopyRequest]) (*connect.Response[keptv1.KeptRestoreResponse], error) {
	r, err := h.svc.Restore(ctx, req.Msg.IdempotencyKey, req.Msg.Id, req.Msg.To)
	return h.restore("RestoreKeptCopy", r, err)
}

func (h *connectHandler) GetKeptRestore(ctx context.Context, req *connect.Request[keptv1.KeptRestoreRequest]) (*connect.Response[keptv1.KeptRestoreResponse], error) {
	r, err := h.svc.GetRestore(ctx, req.Msg.Id)
	return h.restore("GetKeptRestore", r, err)
}

func (h *connectHandler) copy(call string, c internalkept.Copy, err error) (*connect.Response[keptv1.KeptCopyResponse], error) {
	if err != nil {
		return nil, h.translate(call, err)
	}
	return connect.NewResponse(&keptv1.KeptCopyResponse{Copy: copyToProto(c)}), nil
}

func (h *connectHandler) restore(call string, r internalkept.Restore, err error) (*connect.Response[keptv1.KeptRestoreResponse], error) {
	if err != nil {
		return nil, h.translate(call, err)
	}
	return connect.NewResponse(&keptv1.KeptRestoreResponse{Restore: &keptv1.KeptRestore{
		Id: r.ID, CopyId: r.CopyID, To: r.To, State: restoreStates[r.State], Reason: string(r.Reason), ReasonDetail: r.Detail,
		CreatedAt: when(r.CreatedAt), FinishedAt: when(r.FinishedAt),
	}}), nil
}

var states = map[internalkept.State]keptv1.KeptState{
	internalkept.Copying:  keptv1.KeptState_KEPT_STATE_COPYING,
	internalkept.Checking: keptv1.KeptState_KEPT_STATE_CHECKING,
	internalkept.Kept:     keptv1.KeptState_KEPT_STATE_KEPT,
	internalkept.Failed:   keptv1.KeptState_KEPT_STATE_FAILED,
	internalkept.Ending:   keptv1.KeptState_KEPT_STATE_ENDING,
	internalkept.Gone:     keptv1.KeptState_KEPT_STATE_GONE,
}

var restoreStates = map[internalkept.RestoreState]keptv1.KeptRestoreState{
	internalkept.Working:       keptv1.KeptRestoreState_KEPT_RESTORE_STATE_WORKING,
	internalkept.Restored:      keptv1.KeptRestoreState_KEPT_RESTORE_STATE_RESTORED,
	internalkept.RestoreFailed: keptv1.KeptRestoreState_KEPT_RESTORE_STATE_FAILED,
}

func copyToProto(c internalkept.Copy) *keptv1.KeptCopy {
	out := &keptv1.KeptCopy{
		Id: c.ID, Name: c.Name, State: states[c.State], Reason: string(c.Reason), ReasonDetail: c.Detail,
		Files: c.Description.Files, Bytes: c.Description.Bytes, LeftOutCount: c.LeftOut,
		DestinationId: c.DestinationID, DestinationName: c.DestinationName,
		CreatedAt: when(c.CreatedAt), VerifiedAt: when(c.VerifiedAt), KeepUntil: when(c.KeepUntil),
	}
	if c.Description.ManifestSHA256 != "" {
		out.Digest = c.Description.Contents
	}
	return out
}

func when(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}

func (h *connectHandler) translate(call string, err error) error {
	mapped := internalkept.ToConnectError(err)
	if connect.CodeOf(mapped) == connect.CodeInternal {
		h.logger.Printf("kept %s: %v", call, err)
	}
	return mapped
}
