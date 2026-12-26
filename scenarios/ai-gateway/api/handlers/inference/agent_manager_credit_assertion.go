package inference

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/servicetoken"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

const agentManagerRunCreditAssertionPath = "/api/v1/internal/ai/agent-manager/run-credit-assertion"

type RunCreditAssertionIssuer interface {
	Issue(context.Context, ResolvedRunInferencePolicy, string, string, string, int64) (string, error)
}

type AgentManagerRunCreditAssertionIssuer struct {
	tokens *servicetoken.Tokens
	client *http.Client
	url    func(context.Context) (string, error)
}

func NewAgentManagerRunCreditAssertionIssuer() *AgentManagerRunCreditAssertionIssuer {
	tokens := servicetoken.New(servicetoken.Config{
		Name: "AI Gateway Agent Manager run credit assertion issuer",
		Credential: func(context.Context) (string, error) {
			authority, err := credentialauthority.Default()
			if err != nil {
				return "", err
			}
			identity, err := credentialauthority.ParseIdentity("scenario-authenticator/service-principal/ai-gateway/ai-gateway-agent-manager-run-credit-issuer/landing-page-business-suite")
			if err != nil {
				return "", err
			}
			return authority.Require(identity, "credential")
		},
		Expect:        servicetoken.ExpectIdentity("ai-gateway-agent-manager-run-credit-issuer", "scenario-authenticator:landing-page-business-suite", "lpbs:ai-inference.run-assertion.issue"),
		RefreshMargin: time.Minute,
	})
	return &AgentManagerRunCreditAssertionIssuer{
		tokens: tokens,
		client: &http.Client{Timeout: 8 * time.Second, Transport: &http.Transport{
			DialContext:  (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			MaxIdleConns: 8, IdleConnTimeout: 30 * time.Second, TLSHandshakeTimeout: 5 * time.Second,
		}},
		url: func(ctx context.Context) (string, error) {
			return discovery.ResolveScenarioURLDefault(ctx, "landing-page-business-suite")
		},
	}
}

func (i *AgentManagerRunCreditAssertionIssuer) Issue(ctx context.Context, policy ResolvedRunInferencePolicy, role, operationID, requestFingerprint string, maxCostMicros int64) (string, error) {
	if i == nil || i.tokens == nil || i.client == nil || i.url == nil || policy.Authority != "human-reviewed-operation-grant" ||
		policy.Policy.Source != "vrooli-credits" || policy.OwnerAuthSource != "consumer_access_token" ||
		strings.TrimSpace(policy.Owner) == "" || strings.TrimSpace(policy.OwnerProviderSubject) == "" || strings.TrimSpace(policy.OwnerProviderSessionID) == "" ||
		strings.TrimSpace(policy.RunID) == "" || strings.TrimSpace(policy.GrantID) == "" || strings.TrimSpace(role) == "" || strings.TrimSpace(operationID) == "" ||
		!validRunCreditFingerprint(requestFingerprint) || maxCostMicros <= 0 {
		return "", errors.New("complete admitted human run policy is required for LPBS credit assertion issuance")
	}
	serviceToken, err := i.tokens.Token(ctx)
	if err != nil {
		return "", errors.New("AI Gateway LPBS assertion issuer identity is unavailable")
	}
	base, err := i.url(ctx)
	if err != nil || strings.TrimSpace(base) == "" {
		return "", errors.New("LPBS is unavailable for run credit assertion issuance")
	}
	body, err := json.Marshal(struct {
		OwnerSubject       string `json:"owner_subject"`
		OwnerAuthSource    string `json:"owner_auth_source"`
		ActorID            string `json:"actor_id"`
		SessionID          string `json:"session_id"`
		RunID              string `json:"run_id"`
		AuthorizationID    string `json:"authorization_id"`
		RequestFingerprint string `json:"request_fingerprint"`
		Role               string `json:"role"`
		OperationID        string `json:"operation_id"`
		MaxCostMicros      int64  `json:"max_cost_micros"`
	}{
		OwnerSubject: policy.Owner, OwnerAuthSource: policy.OwnerAuthSource, ActorID: policy.OwnerProviderSubject,
		SessionID: policy.OwnerProviderSessionID, RunID: policy.RunID, AuthorizationID: policy.GrantID,
		RequestFingerprint: requestFingerprint,
		Role:               role, OperationID: operationID, MaxCostMicros: maxCostMicros,
	})
	if err != nil {
		return "", errors.New("run credit assertion request could not be encoded")
	}
	return i.issue(ctx, base, serviceToken, body)
}

func validRunCreditFingerprint(value string) bool {
	if len(value) != 64 || value != strings.ToLower(value) {
		return false
	}
	for _, ch := range value {
		if !(ch >= '0' && ch <= '9' || ch >= 'a' && ch <= 'f') {
			return false
		}
	}
	return true
}

func (i *AgentManagerRunCreditAssertionIssuer) issue(ctx context.Context, base, token string, body []byte) (string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+agentManagerRunCreditAssertionPath, bytes.NewReader(body))
	if err != nil {
		return "", errors.New("LPBS run credit assertion request could not be created")
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+token)
	client := *i.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := client.Do(request)
	if err != nil {
		return "", errors.New("LPBS run credit assertion request failed")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", errors.New("LPBS refused Agent Manager run credit assertion")
	}
	var result struct {
		Assertion string `json:"assertion"`
	}
	decoder := json.NewDecoder(io.LimitReader(response.Body, 8<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil || decoder.Decode(new(any)) != io.EOF || strings.TrimSpace(result.Assertion) == "" {
		return "", errors.New("LPBS run credit assertion response is invalid")
	}
	return result.Assertion, nil
}
