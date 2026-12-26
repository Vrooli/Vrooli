package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/servicetoken"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/messages"
	msgconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/messages/messages_v1connect"
)

const (
	mailCodeReaderPrincipal = "secrets-manager-mail-code-reader"
	mailCodeReaderScope     = "vrooli-mail:verification-code.read"
)

type mailCodeRequest struct {
	AccountID      string `json:"account_id"`
	SenderQuery    string `json:"sender,omitempty"`
	Purpose        string `json:"purpose,omitempty"`
	SinceUnix      int64  `json:"since_unix,omitempty"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty"`
	ExcludeCode    string `json:"exclude_code,omitempty"`
}

type mailCodeResult struct {
	Found       bool   `json:"found"`
	AccountID   string `json:"account_id,omitempty"`
	MessageID   string `json:"message_id,omitempty"`
	ThreadID    string `json:"thread_id,omitempty"`
	Code        string `json:"code,omitempty"`
	Sender      string `json:"sender,omitempty"`
	Subject     string `json:"subject,omitempty"`
	ReceivedAt  int64  `json:"received_unix,omitempty"`
	SearchScope string `json:"search_scope,omitempty"`
}

type mailCodeClient interface {
	WaitForVerificationCode(context.Context, mailCodeRequest) (mailCodeResult, error)
}

type mailServiceCodeClient struct {
	tokens *servicetoken.Tokens
	client *http.Client
}

func newMailServiceCodeClient() *mailServiceCodeClient {
	return &mailServiceCodeClient{
		tokens: servicetoken.New(servicetoken.Config{
			Name:          "Secrets Manager mail code listener",
			Credential:    credentialauthority.ServiceCredential("scenario-authenticator/service-principal/"+mailCodeReaderPrincipal+"/vrooli-mail", "credential"),
			Expect:        servicetoken.ExpectIdentity(mailCodeReaderPrincipal, "scenario-authenticator:vrooli-mail", mailCodeReaderScope),
			RefreshMargin: time.Minute,
		}),
		client: &http.Client{Timeout: 75 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
}

func (c *mailServiceCodeClient) lookupAuthorization(ctx context.Context, account string) (string, string, error) {
	if c == nil || c.tokens == nil || c.client == nil || strings.TrimSpace(account) == "" {
		return "", "", errors.New("mail verification-code lookup unavailable")
	}
	base, err := discovery.ResolveScenarioURLDefault(ctx, "vrooli-mail")
	if err != nil || !strings.HasPrefix(base, "http") {
		return "", "", errors.New("mail verification-code lookup unavailable")
	}
	token, err := c.tokens.Token(ctx)
	if err != nil {
		return "", "", errors.New("mail verification-code lookup unavailable")
	}
	return base, token, nil
}

func (c *mailServiceCodeClient) WaitForVerificationCode(ctx context.Context, request mailCodeRequest) (mailCodeResult, error) {
	base, token, err := c.lookupAuthorization(ctx, request.AccountID)
	if err != nil {
		return mailCodeResult{}, err
	}
	req := connect.NewRequest(&pb.WaitForVerificationCodeRequest{
		AccountId: request.AccountID, SenderQuery: request.SenderQuery, Purpose: request.Purpose,
		SinceUnix: request.SinceUnix, TimeoutSeconds: int32(request.TimeoutSeconds), ExcludeCode: request.ExcludeCode,
	})
	req.Header().Set("Authorization", "Bearer "+token)
	resp, err := msgconnect.NewMessagesServiceClient(c.client, strings.TrimRight(base, "/")).WaitForVerificationCode(ctx, req)
	if err != nil || resp == nil || resp.Msg == nil {
		return mailCodeResult{}, errors.New("mail verification-code lookup unavailable")
	}
	return mailCodeResult{
		Found: resp.Msg.GetFound(), AccountID: resp.Msg.GetAccountId(), MessageID: resp.Msg.GetMessageId(), ThreadID: resp.Msg.GetThreadId(),
		Code: resp.Msg.GetCode(), Sender: resp.Msg.GetSender(), Subject: resp.Msg.GetSubject(), ReceivedAt: resp.Msg.GetReceivedUnix(), SearchScope: resp.Msg.GetSearchScope(),
	}, nil
}

func (h *passwordManagerHandlers) mailCodeWait(w http.ResponseWriter, r *http.Request) {
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	var input mailCodeRequest
	if err := decodeJSON(r, &input); err != nil {
		writeVaultError(w, err)
		return
	}
	if strings.TrimSpace(input.AccountID) == "" || input.TimeoutSeconds < 0 || input.TimeoutSeconds > 60 || input.SinceUnix < 0 {
		writeVaultError(w, errors.New("account_id and a 0-60 second timeout are required"))
		return
	}
	client := h.mailCodes
	if client == nil {
		client = newMailServiceCodeClient()
	}
	workspace, actor := requestIdentity(r)
	result, err := client.WaitForVerificationCode(r.Context(), input)
	if err != nil {
		h.manager.recordAudit(r.Context(), credentialUseAuditEvent(r, workspace, actor, "credential_use.mail.verification_code", "", "failure", "mail lookup unavailable"))
		writeVaultError(w, errAccessDenied)
		return
	}
	h.manager.recordAudit(r.Context(), credentialUseAuditEvent(r, workspace, actor, "credential_use.mail.verification_code", result.MessageID, "success", "built-in mail code lookup"))
	writeJSON(w, http.StatusOK, result)
}
