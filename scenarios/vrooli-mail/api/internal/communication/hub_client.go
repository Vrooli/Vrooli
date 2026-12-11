package communication

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/hubsender"
	"github.com/vrooli/api-core/servicetoken"
	conversations "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/conversations"
	conversationsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/conversations/conversations_v1connect"
)

// HubClientConfig allows fixture transport and discovery injection. Production
// omits these fields and uses scenario discovery and the shared sender role.
type HubClientConfig struct {
	Resolve      func(context.Context) (string, error)
	HTTPClient   *http.Client
	TokenOptions []servicetoken.Option
}

// NewHubSubmitter resolves one Hub endpoint for both check and ask, preserving
// the idempotency boundary if discovery changes during a request. credential
// must read the issued vrooli-mail sender credential from Credential Authority.
func NewHubSubmitter(ctx context.Context, db LedgerDB, credential servicetoken.CredentialSource, cfg HubClientConfig) (*HubSubmitter, error) {
	if db == nil || credential == nil {
		return nil, errors.New("mail decision dependencies unavailable")
	}
	resolve := cfg.Resolve
	if resolve == nil {
		resolve = func(ctx context.Context) (string, error) {
			return discovery.ResolveScenarioURLDefault(ctx, "notification-hub")
		}
	}
	base, err := resolve(ctx)
	if err != nil {
		return nil, errors.New("notification hub unavailable")
	}
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, errors.New("invalid notification hub endpoint")
	}
	client := cfg.HTTPClient
	var uploadClient *http.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		copy := *client
		copy.Timeout = 10 * time.Minute
		uploadClient = &copy
	} else {
		uploadClient = client
	}
	client = apihttp.NewTestModeClient(client)
	uploadClient = apihttp.NewTestModeClient(uploadClient)
	tokens := hubsender.NewTokens("vrooli-mail", credential, cfg.TokenOptions...)
	hub := conversationsconnect.NewConversationsServiceClient(client, strings.TrimRight(u.String(), "/"))
	blobs := conversationsconnect.NewConversationsServiceClient(uploadClient, strings.TrimRight(u.String(), "/"))
	ledger := NewSQLProposalLedger(db)
	return &HubSubmitter{Hub: hub, Blobs: blobs, Reader: hub, Ledger: ledger, Proposals: ledger, Authorization: tokens.Authorization}, nil
}

// LazyHubSubmitter discovers Hub only when a review is requested, so a
// missing optional service or unissued principal does not prevent Mail startup.
type LazyHubSubmitter struct {
	DB         LedgerDB
	Credential servicetoken.CredentialSource
	Config     HubClientConfig
}

type hubSessionKey struct{}

// BeginDecisionSession pins upload, preflight and submission to one discovered
// Hub for this request, even if discovery changes while evidence is sealed.
func (s LazyHubSubmitter) BeginDecisionSession(ctx context.Context) (context.Context, error) {
	hub, err := NewHubSubmitter(ctx, s.DB, s.Credential, s.Config)
	if err != nil {
		return nil, ErrDecisionPreflight
	}
	return context.WithValue(ctx, hubSessionKey{}, hub), nil
}

func (s LazyHubSubmitter) session(ctx context.Context) (*HubSubmitter, error) {
	if hub, ok := ctx.Value(hubSessionKey{}).(*HubSubmitter); ok && hub != nil {
		return hub, nil
	}
	return NewHubSubmitter(ctx, s.DB, s.Credential, s.Config)
}

func (s LazyHubSubmitter) Submit(ctx context.Context, scope ProposalScope, id string, snapshot Snapshot, ask *conversations.AskRequest) (DecisionReceipt, error) {
	hub, err := s.session(ctx)
	if err != nil {
		return DecisionReceipt{}, ErrDecisionPreflight
	}
	return hub.Submit(ctx, scope, id, snapshot, ask)
}

func (s LazyHubSubmitter) Reconcile(ctx context.Context, scope ProposalScope, id string) (DecisionReceipt, error) {
	hub, err := NewHubSubmitter(ctx, s.DB, s.Credential, s.Config)
	if err != nil {
		return DecisionReceipt{}, ErrReconciliationUnknown
	}
	return hub.Reconcile(ctx, scope, id)
}

// UploadBlob uses the same service identity as decision submission, without
// forwarding the caller identity to Notification Hub.
func (s LazyHubSubmitter) UploadBlob(ctx context.Context, hash string, size int64, mediaType string, source io.Reader) error {
	hub, err := s.session(ctx)
	if err != nil {
		return ErrDecisionBlob
	}
	return hub.UploadBlob(ctx, hash, size, mediaType, source)
}

func (s LazyHubSubmitter) ReadApproval(ctx context.Context, scope ProposalScope, proposalID string, snapshot Snapshot, now time.Time) (ApprovalObservation, error) {
	hub, err := s.session(ctx)
	if err != nil {
		return ApprovalObservation{}, ErrApprovalUnavailable
	}
	return hub.ReadApproval(ctx, scope, proposalID, snapshot, now)
}
