// Package accounts exposes account reads only after a request authority has
// been resolved by a trusted ingress adapter.
package accounts

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/accounts"
	accountsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/accounts/accounts_v1connect"
	domain "vrooli-mail/internal/accounts"
	"vrooli-mail/internal/gmail"
	"vrooli-mail/internal/mailbox"
	"vrooli-mail/internal/settings"
)

// AuthorityResolver authenticates the caller and supplies an account-specific
// authorization policy. It must not trust account IDs from request headers.
type AuthorityResolver interface {
	Resolve(context.Context, http.Header) (domain.ReadAuthorizer, error)
}

type Handler struct {
	repo             domain.Repository
	authority        AuthorityResolver
	registrar        *domain.Registrar
	sync             *mailbox.Service
	sendGrants       *domain.SendGrantManager
	draftGrants      *domain.DraftGrantManager
	backgroundGrants *domain.BackgroundGrantManager
	settings         settings.Service
}

func (h *Handler) WithSettings(service settings.Service) *Handler { h.settings = service; return h }

func settingsResponse(p settings.Policy) *accountsv1.AccessSettings {
	return &accountsv1.AccessSettings{Revision: p.Revision, AllowOwnerAgentsRead: p.AllowOwnerAgentsRead, AllowOwnerAgentsDraft: p.AllowOwnerAgentsDraft, AllowOwnerAgentsReadCodes: p.AllowOwnerAgentsReadCodes, ReadExpiresAtUnix: p.ReadExpiresAtUnix, DraftExpiresAtUnix: p.DraftExpiresAtUnix, ReadCodesExpiresAtUnix: p.ReadCodesExpiresAtUnix}
}
func (h *Handler) GetAccessSettings(ctx context.Context, _ *connect.Request[accountsv1.GetAccessSettingsRequest]) (*connect.Response[accountsv1.AccessSettings], error) {
	p, err := h.settings.Get(ctx)
	if err != nil {
		if errors.Is(err, settings.ErrDenied) {
			return nil, connect.NewError(connect.CodePermissionDenied, err)
		}
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	return connect.NewResponse(settingsResponse(p)), nil
}
func (h *Handler) UpdateAccessSettings(ctx context.Context, req *connect.Request[accountsv1.UpdateAccessSettingsRequest]) (*connect.Response[accountsv1.AccessSettings], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("settings required"))
	}
	desired := settings.Policy{AllowOwnerAgentsRead: req.Msg.GetAllowOwnerAgentsRead(), AllowOwnerAgentsDraft: req.Msg.GetAllowOwnerAgentsDraft(), AllowOwnerAgentsReadCodes: req.Msg.GetAllowOwnerAgentsReadCodes()}
	setReadDeadline := req.Msg.ReadExpiresAtUnix != nil
	setDraftDeadline := req.Msg.DraftExpiresAtUnix != nil
	setReadCodesDeadline := req.Msg.ReadCodesExpiresAtUnix != nil
	if setReadDeadline {
		desired.ReadExpiresAtUnix = *req.Msg.ReadExpiresAtUnix
	}
	if setDraftDeadline {
		desired.DraftExpiresAtUnix = *req.Msg.DraftExpiresAtUnix
	}
	if setReadCodesDeadline {
		desired.ReadCodesExpiresAtUnix = *req.Msg.ReadCodesExpiresAtUnix
	}
	p, err := h.settings.Patch(ctx, desired, req.Msg.GetExpectedRevision(), setReadDeadline, setDraftDeadline, setReadCodesDeadline)
	if err != nil {
		if errors.Is(err, settings.ErrDenied) {
			return nil, connect.NewError(connect.CodePermissionDenied, err)
		}
		if errors.Is(err, settings.ErrConflict) {
			return nil, connect.NewError(connect.CodeAborted, err)
		}
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	return connect.NewResponse(settingsResponse(p)), nil
}

func (h *Handler) WithBackgroundGrants(manager *domain.BackgroundGrantManager) *Handler {
	h.backgroundGrants = manager
	return h
}

func (h *Handler) GrantBackground(ctx context.Context, req *connect.Request[accountsv1.GrantBackgroundRequest]) (*connect.Response[accountsv1.GrantBackgroundResponse], error) {
	if h.backgroundGrants == nil {
		return nil, connect.NewError(connect.CodeUnavailable, domain.ErrBackgroundGrant)
	}
	if err := h.backgroundGrants.Grant(ctx, req.Msg.GetAccountId(), req.Msg.GetGrantId(), req.Msg.GetAllowSync(), req.Msg.GetAllowNotice(), time.Unix(req.Msg.GetExpiresAtUnix(), 0)); err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, domain.ErrBackgroundGrant)
	}
	return connect.NewResponse(&accountsv1.GrantBackgroundResponse{GrantId: req.Msg.GetGrantId()}), nil
}
func (h *Handler) RevokeBackground(ctx context.Context, req *connect.Request[accountsv1.RevokeBackgroundRequest]) (*connect.Response[accountsv1.RevokeBackgroundResponse], error) {
	if h.backgroundGrants == nil {
		return nil, connect.NewError(connect.CodeUnavailable, domain.ErrBackgroundGrant)
	}
	if err := h.backgroundGrants.Revoke(ctx, req.Msg.GetAccountId()); err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, domain.ErrBackgroundGrant)
	}
	return connect.NewResponse(&accountsv1.RevokeBackgroundResponse{}), nil
}

var _ accountsconnect.AccountsServiceHandler = (*Handler)(nil)

func NewHandler(repo domain.Repository, authority AuthorityResolver) *Handler {
	return &Handler{repo: repo, authority: authority}
}

// WithRegistrar installs the separately authorized account mutation boundary.
func (h *Handler) WithRegistrar(registrar *domain.Registrar) *Handler {
	h.registrar = registrar
	return h
}

func (h *Handler) WithDraftGrants(manager *domain.DraftGrantManager) *Handler {
	h.draftGrants = manager
	return h
}

func (h *Handler) WithSendGrants(manager *domain.SendGrantManager) *Handler {
	h.sendGrants = manager
	return h
}

func (h *Handler) WithSync(service *mailbox.Service) *Handler {
	h.sync = service
	return h
}

func (h *Handler) service(ctx context.Context, headers http.Header) (*domain.Service, error) {
	if h.authority == nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("account authority unavailable"))
	}
	policy, err := h.authority.Resolve(ctx, headers)
	if err != nil || policy == nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("account authority unavailable"))
	}
	return domain.NewService(h.repo, policy), nil
}

func toProto(a domain.Account) *accountsv1.Account {
	return &accountsv1.Account{Id: a.ID, Provider: a.Provider, ProviderAccountId: a.ProviderAccountID, BindingId: a.BindingID, DisplayName: a.DisplayName, Address: a.Address}
}

func accountError(err error) error {
	if errors.Is(err, domain.ErrDenied) {
		return connect.NewError(connect.CodePermissionDenied, errors.New("account access denied"))
	}
	return connect.NewError(connect.CodeInternal, errors.New("account read failed"))
}

func (h *Handler) ListAccounts(ctx context.Context, req *connect.Request[accountsv1.ListAccountsRequest]) (*connect.Response[accountsv1.ListAccountsResponse], error) {
	svc, err := h.service(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	items, incomplete, err := svc.List(ctx)
	if err != nil {
		return nil, accountError(err)
	}
	resp := &accountsv1.ListAccountsResponse{Accounts: make([]*accountsv1.Account, 0, len(items)), Incomplete: incomplete}
	for _, item := range items {
		resp.Accounts = append(resp.Accounts, toProto(item))
	}
	return connect.NewResponse(resp), nil
}

func (h *Handler) GetAccount(ctx context.Context, req *connect.Request[accountsv1.GetAccountRequest]) (*connect.Response[accountsv1.GetAccountResponse], error) {
	svc, err := h.service(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.Msg.GetAccountId()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("account id is required"))
	}
	item, err := svc.Get(ctx, req.Msg.GetAccountId())
	if err != nil {
		return nil, accountError(err)
	}
	return connect.NewResponse(&accountsv1.GetAccountResponse{Account: toProto(item)}), nil
}

func (h *Handler) RegisterAccount(ctx context.Context, req *connect.Request[accountsv1.RegisterAccountRequest]) (*connect.Response[accountsv1.RegisterAccountResponse], error) {
	if h.registrar == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("account registration unavailable"))
	}
	account, err := h.registrar.Register(ctx, req.Msg.GetConnectionId(), time.Unix(req.Msg.GetReadGrantExpiresAtUnix(), 0))
	if err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("account registration denied"))
	}
	return connect.NewResponse(&accountsv1.RegisterAccountResponse{Account: toProto(account)}), nil
}

func (h *Handler) RebindAccount(ctx context.Context, req *connect.Request[accountsv1.RebindAccountRequest]) (*connect.Response[accountsv1.RebindAccountResponse], error) {
	if h.registrar == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("account rebind unavailable"))
	}
	account, err := h.registrar.Rebind(ctx, req.Msg.GetAccountId(), req.Msg.GetConnectionId(), req.Msg.GetExpectedBindingId(), time.Unix(req.Msg.GetReadGrantExpiresAtUnix(), 0))
	if err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("account rebind denied"))
	}
	return connect.NewResponse(&accountsv1.RebindAccountResponse{Account: toProto(account)}), nil
}

func (h *Handler) RenewReadGrant(ctx context.Context, req *connect.Request[accountsv1.RenewReadGrantRequest]) (*connect.Response[accountsv1.RenewReadGrantResponse], error) {
	if h.registrar == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("read grant renewal unavailable"))
	}
	if err := h.registrar.RenewReadGrant(ctx, req.Msg.GetAccountId(), time.Unix(req.Msg.GetExpiresAtUnix(), 0)); err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("read grant renewal denied"))
	}
	return connect.NewResponse(&accountsv1.RenewReadGrantResponse{ExpiresAtUnix: req.Msg.GetExpiresAtUnix()}), nil
}

func (h *Handler) ListRecoveryAccounts(ctx context.Context, req *connect.Request[accountsv1.ListRecoveryAccountsRequest]) (*connect.Response[accountsv1.ListRecoveryAccountsResponse], error) {
	if h.registrar == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("account recovery unavailable"))
	}
	limit := int(req.Msg.GetLimit())
	if limit == 0 {
		limit = 50
	}
	items, next, err := h.registrar.ListRecoveryAccounts(ctx, req.Msg.GetAfterAccountId(), limit)
	if err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("account recovery unavailable"))
	}
	response := &accountsv1.ListRecoveryAccountsResponse{NextAccountId: next}
	for _, item := range items {
		response.Accounts = append(response.Accounts, &accountsv1.RecoveryAccount{AccountId: item.AccountID, BindingId: item.BindingID, ConnectionId: item.ConnectionID, Address: item.Address, Provider: item.Provider})
	}
	return connect.NewResponse(response), nil
}

func syncResponse(s mailbox.State) *accountsv1.SyncResponse {
	return &accountsv1.SyncResponse{Phase: s.Phase, CapturedCount: s.CapturedCount, UpdatedUnixMs: s.UpdatedUnixMS, ReconcilingFullScan: s.ReconcileFull}
}
func syncError(err error) error {
	switch {
	case errors.Is(err, mailbox.ErrSyncDenied):
		return connect.NewError(connect.CodePermissionDenied, errors.New("sync access denied"))
	case errors.Is(err, mailbox.ErrInvalid):
		return connect.NewError(connect.CodeInvalidArgument, errors.New("invalid sync request"))
	case errors.Is(err, gmail.ErrHistoryExpired):
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("history expired; a full sync is required"))
	case errors.Is(err, mailbox.ErrConflict):
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("sync state changed or binding unavailable"))
	default:
		return connect.NewError(connect.CodeUnavailable, errors.New("sync unavailable"))
	}
}
func (h *Handler) StartSync(ctx context.Context, req *connect.Request[accountsv1.StartSyncRequest]) (*connect.Response[accountsv1.SyncResponse], error) {
	if h.sync == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("sync unavailable"))
	}
	state, err := h.sync.Start(ctx, req.Msg.GetAccountId(), req.Msg.GetMode())
	if err != nil {
		return nil, syncError(err)
	}
	return connect.NewResponse(syncResponse(state)), nil
}
func (h *Handler) AdvanceSync(ctx context.Context, req *connect.Request[accountsv1.AdvanceSyncRequest]) (*connect.Response[accountsv1.SyncResponse], error) {
	if h.sync == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("sync unavailable"))
	}
	state, err := h.sync.Advance(ctx, req.Msg.GetAccountId())
	if err != nil {
		return nil, syncError(err)
	}
	return connect.NewResponse(syncResponse(state)), nil
}
func (h *Handler) GetSyncStatus(ctx context.Context, req *connect.Request[accountsv1.GetSyncStatusRequest]) (*connect.Response[accountsv1.SyncResponse], error) {
	if h.sync == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("sync unavailable"))
	}
	state, err := h.sync.Status(ctx, req.Msg.GetAccountId())
	if err != nil {
		return nil, syncError(err)
	}
	return connect.NewResponse(syncResponse(state)), nil
}

func (h *Handler) GrantSend(ctx context.Context, req *connect.Request[accountsv1.GrantSendRequest]) (*connect.Response[accountsv1.GrantSendResponse], error) {
	if h.sendGrants == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("send grant unavailable"))
	}
	if err := h.sendGrants.Grant(ctx, req.Msg.GetAccountId(), req.Msg.GetConfirmedAddress(), time.Unix(req.Msg.GetExpiresAtUnix(), 0)); err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("send grant unavailable"))
	}
	return connect.NewResponse(&accountsv1.GrantSendResponse{}), nil
}
func (h *Handler) RevokeSend(ctx context.Context, req *connect.Request[accountsv1.RevokeSendRequest]) (*connect.Response[accountsv1.RevokeSendResponse], error) {
	if h.sendGrants == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("send grant unavailable"))
	}
	if err := h.sendGrants.Revoke(ctx, req.Msg.GetAccountId()); err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("send grant unavailable"))
	}
	return connect.NewResponse(&accountsv1.RevokeSendResponse{}), nil
}

func (h *Handler) GrantDraft(ctx context.Context, req *connect.Request[accountsv1.GrantDraftRequest]) (*connect.Response[accountsv1.GrantDraftResponse], error) {
	if h.draftGrants == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("draft grant unavailable"))
	}
	if err := h.draftGrants.Grant(ctx, req.Msg.GetAccountId(), time.Unix(req.Msg.GetExpiresAtUnix(), 0)); err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("draft grant unavailable"))
	}
	return connect.NewResponse(&accountsv1.GrantDraftResponse{}), nil
}
func (h *Handler) RevokeDraft(ctx context.Context, req *connect.Request[accountsv1.RevokeDraftRequest]) (*connect.Response[accountsv1.RevokeDraftResponse], error) {
	if h.draftGrants == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("draft grant unavailable"))
	}
	if err := h.draftGrants.Revoke(ctx, req.Msg.GetAccountId()); err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("draft grant unavailable"))
	}
	return connect.NewResponse(&accountsv1.RevokeDraftResponse{}), nil
}
