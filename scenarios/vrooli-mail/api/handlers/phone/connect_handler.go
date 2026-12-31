package phone

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"

	"connectrpc.com/connect"
	phonev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/phone"
	phoneconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/phone/phone_v1connect"
	"vrooli-mail/internal/channels"
	internalphone "vrooli-mail/internal/phone"
)

// Handler implements the Connect-RPC PhoneService on top of the phone channel.
type Handler struct {
	Accounts   internalphone.Repository
	Messages   internalphone.MessageStore
	Codes      internalphone.PhoneCodeService
	Sync       internalphone.SyncService
	Authorizer Authorizer
	Setup      func(context.Context, string, string) (internalphone.SetupStatus, error)
}

var _ phoneconnect.PhoneServiceHandler = Handler{}

func (h Handler) ListPhoneAccounts(ctx context.Context, _ *connect.Request[phonev1.ListPhoneAccountsRequest]) (*connect.Response[phonev1.ListPhoneAccountsResponse], error) {
	if _, err := h.Authorizer.AuthorizeRead(ctx); err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("phone accounts unavailable"))
	}
	all, err := h.Accounts.List(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("phone accounts unavailable"))
	}
	out := &phonev1.ListPhoneAccountsResponse{}
	for _, a := range all {
		out.Accounts = append(out.Accounts, toProtoAccount(a))
	}
	return connect.NewResponse(out), nil
}

func (h Handler) RegisterPhoneAccount(ctx context.Context, req *connect.Request[phonev1.RegisterPhoneAccountRequest]) (*connect.Response[phonev1.RegisterPhoneAccountResponse], error) {
	if _, err := h.Authorizer.AuthorizeRegister(ctx); err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("phone account registration unavailable"))
	}
	msg := req.Msg
	provider := strings.TrimSpace(msg.GetProvider())
	address := strings.TrimSpace(msg.GetAddress())
	binding := strings.TrimSpace(msg.GetBindingId())
	if provider == "" || address == "" || binding == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("provider, address, and binding are required"))
	}
	account := internalphone.Account{
		ID:                phoneAccountID(provider, address),
		Provider:          provider,
		ProviderAccountID: address,
		BindingID:         binding,
		DisplayName:       strings.TrimSpace(msg.GetDisplayName()),
		Address:           address,
		Platform:          internalphone.NormalizePlatform(msg.GetPlatform()),
	}
	if err := h.Accounts.Create(ctx, account); err != nil {
		return nil, connect.NewError(connect.CodeAlreadyExists, errors.New("phone account already registered"))
	}
	return connect.NewResponse(&phonev1.RegisterPhoneAccountResponse{Account: toProtoAccount(account)}), nil
}

func (h Handler) ListPhoneMessages(ctx context.Context, req *connect.Request[phonev1.ListPhoneMessagesRequest]) (*connect.Response[phonev1.ListPhoneMessagesResponse], error) {
	if _, err := h.Authorizer.AuthorizeRead(ctx); err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("phone messages unavailable"))
	}
	account := strings.TrimSpace(req.Msg.GetAccountId())
	if account == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("account_id is required"))
	}
	limit := int(req.Msg.GetLimit())
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	items, err := h.Messages.Recent(ctx, account, 0, limit)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("phone messages unavailable"))
	}
	out := &phonev1.ListPhoneMessagesResponse{}
	for _, m := range items {
		out.Messages = append(out.Messages, toProtoMessage(m))
	}
	return connect.NewResponse(out), nil
}

func (h Handler) WaitForPhoneCode(ctx context.Context, req *connect.Request[phonev1.WaitForPhoneCodeRequest]) (*connect.Response[phonev1.WaitForPhoneCodeResponse], error) {
	msg := req.Msg
	result, err := h.Codes.Wait(ctx, msg.GetAccountId(), msg.GetSenderQuery(), msg.GetPurpose(), msg.GetSinceUnix(), int(msg.GetTimeoutSeconds()), msg.GetExcludeCode())
	if errors.Is(err, internalphone.ErrPhoneCodeInvalid) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid phone verification code request"))
	}
	if err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("phone verification code unavailable"))
	}
	return connect.NewResponse(&phonev1.WaitForPhoneCodeResponse{
		Found:        result.Found,
		AccountId:    result.AccountID,
		MessageId:    result.MessageID,
		Code:         result.Code,
		Sender:       result.Sender,
		ReceivedUnix: result.ReceivedAt,
		SearchScope:  result.SearchScope,
	}), nil
}

// SyncPhoneReader runs the macOS Messages reader on the phone's bridge node and
// ingests its report. It needs the owner's phone read authority, never the
// separate code permission: it captures message text, and codes are extracted
// on demand by WaitForPhoneCode.
func (h Handler) SyncPhoneReader(ctx context.Context, req *connect.Request[phonev1.SyncPhoneReaderRequest]) (*connect.Response[phonev1.SyncPhoneReaderResponse], error) {
	if _, err := h.Authorizer.AuthorizeRead(ctx); err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("phone reader sync unavailable"))
	}
	if !h.Sync.Configured() {
		return nil, connect.NewError(connect.CodeFailedPrecondition, internalphone.ErrReaderSyncUnconfigured)
	}
	result, err := h.Sync.Sync(ctx, req.Msg.GetAccountId(), int(req.Msg.GetLimit()))
	if errors.Is(err, internalphone.ErrReaderSyncUnconfigured) {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	if errors.Is(err, internalphone.ErrReaderSyncInvalid) {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if errors.Is(err, internalphone.ErrReaderSyncUnavailable) {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.New("phone reader sync failed"))
	}
	return connect.NewResponse(&phonev1.SyncPhoneReaderResponse{
		AccountId:         result.AccountID,
		NodeId:            result.NodeID,
		ReaderAvailable:   result.ReaderAvailable,
		MessagesRead:      int32(result.MessagesRead),
		MessagesIngested:  int32(result.MessagesIngested),
		MessagesDuplicate: int32(result.MessagesDuplicate),
	}), nil
}

func (h Handler) GetSetupStatus(ctx context.Context, req *connect.Request[phonev1.GetSetupStatusRequest]) (*connect.Response[phonev1.SetupStatus], error) {
	kind := req.Msg.GetKind()
	if strings.TrimSpace(kind) == "" {
		kind = string(channels.KindPhone)
	}
	status, err := h.Setup(ctx, kind, req.Msg.GetPlatform())
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("setup status unavailable"))
	}
	return connect.NewResponse(toProtoSetupStatus(kind, status)), nil
}

func toProtoAccount(a internalphone.Account) *phonev1.PhoneAccount {
	return &phonev1.PhoneAccount{
		Id: a.ID, Provider: a.Provider, ProviderAccountId: a.ProviderAccountID,
		BindingId: a.BindingID, DisplayName: a.DisplayName, Address: a.Address, Platform: a.Platform,
	}
}

func toProtoMessage(m internalphone.Message) *phonev1.PhoneMessage {
	return &phonev1.PhoneMessage{
		AccountId: m.AccountID, MessageId: m.MessageID, Source: m.Source, Sender: m.Sender,
		ReceivedUnixMs: m.ReceivedUnixMS, Body: m.Body, IngestedUnixMs: m.IngestedUnixMS, Platform: m.Platform,
	}
}

func toProtoSetupStatus(kind string, s internalphone.SetupStatus) *phonev1.SetupStatus {
	out := &phonev1.SetupStatus{
		Kind: kind, Platform: s.Platform, MessagesSignedIn: s.MessagesSignedIn, ForwardingEnabled: s.ForwardingEnabled,
		FdaGranted: s.FDAGranted, LastMessageAt: s.LastMessageAt, Ready: s.Ready,
	}
	for _, step := range s.Steps {
		out.Steps = append(out.Steps, &phonev1.SetupStep{Id: step.ID, Status: step.Status, Detail: step.Detail})
	}
	return out
}

// phoneAccountID derives a stable local account id from the provider and
// address so re-registration is idempotent.
func phoneAccountID(provider, address string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(provider) + "\x00" + strings.ToLower(address)))
	return "phone_" + hex.EncodeToString(sum[:8])
}
