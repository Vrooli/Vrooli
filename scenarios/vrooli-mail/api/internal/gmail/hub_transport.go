package gmail

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/api-core/servicetoken"
)

// errHubNotDispatched marks failures before the HTTP client is called.
var errHubNotDispatched = errors.New("Integration Hub request was not dispatched")

type hubTransport struct {
	resolve func(context.Context) (string, error)
	client  *http.Client
	tokens  *servicetoken.Tokens
}

func newHubTransport(cfg HubGatewayConfig, credential servicetoken.CredentialSource, name, subject, scope string, timeout time.Duration) hubTransport {
	resolve := cfg.ResolveURL
	if resolve == nil {
		resolve = func(ctx context.Context) (string, error) {
			return discovery.ResolveScenarioURLDefault(ctx, "integration-hub")
		}
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	copyClient := *client
	copyClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	tokens := servicetoken.New(servicetoken.Config{
		Name: name, Credential: credential, Expect: servicetoken.ExpectIdentity(subject, hubReadAudience, scope),
	}, cfg.TokenOptions...)
	return hubTransport{resolve: resolve, client: &copyClient, tokens: tokens}
}

func (h hubTransport) ready() bool { return h.resolve != nil && h.client != nil && h.tokens != nil }

func (h hubTransport) post(ctx context.Context, path string, input any) (*http.Response, error) {
	ctx = provenance.WithoutCallerIdentity(ctx)
	token, err := h.tokens.Token(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errHubNotDispatched, err)
	}
	base, err := h.resolve(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errHubNotDispatched, err)
	}
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, fmt.Errorf("%w: invalid Integration Hub URL", errHubNotDispatched)
	}
	body, err := json.Marshal(input)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errHubNotDispatched, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(u.String(), "/")+path, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errHubNotDispatched, err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("%w: %w", errHubNotDispatched, err)
	}
	return h.client.Do(req)
}
