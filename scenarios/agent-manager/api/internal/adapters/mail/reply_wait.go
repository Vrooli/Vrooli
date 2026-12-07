// Package mail provides Agent Manager's narrowly scoped Mail wait client.
package mail

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"agent-manager/internal/orchestration"
	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/servicetoken"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/proposals"
	proposalsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/proposals/proposals_v1connect"
)

const principal = "agent-manager-mail-waiter"
const scope = "vrooli-mail:reply-wait"

type ReplyWaitClient struct {
	Tokens     *servicetoken.Tokens
	Client     *http.Client
	ResolveURL func(context.Context) (string, error)
}

func NewReplyWaitClient() *ReplyWaitClient {
	return &ReplyWaitClient{
		Tokens: servicetoken.New(servicetoken.Config{
			Credential: credentialauthority.ServiceCredential("scenario-authenticator/service-principal/agent-manager-mail-waiter/vrooli-mail", "credential"),
			Expect:     servicetoken.ExpectIdentity(principal, "scenario-authenticator:vrooli-mail", scope), RefreshMargin: time.Minute,
		}),
		Client: &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		ResolveURL: func(ctx context.Context) (string, error) {
			return discovery.ResolveScenarioURLDefault(ctx, "vrooli-mail")
		},
	}
}
func (c *ReplyWaitClient) StatusForRun(ctx context.Context, run uuid.UUID, handle string) (orchestration.MailReplyStatus, error) {
	if c == nil || c.Tokens == nil || c.Client == nil || c.ResolveURL == nil || run == uuid.Nil {
		return orchestration.MailReplyStatus{}, errors.New("mail wait unavailable")
	}
	base, err := c.ResolveURL(ctx)
	parsed, parseErr := url.Parse(strings.TrimSpace(base))
	if err != nil || parseErr != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return orchestration.MailReplyStatus{}, errors.New("mail wait unavailable")
	}
	token, err := c.Tokens.Token(ctx)
	if err != nil {
		return orchestration.MailReplyStatus{}, errors.New("mail wait unavailable")
	}
	req := connect.NewRequest(&pb.GetReplyWaitForRunRequest{Handle: handle, RunId: run.String()})
	req.Header().Set("Authorization", "Bearer "+token)
	resp, err := proposalsconnect.NewProposalsServiceClient(c.Client, strings.TrimRight(base, "/")).GetReplyWaitForRun(ctx, req)
	if err != nil || resp == nil || resp.Msg == nil || resp.Msg.ExpiresAtUnix <= 0 || resp.Msg.PossibleReplyCount < 0 {
		return orchestration.MailReplyStatus{}, errors.New("mail wait unavailable")
	}
	return orchestration.MailReplyStatus{Count: resp.Msg.PossibleReplyCount, ExpiresAt: time.Unix(resp.Msg.ExpiresAtUnix, 0)}, nil
}
