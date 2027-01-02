package inference

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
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
	integrationHubProviderAccountPath     = "/internal/provider-account/resolve"
	integrationHubResolverPrincipal       = "ai-gateway-provider-account-resolver"
	integrationHubResolverAudience        = "scenario-authenticator:integration-hub"
	integrationHubResolverScope           = "integration-hub:provider-account.resolve"
	integrationHubResolverCredential      = "scenario-authenticator/service-principal/ai-gateway-provider-account-resolver/integration-hub"
	maxIntegrationHubAccountResponseBytes = 8 << 10
)

type ProviderAccount struct {
	OwnerSubject           string `json:"owner_subject"`
	ConnectionID           string `json:"connection_id"`
	ConnectorID            string `json:"connector_id"`
	CredentialAuthorityRef string `json:"credential_authority_ref"`
}

type ProviderAccountResolver interface {
	Resolve(context.Context, string, string) (ProviderAccount, error)
}

type IntegrationHubProviderAccountResolver struct {
	tokens *servicetoken.Tokens
	client *http.Client
	url    func(context.Context) (string, error)
}

func NewIntegrationHubProviderAccountResolver() *IntegrationHubProviderAccountResolver {
	tokens := servicetoken.New(servicetoken.Config{
		Name: "AI Gateway provider account resolver",
		Credential: func(context.Context) (string, error) {
			authority, err := credentialauthority.Default()
			if err != nil {
				return "", err
			}
			identity, err := credentialauthority.ParseIdentity(integrationHubResolverCredential)
			if err != nil {
				return "", err
			}
			return authority.Require(identity, "credential")
		},
		Expect:        servicetoken.ExpectIdentity(integrationHubResolverPrincipal, integrationHubResolverAudience, integrationHubResolverScope),
		RefreshMargin: time.Minute,
	})
	return &IntegrationHubProviderAccountResolver{
		tokens: tokens,
		client: &http.Client{Timeout: 8 * time.Second, Transport: &http.Transport{
			DialContext:  (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			MaxIdleConns: 8, IdleConnTimeout: 30 * time.Second, TLSHandshakeTimeout: 5 * time.Second,
		}},
		url: func(ctx context.Context) (string, error) {
			return discovery.ResolveScenarioURLDefault(ctx, "integration-hub")
		},
	}
}

func (r *IntegrationHubProviderAccountResolver) Resolve(ctx context.Context, owner, connectionID string) (ProviderAccount, error) {
	var result ProviderAccount
	if r == nil || r.tokens == nil || r.client == nil || r.url == nil || strings.TrimSpace(owner) == "" || strings.TrimSpace(connectionID) == "" {
		return result, errors.New("Integration Hub provider account resolver is unavailable")
	}
	token, err := r.tokens.Token(ctx)
	if err != nil {
		return result, errors.New("AI Gateway provider account identity is unavailable")
	}
	base, err := r.url(ctx)
	if err != nil || strings.TrimSpace(base) == "" {
		return result, errors.New("Integration Hub is unavailable")
	}
	body, err := json.Marshal(struct {
		OwnerSubject string `json:"owner_subject"`
		ConnectionID string `json:"connection_id"`
	}{OwnerSubject: owner, ConnectionID: connectionID})
	if err != nil {
		return result, errors.New("provider account request could not be encoded")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+integrationHubProviderAccountPath, bytes.NewReader(body))
	if err != nil {
		return result, errors.New("provider account request could not be created")
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/json")
	client := *r.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := client.Do(request)
	if err != nil {
		return result, errors.New("Integration Hub provider account request failed")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return result, errors.New("Integration Hub did not admit the provider account")
	}
	decoder := json.NewDecoder(io.LimitReader(response.Body, maxIntegrationHubAccountResponseBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil || decoder.Decode(new(any)) != io.EOF {
		return ProviderAccount{}, errors.New("Integration Hub provider account response is invalid")
	}
	if result.OwnerSubject != owner || result.ConnectionID != connectionID || result.ConnectorID != "openrouter" ||
		result.CredentialAuthorityRef != integrationHubAuthorityRef(owner, connectionID) {
		return ProviderAccount{}, errors.New("Integration Hub provider account response is mismatched")
	}
	return result, nil
}

func integrationHubAuthorityRef(owner, connectionID string) string {
	ownerDigest := sha256.Sum256([]byte(owner))
	connectionDigest := sha256.Sum256([]byte(connectionID))
	return "vrooli/integration-hub/owners/" + hex.EncodeToString(ownerDigest[:16]) + "/connections/" + hex.EncodeToString(connectionDigest[:16])
}
