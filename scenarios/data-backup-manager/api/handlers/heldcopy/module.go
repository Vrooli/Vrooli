// Package heldcopy serves recovery from a mounted backup. The browser and the
// onboarding relay both present the owner's own proof, checked at this boundary.
package heldcopy

import (
	"context"
	"errors"
	"net/http"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/provenance"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/heldcopy"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/heldcopy/heldcopy_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"data-backup-manager/internal/heldcopy"
	"data-backup-manager/internal/modulecontract"
	"data-backup-manager/internal/workgate"
)

func Module(svc *heldcopy.RecoveryService, auth authn.Config) modulecontract.Module {
	path, h := rpc.NewHeldCopyServiceHandler(handler{svc}, connect.WithReadMaxBytes(1<<20))
	return modulecontract.Module{Name: "heldcopy", Endpoints: Endpoints, Mount: func(r *mux.Router) {
		connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: authn.Middleware(auth)(onlyOwner(h))})
	}}
}

func onlyOwner(next http.Handler) http.Handler {
	write := connect.NewErrorWriter()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		claim := provenance.FromContext(r.Context())
		p, err := authn.RequireIndependentHuman(r.Context())
		switch {
		case len(r.Header.Values("Origin")) != 0 && !apihttp.MatchesWebSocketOrigin(r):
			err = connect.NewError(connect.CodePermissionDenied, errors.New("Open the backup on its own page."))
		case len(r.Header.Values("X-Agent-Identity-Token")) != 0 || len(r.Header.Values("X-Agent-Operation-Token")) != 0 ||
			claim.IsAgent() || claim.VerificationStatus == provenance.VerificationInvalid || claim.VerificationStatus == provenance.VerificationUnavailable:
			err = connect.NewError(connect.CodePermissionDenied, errors.New("The person who owns this computer must confirm recovery."))
		case err != nil:
			err = connect.NewError(connect.CodeUnauthenticated, errors.New("Sign in as the owner of this computer to recover files."))
		case !authn.ProvenOwner(p, "data-backup-manager:write"):
			err = connect.NewError(connect.CodePermissionDenied, errors.New("Only the owner of this computer can recover files."))
		default:
			next.ServeHTTP(w, r)
			return
		}
		_ = write.Write(w, r, err)
	})
}

type handler struct{ s *heldcopy.RecoveryService }

func wireError(err error) error {
	var bad heldcopy.ErrNotACopy
	switch {
	case errors.As(err, &bad):
		return connect.NewError(connect.CodeInvalidArgument, errors.New("Choose the full path of a Vrooli backup folder on this computer. Check the drive and its backup description."))
	case errors.Is(err, heldcopy.ErrInvalid):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, heldcopy.ErrNoPassword):
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("This computer cannot open the backup. Restore its key with your recovery sheet, then try again."))
	case errors.Is(err, heldcopy.ErrConflict), errors.Is(err, heldcopy.ErrBusy):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	case errors.Is(err, heldcopy.ErrUnknown):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, heldcopy.ErrChanged):
		return connect.NewError(connect.CodeAborted, err)
	case errors.Is(err, workgate.ErrClosed):
		return connect.NewError(connect.CodeUnavailable, errors.New("Backup maintenance is in progress. Try again when it finishes."))
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, errors.New("The drive took too long to answer. Check recovery progress before retrying."))
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, context.Canceled)
	default:
		// Repository diagnostics may include paths or secrets.
		return connect.NewError(connect.CodeUnavailable, errors.New("Could not read the backup or recovery record. Check the drive and free space in Data Backup Manager."))
	}
}

func backup(b heldcopy.Copy) *v1.Backup {
	return &v1.Backup{Name: b.Name, Computer: b.Computer, Folder: b.Folder, CreatedAt: timestamppb.New(b.MadeAt)}
}

func item(owner string, i heldcopy.Item) *v1.SavedItem {
	return &v1.SavedItem{Owner: owner, Name: i.Name, Kind: i.Kind, SnapshotId: i.SnapshotID, SavedAt: timestamppb.New(i.At), Bytes: i.Bytes}
}

var states = map[heldcopy.State]v1.RecoveryState{
	heldcopy.Waiting:   v1.RecoveryState_RECOVERY_STATE_WAITING,
	heldcopy.Restoring: v1.RecoveryState_RECOVERY_STATE_RESTORING,
	heldcopy.Checking:  v1.RecoveryState_RECOVERY_STATE_CHECKING,
	heldcopy.Recovered: v1.RecoveryState_RECOVERY_STATE_RECOVERED,
	heldcopy.Failed:    v1.RecoveryState_RECOVERY_STATE_FAILED,
}

func status(r heldcopy.Recovery) *v1.Recovery {
	if r.ID == "" {
		return nil
	}
	out := &v1.Recovery{Id: r.ID, Backup: backup(r.Copy), Folder: r.Folder, Finished: r.Finished, Attached: r.Attached}
	for _, p := range r.Items {
		out.Items = append(out.Items, &v1.RecoveryItem{Item: item(p.Owner, p.Item), State: states[p.State], Reason: p.Reason, Folder: p.Folder})
	}
	return out
}

func (h handler) DescribeCopy(ctx context.Context, in *connect.Request[v1.DescribeCopyRequest]) (*connect.Response[v1.DescribeCopyResponse], error) {
	b, err := h.s.Describe(ctx, in.Msg.Folder)
	if err != nil {
		return nil, wireError(err)
	}
	return connect.NewResponse(&v1.DescribeCopyResponse{Backup: backup(b)}), nil
}

func (h handler) ListCopy(ctx context.Context, in *connect.Request[v1.ListCopyRequest]) (*connect.Response[v1.ListCopyResponse], error) {
	p, err := h.s.Plan(ctx, in.Msg.Folder)
	if err != nil {
		return nil, wireError(err)
	}
	out := &v1.ListCopyResponse{Backup: backup(p.Copy), PlanDigest: p.Digest, NeedsAttachment: p.NeedsAttachment, Unread: int64(p.Unread), OutputRoot: p.OutputRoot}
	for _, o := range p.Owners {
		for _, i := range o.Items {
			out.Items = append(out.Items, item(o.Name, i))
		}
	}
	return connect.NewResponse(out), nil
}

func (h handler) StartRecovery(ctx context.Context, in *connect.Request[v1.StartRecoveryRequest]) (*connect.Response[v1.StartRecoveryResponse], error) {
	r, err := h.s.Start(ctx, heldcopy.Selection{Folder: in.Msg.Folder, Digest: in.Msg.PlanDigest, IDs: in.Msg.SnapshotIds, Key: in.Msg.IdempotencyKey})
	if err != nil {
		return nil, wireError(err)
	}
	return connect.NewResponse(&v1.StartRecoveryResponse{Recovery: status(r)}), nil
}

func (h handler) GetRecovery(_ context.Context, in *connect.Request[v1.GetRecoveryRequest]) (*connect.Response[v1.GetRecoveryResponse], error) {
	r, err := h.s.Get(in.Msg.Id)
	if err != nil {
		return nil, wireError(err)
	}
	return connect.NewResponse(&v1.GetRecoveryResponse{Recovery: status(r)}), nil
}
