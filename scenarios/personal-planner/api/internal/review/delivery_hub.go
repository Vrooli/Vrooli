package review

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/hubsender"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/api-core/servicetoken"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/notifications"
	"github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/notifications/notifications_v1connect"
)

type HubSender struct {
	origin        string
	authorization func(context.Context) (string, error)
	resolve       func(context.Context) (string, error)
	client        *http.Client
}

func NewHubSender(origin string, credential servicetoken.CredentialSource) (*HubSender, error) {
	parsed, err := url.Parse(strings.TrimSpace(origin))
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Hostname() == "" ||
		parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.ForceQuery {
		return nil, errors.New("notification link must be a Planner HTTP or HTTPS base URL")
	}
	tokens := hubsender.NewTokens("personal-planner", credential)
	return &HubSender{
		origin:        strings.TrimRight(parsed.String(), "/"),
		authorization: tokens.Authorization,
		resolve: func(ctx context.Context) (string, error) {
			return discovery.ResolveScenarioURLDefault(ctx, "notification-hub")
		},
		client: &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
	}, nil
}

// noticePages is where tapping each notice kind opens the Planner.
var noticePages = map[string]string{
	"fixed": "/", "upcoming": "/", "risk": "/", "overdue": "/", "portfolio": "/",
	"focus": "/?focus=1", "stop": "/?focus=1",
	"goal":   "/goals",
	"review": "/review", "weekly_review": "/review",
	"connection":        "/settings/calendars",
	"activity_finished": "/calendar",
}

// noticePage is the page a notice opens; a notice about one goal opens it.
func noticePage(notice Notice) string {
	if notice.Kind == "goal" && notice.Subject != "" {
		return "/goals/" + url.PathEscape(notice.Subject)
	}
	if page, ok := noticePages[notice.Kind]; ok {
		return page
	}
	return "/"
}

func (h *HubSender) Send(ctx context.Context, recipient string, notice Notice) (string, error) {
	ctx = provenance.WithoutCallerIdentity(ctx)
	auth, err := h.authorization(ctx)
	if err != nil {
		return "", err
	}
	base, err := h.resolve(ctx)
	if err != nil {
		return "", err
	}
	page := noticePage(notice)
	client := notifications_v1connect.NewNotificationsServiceClient(h.client, strings.TrimRight(base, "/"))
	request := connect.NewRequest(&v1.SendScopedRequest{
		ExpectedRecipient: recipient, Category: notice.Kind, ExpiresAt: notice.ExpiresAt.UTC().Format(time.RFC3339Nano),
		Notice: &v1.SendRequest{
			Title: notice.Title, Body: notice.Body, SensitivityLabel: "private", IdempotencyKey: notice.ID,
			ContextUrl: h.origin + page,
		},
	})
	request.Header().Set("Authorization", auth)
	response, err := client.SendScoped(ctx, request)
	if err != nil {
		return "", err
	}
	accepted := response.Msg.GetNotification()
	if accepted.GetRequestedBy() != recipient || accepted.GetIdempotencyKey() != "personal-planner/scoped/"+notice.ID || accepted.GetId() == "" {
		return "", errors.New("notification owner returned an invalid acceptance")
	}
	return accepted.GetId(), nil
}
