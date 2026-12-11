package replycapture

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/hubsender"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/api-core/servicetoken"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/notifications"
	connectnotifications "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/notifications/notifications_v1connect"
)

type HubNoticeSender struct {
	Resolve       func(context.Context) (string, error)
	Authorization func(context.Context) (string, error)
	Client        *http.Client
}

// ErrExpiredNoticeAbsent is a definitive Hub response that the expired
// idempotency key was never accepted; transport errors are not proof of this.
var ErrExpiredNoticeAbsent = errors.New("expired reply notice was not accepted")

func NewHubNoticeSender(credential servicetoken.CredentialSource) HubNoticeSender {
	tokens := hubsender.NewTokens("vrooli-mail", credential)
	return HubNoticeSender{Resolve: func(ctx context.Context) (string, error) {
		return discovery.ResolveScenarioURLDefault(ctx, "notification-hub")
	}, Authorization: tokens.Authorization, Client: &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (h HubNoticeSender) SendPossibleReply(ctx context.Context, owner, key string, expiry time.Time) (string, error) {
	if h.Resolve == nil || h.Authorization == nil || h.Client == nil || owner == "" || key == "" || expiry.IsZero() {
		return "", errors.New("reply notice unavailable")
	}
	ctx = provenance.WithoutCallerIdentity(ctx)
	base, err := h.Resolve(ctx)
	if err != nil {
		return "", errors.New("reply notice unavailable")
	}
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", errors.New("reply notice unavailable")
	}
	auth, err := h.Authorization(ctx)
	if err != nil || auth == "" {
		return "", errors.New("reply notice unavailable")
	}
	client := connectnotifications.NewNotificationsServiceClient(apihttp.NewTestModeClient(h.Client), strings.TrimRight(u.String(), "/"))
	request := connect.NewRequest(&v1.SendScopedRequest{ExpectedRecipient: owner, Category: "mail-reply", ExpiresAt: expiry.UTC().Format(time.RFC3339Nano), Notice: &v1.SendRequest{Title: "Possible email reply", Body: "A possible reply to a reviewed email was captured. Open Vrooli Mail to inspect it.", SensitivityLabel: "private", IdempotencyKey: key}})
	request.Header().Set("Authorization", auth)
	result, err := client.SendScoped(ctx, request)
	var responseError *connect.Error
	if errors.As(err, &responseError) && responseError.Code() == connect.CodeNotFound && responseError.Message() == "expired scoped notice was not accepted" {
		return "", ErrExpiredNoticeAbsent
	}
	if err != nil || result == nil || result.Msg == nil || result.Msg.Notification == nil {
		return "", errors.New("reply notice unavailable")
	}
	notice := result.Msg.Notification
	if notice.Id == "" || notice.RequestedBy != owner || notice.IdempotencyKey != "vrooli-mail/scoped/"+key {
		return "", errors.New("reply notice receipt invalid")
	}
	return notice.Id, nil
}
