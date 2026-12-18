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

const (
	agentManagerInferencePolicyPath      = "/api/v1/inference/resolve-policy"
	agentManagerInferencePolicyPrincipal = "ai-gateway-inference-policy"
	agentManagerInferencePolicyAudience  = "scenario-authenticator:agent-manager"
	agentManagerInferencePolicyScope     = "agent-manager:inference-policy.resolve"
	agentManagerInferencePolicyIdentity  = "scenario-authenticator/service-principal/ai-gateway-inference-policy/agent-manager"
)

type RunInferencePolicy struct {
	Source             string   `json:"source"`
	ProviderAccountRef string   `json:"providerAccountRef,omitempty"`
	Roles              []string `json:"roles"`
	PrivacyClasses     []string `json:"privacyClasses"`
	ConsentRef         string   `json:"consentRef"`
	MaxSpendMicros     int64    `json:"maxSpendMicros"`
}

type ResolvedRunInferencePolicy struct {
	RunID                  string             `json:"run_id"`
	Role                   string             `json:"role"`
	Owner                  string             `json:"owner_subject"`
	OwnerAuthSource        string             `json:"owner_auth_source"`
	OwnerProviderSubject   string             `json:"owner_provider_subject"`
	OwnerProviderSessionID string             `json:"owner_provider_session_id"`
	Policy                 RunInferencePolicy `json:"policy"`
	Authority              string             `json:"authority"`
	GrantID                string             `json:"authorization_id,omitempty"`
	Approver               string             `json:"approver_subject,omitempty"`
}

type RunInferencePolicyResolver interface {
	Resolve(context.Context, string, string, string, string, bool) (ResolvedRunInferencePolicy, error)
}

type AgentManagerRunInferencePolicyResolver struct {
	tokens *servicetoken.Tokens
	client *http.Client
	url    func(context.Context) (string, error)
}

func NewAgentManagerRunInferencePolicyResolver() *AgentManagerRunInferencePolicyResolver {
	tokens := servicetoken.New(servicetoken.Config{
		Name: "AI Gateway inference policy resolver",
		Credential: func(context.Context) (string, error) {
			authority, err := credentialauthority.Default()
			if err != nil {
				return "", err
			}
			identity, err := credentialauthority.ParseIdentity(agentManagerInferencePolicyIdentity)
			if err != nil {
				return "", err
			}
			return authority.Require(identity, "credential")
		},
		Expect:        servicetoken.ExpectIdentity(agentManagerInferencePolicyPrincipal, agentManagerInferencePolicyAudience, agentManagerInferencePolicyScope),
		RefreshMargin: time.Minute,
	})
	return &AgentManagerRunInferencePolicyResolver{
		tokens: tokens,
		client: &http.Client{Timeout: 8 * time.Second, Transport: &http.Transport{
			DialContext:  (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			MaxIdleConns: 8, IdleConnTimeout: 30 * time.Second, TLSHandshakeTimeout: 5 * time.Second,
		}},
		url: func(ctx context.Context) (string, error) {
			return discovery.ResolveScenarioURLDefault(ctx, "agent-manager")
		},
	}
}

func (r *AgentManagerRunInferencePolicyResolver) Resolve(ctx context.Context, runToken, operationToken, role, source string, remoteRequested bool) (ResolvedRunInferencePolicy, error) {
	var result ResolvedRunInferencePolicy
	if r == nil || r.tokens == nil || r.client == nil || r.url == nil || strings.TrimSpace(runToken) == "" || strings.TrimSpace(role) == "" {
		return result, errors.New("Agent Manager inference policy resolver is unavailable")
	}
	serviceToken, err := r.tokens.Token(ctx)
	if err != nil {
		return result, errors.New("AI Gateway inference policy identity is unavailable")
	}
	base, err := r.url(ctx)
	if err != nil || strings.TrimSpace(base) == "" {
		return result, errors.New("Agent Manager is unavailable for inference policy resolution")
	}
	body, err := json.Marshal(struct {
		Role            string `json:"role"`
		Source          string `json:"source"`
		RemoteRequested bool   `json:"remote_requested"`
	}{Role: role, Source: source, RemoteRequested: remoteRequested})
	if err != nil {
		return result, errors.New("inference policy request could not be encoded")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+agentManagerInferencePolicyPath, bytes.NewReader(body))
	if err != nil {
		return result, errors.New("inference policy request could not be created")
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+serviceToken)
	request.Header.Set("X-Vrooli-Agent-Identity-Token", runToken)
	request.Header.Set("X-Agent-Operation-Token", operationToken)
	client := *r.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := client.Do(request)
	if err != nil {
		return result, errors.New("Agent Manager inference policy request failed")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return result, errors.New("Agent Manager denied inference policy resolution")
	}
	decoder := json.NewDecoder(io.LimitReader(response.Body, 16<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil {
		return ResolvedRunInferencePolicy{}, errors.New("Agent Manager inference policy response is invalid")
	}
	if decoder.Decode(new(any)) != io.EOF || (result.Authority != "human-reviewed-operation-grant" && result.Authority != "local-only") || result.Role != role || strings.TrimSpace(result.RunID) == "" || strings.TrimSpace(result.Owner) == "" {
		return ResolvedRunInferencePolicy{}, errors.New("Agent Manager inference policy response is incomplete or mismatched")
	}
	if result.Authority == "human-reviewed-operation-grant" && (strings.TrimSpace(result.GrantID) == "" || strings.TrimSpace(result.Approver) != result.Owner) {
		return ResolvedRunInferencePolicy{}, errors.New("inference authorization proof is incomplete or not approved by the run owner")
	}
	if result.Authority == "human-reviewed-operation-grant" && strings.TrimSpace(source) != "" && result.Policy.Source != source {
		return ResolvedRunInferencePolicy{}, errors.New("Agent Manager inference policy source does not match the request")
	}
	if result.Authority == "human-reviewed-operation-grant" && result.Policy.Source == "vrooli-credits" &&
		(result.OwnerAuthSource != "consumer_access_token" || strings.TrimSpace(result.OwnerProviderSubject) == "" || strings.TrimSpace(result.OwnerProviderSessionID) == "") {
		return ResolvedRunInferencePolicy{}, errors.New("Vrooli-credit inference requires an explicitly bound LPBS consumer identity and session")
	}
	return result, nil
}
