package main

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/hubsender"
	"github.com/vrooli/api-core/provenance"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/notifications"
	hub "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/notifications/notifications_v1connect"
)

const jobNoticeSource = "secrets-manager"

var jobNoticeTokens = hubsender.NewTokens(jobNoticeSource, func(context.Context) (string, error) {
	return resolveSecretsManagerCredential("SECRETS_MANAGER_NOTIFICATION_CREDENTIAL", hubsender.CredentialIdentity(jobNoticeSource), hubsender.CredentialField)
})

// A notice is a private reminder to open the queue. No authority to decide a
// request leaves this API. A failed send never rolls back a durable ask.
func (p *PasswordManager) notifyJob(ctx context.Context, req accessRequest) {
	recipient := strings.TrimSpace(os.Getenv("SECRETS_MANAGER_NOTIFICATION_RECIPIENT"))
	if hasPinnedTestLease(ctx) || recipient == "" || p.memory || req.Status != "pending" {
		return
	}
	ctx, cancel := context.WithTimeout(provenance.WithoutCallerIdentity(ctx), 5*time.Second)
	defer cancel()
	outcome := "failed"
	auth, err := jobNoticeTokens.Authorization(ctx)
	if err == nil && auth != "" {
		base, err := discovery.ResolveScenarioURLDefault(ctx, "notification-hub")
		if err == nil {
			client := hub.NewNotificationsServiceClient(&http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, strings.TrimRight(base, "/"))
			if sendJobNotice(ctx, client, auth, recipient, os.Getenv("SECRETS_MANAGER_NOTIFICATION_URL"), req) == nil {
				outcome = "accepted"
			}
		}
	}
	p.recordAudit(context.WithoutCancel(ctx), auditEvent{WorkspaceID: req.WorkspaceID, ActorID: jobNoticeSource, Action: "access.notification", RequestID: req.ID, Outcome: outcome})
}

// The fragment selects a card after authentication. It carries no proof or
// job details and is never sent to the web server on navigation.
func jobReviewLink(target, id string) (string, error) {
	if target == "" {
		return "", nil
	}
	u, err := url.Parse(target)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("job review needs a plain HTTPS queue URL")
	}
	u.Fragment = url.Values{"request": {id}}.Encode()
	return u.String(), nil
}

func sendJobNotice(ctx context.Context, client hub.NotificationsServiceClient, auth, recipient, reviewURL string, req accessRequest) error {
	link, err := jobReviewLink(reviewURL, req.ID)
	if err != nil {
		return err
	}
	notice := &pb.SendRequest{Title: "An agent is waiting", Body: "Open your requests to review the job.", SensitivityLabel: "private", IdempotencyKey: req.ID, ContextUrl: link}
	msg := connect.NewRequest(&pb.SendScopedRequest{ExpectedRecipient: recipient, Category: "access", ExpiresAt: req.ExpiresAt.UTC().Format(time.RFC3339), Notice: notice})
	msg.Header().Set("Authorization", auth)
	res, err := client.SendScoped(ctx, msg)
	if err != nil {
		return err
	}
	receipt := res.Msg.GetNotification()
	if receipt.GetId() == "" || receipt.GetRequestedBy() != recipient || receipt.GetIdempotencyKey() != jobNoticeSource+"/scoped/"+req.ID {
		return errors.New("notification receipt does not match request")
	}
	return nil
}
