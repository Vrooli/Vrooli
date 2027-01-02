package accounts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/api-core/servicetoken"
)

const bindingResolverSubject = "vrooli-mail-binding-resolver"
const bindingResolverAudience = "scenario-authenticator:integration-hub"
const bindingResolverScope = "integration-hub:mail.binding.resolve"
const bindingResolverPath = "/api/v1/internal/mail-binding/resolve"

var ErrBindingUnavailable = errors.New("mail binding unavailable")

type Binding struct {
	OwnerSubject      string `json:"owner_subject"`
	ConnectionID      string `json:"connection_id"`
	BindingID         string `json:"binding_id"`
	Provider          string `json:"provider"`
	ProviderAccountID string `json:"provider_account_id"`
	Address           string `json:"address"`
	CredentialVersion string `json:"credential_version"`
	SendEnabled       bool   `json:"send_enabled"`
	ModifyEnabled     bool   `json:"modify_enabled"`
}
type BindingClientConfig struct {
	ResolveURL   func(context.Context) (string, error)
	HTTPClient   *http.Client
	TokenOptions []servicetoken.Option
}
type BindingClient struct {
	tokens  *servicetoken.Tokens
	resolve func(context.Context) (string, error)
	client  *http.Client
}

func NewBindingClient(credential servicetoken.CredentialSource, cfg BindingClientConfig) (*BindingClient, error) {
	if credential == nil {
		return nil, ErrBindingUnavailable
	}
	resolver := cfg.ResolveURL
	if resolver == nil {
		resolver = func(ctx context.Context) (string, error) {
			return discovery.ResolveScenarioURLDefault(ctx, "integration-hub")
		}
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second}
	}
	copyClient := *client
	copyClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	tokens := servicetoken.New(servicetoken.Config{Name: "Mail binding resolver", Credential: credential, Expect: servicetoken.ExpectIdentity(bindingResolverSubject, bindingResolverAudience, bindingResolverScope)}, cfg.TokenOptions...)
	return &BindingClient{tokens: tokens, resolve: resolver, client: &copyClient}, nil
}

// Resolve rechecks the current Hub binding every time. An empty bindingID may
// be used only during explicit initial registration; later calls must supply
// the stored binding ID so unbind/rebind cannot resurrect prior access.
func (c *BindingClient) Resolve(ctx context.Context, owner, connectionID, bindingID string) (Binding, error) {
	if database.IsTestMode(ctx) || c == nil || c.tokens == nil || c.resolve == nil || c.client == nil || strings.TrimSpace(owner) == "" || len(owner) > 512 || strings.TrimSpace(connectionID) == "" || len(connectionID) > 128 || len(bindingID) > 128 {
		return Binding{}, ErrBindingUnavailable
	}
	ctx = provenance.WithoutCallerIdentity(ctx)
	token, err := c.tokens.Token(ctx)
	if err != nil {
		return Binding{}, ErrBindingUnavailable
	}
	base, err := c.resolve(ctx)
	if err != nil {
		return Binding{}, ErrBindingUnavailable
	}
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery {
		return Binding{}, ErrBindingUnavailable
	}
	body, err := json.Marshal(struct {
		Owner        string `json:"owner_subject"`
		ConnectionID string `json:"connection_id"`
		BindingID    string `json:"binding_id,omitempty"`
	}{owner, connectionID, bindingID})
	if err != nil {
		return Binding{}, ErrBindingUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(u.String(), "/")+bindingResolverPath, bytes.NewReader(body))
	if err != nil {
		return Binding{}, ErrBindingUnavailable
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil || resp == nil {
		return Binding{}, ErrBindingUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Binding{}, ErrBindingUnavailable
	}
	var out Binding
	decoder := json.NewDecoder(io.LimitReader(resp.Body, 8193))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&out) != nil || decoder.Decode(new(any)) != io.EOF || out.OwnerSubject != owner || out.ConnectionID != connectionID || (bindingID != "" && out.BindingID != bindingID) || !strings.HasPrefix(out.BindingID, "mb-") || len(out.BindingID) != 46 || out.Provider != "gmail" || strings.TrimSpace(out.ProviderAccountID) == "" || strings.TrimSpace(out.Address) == "" || strings.TrimSpace(out.CredentialVersion) == "" {
		return Binding{}, ErrBindingUnavailable
	}
	return out, nil
}
