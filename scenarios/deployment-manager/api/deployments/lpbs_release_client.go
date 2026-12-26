package deployments

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"deployment-manager/shared"

	"github.com/vrooli/api-core/servicetoken"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

// HTTPLPBSReleaseClient is the default LPBS release client over HTTP.
type HTTPLPBSReleaseClient struct {
	httpClient           *http.Client
	baseURL              string
	resolveBaseURL       func(context.Context) (string, error)
	serviceSecret        string
	resolveServiceSecret func() (string, error)
	tokens               *servicetoken.Tokens
	log                  func(string, map[string]interface{})
}

// LPBSClientConfig options for constructing the LPBS client. Base URL resolves
// from explicit config or scenario discovery. ResolveServiceSecret is an
// isolated test seam; production reads the authority only if the scoped role
// is confirmed unissued.
type LPBSClientConfig struct {
	BaseURL              string
	ServiceSecret        string
	Log                  func(string, map[string]interface{})
	ResolveBaseURL       func(ctx context.Context) (string, error)
	ResolveServiceSecret func() (string, error)
	Tokens               *servicetoken.Tokens
}

// NewHTTPLPBSReleaseClient creates a new HTTP LPBS release client. Explicit
// URLs stay pinned; discovered URLs are resolved for each operation. Legacy
// service credentials are resolved lazily only after the scoped role reports
// unissued.
func NewHTTPLPBSReleaseClient(cfg LPBSClientConfig) (*HTTPLPBSReleaseClient, error) {
	base := strings.TrimSpace(cfg.BaseURL)
	if base == "" {
		base = strings.TrimSpace(os.Getenv("LPBS_BASE_URL"))
	}
	var resolveBaseURL func(context.Context) (string, error)
	if base == "" {
		resolveBaseURL = cfg.ResolveBaseURL
		if resolveBaseURL == nil {
			resolveBaseURL = defaultLPBSScenarioURL
		}
	} else {
		base = strings.TrimSpace(base)
	}
	log := cfg.Log
	if log == nil {
		log = func(string, map[string]interface{}) {}
	}
	resolveServiceSecret := cfg.ResolveServiceSecret
	if resolveServiceSecret == nil {
		resolveServiceSecret = defaultLPBSServiceSecret
	}
	secret := strings.TrimSpace(cfg.ServiceSecret)
	tokens := cfg.Tokens
	if tokens == nil {
		tokens = deploymentManagerLPBSTokens()
	}
	return &HTTPLPBSReleaseClient{
		httpClient:           &http.Client{Timeout: 60 * time.Second},
		baseURL:              strings.TrimRight(base, "/"),
		resolveBaseURL:       resolveBaseURL,
		serviceSecret:        secret,
		resolveServiceSecret: resolveServiceSecret,
		tokens:               tokens,
		log:                  log,
	}, nil
}

// authorize prefers the scoped, short-lived service principal. The legacy
// service-secret is accepted only while no credential has been issued for the
// scoped principal; exchange and identity failures must fail closed.
func (c *HTTPLPBSReleaseClient) authorize(ctx context.Context, req *http.Request) error {
	if c.tokens != nil {
		authorization, err := c.tokens.Authorization(ctx)
		if err == nil {
			req.Header.Set("Authorization", authorization)
			return nil
		}
		if !errors.Is(err, servicetoken.ErrNotIssued) || !errors.Is(err, credentialauthority.ErrUnconfigured) {
			return fmt.Errorf("LPBS release service identity: %w", err)
		}
	}
	legacy := strings.TrimSpace(c.serviceSecret)
	if legacy == "" && c.resolveServiceSecret != nil {
		resolved, err := c.resolveServiceSecret()
		if err != nil {
			return fmt.Errorf("LPBS legacy recovery credential: %w", err)
		}
		legacy = strings.TrimSpace(resolved)
	}
	if legacy == "" {
		return fmt.Errorf("LPBS scoped principal is unissued and no legacy recovery credential is available")
	}
	req.Header.Set("Authorization", "Bearer "+legacy)
	return nil
}

func (c *HTTPLPBSReleaseClient) endpoint(ctx context.Context, path string) (string, error) {
	base := strings.TrimSpace(c.baseURL)
	if c.resolveBaseURL != nil {
		resolved, err := c.resolveBaseURL(ctx)
		if err != nil {
			return "", fmt.Errorf("resolve %s: %w", LPBSScenarioSlug, err)
		}
		base = strings.TrimSpace(resolved)
	}
	validated, err := shared.ValidateServiceURL(base)
	if err != nil {
		return "", fmt.Errorf("%s URL: %w", LPBSScenarioSlug, err)
	}
	return validated + path, nil
}

// lazyLPBSReleaseClient resolves the LPBS owner on first successful use. The
// destination may start after deployment-manager, so a discovery failure at
// process start must not permanently disable the governed release path.
type lazyLPBSReleaseClient struct {
	cfg   LPBSClientConfig
	mu    sync.Mutex
	inner *HTTPLPBSReleaseClient
}

// NewLazyLPBSReleaseClient creates a release client that resolves the
// destination lazily. The first request attempts discovery and credential
// resolution; a later request retries if the destination was not yet running.
func NewLazyLPBSReleaseClient(cfg LPBSClientConfig) *lazyLPBSReleaseClient {
	return &lazyLPBSReleaseClient{cfg: cfg}
}

func (c *lazyLPBSReleaseClient) resolve() (*HTTPLPBSReleaseClient, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.inner != nil {
		return c.inner, nil
	}
	inner, err := NewHTTPLPBSReleaseClient(c.cfg)
	if err != nil {
		return nil, err
	}
	c.inner = inner
	return inner, nil
}

func (c *lazyLPBSReleaseClient) CheckDeployReadiness(ctx context.Context, req *LPBSReadinessRequest) (*LPBSReadinessResult, error) {
	inner, err := c.resolve()
	if err != nil {
		return nil, err
	}
	return inner.CheckDeployReadiness(ctx, req)
}

func (c *lazyLPBSReleaseClient) Verify(ctx context.Context, req *LPBSVerifyRequest) (*LPBSVerifyResult, error) {
	inner, err := c.resolve()
	if err != nil {
		return nil, err
	}
	return inner.Verify(ctx, req)
}

func (c *lazyLPBSReleaseClient) HaltChannel(ctx context.Context, req *LPBSRecoveryRequest) (*LPBSRecoveryReceipt, error) {
	inner, err := c.resolve()
	if err != nil {
		return nil, err
	}
	return inner.HaltChannel(ctx, req)
}

func (c *lazyLPBSReleaseClient) RecoverChannel(ctx context.Context, req *LPBSRecoveryRequest) (*LPBSRecoveryReceipt, error) {
	inner, err := c.resolve()
	if err != nil {
		return nil, err
	}
	return inner.RecoverChannel(ctx, req)
}

var (
	_ LPBSReleaseClient         = (*lazyLPBSReleaseClient)(nil)
	_ LPBSRecoveryClient        = (*lazyLPBSReleaseClient)(nil)
	_ LPBSChannelRecoveryClient = (*lazyLPBSReleaseClient)(nil)
)
