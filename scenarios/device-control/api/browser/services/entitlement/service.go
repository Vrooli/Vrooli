package entitlement

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/vrooli/api-core/apihttp"
	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"
	entitlementclient "github.com/vrooli/vrooli/packages/entitlementclient-go"
	monetization "github.com/vrooli/vrooli/packages/monetization-go"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/config"
)

var (
	ErrAccessTokenRequired     = errors.New("subscription access token is required")
	ErrEntitlementUnavailable  = errors.New("subscription entitlement service is unavailable")
	ErrEntitlementUnauthorized = errors.New("subscription access token was rejected")
)

// Service binds an explicitly requested online feature to the current account.
// The shared entitlement client owns lease verification, expiry and storage.
type Service struct {
	resolver *credentialclient.ConsumerSessionResolver
	leases   *entitlementclient.Client
}

func NewService(cfg config.EntitlementConfig, resolver *credentialclient.ConsumerSessionResolver, log *logrus.Logger) *Service {
	client := apihttp.NewTestModeClient(&http.Client{Timeout: cfg.RequestTimeout})
	leases := entitlementclient.NewClient(cfg.ServiceURL, nil, client)
	if store, err := newLeaseStore(); err == nil {
		leases.SetStore(store)
	} else if log != nil {
		log.WithError(err).Warn("Subscription lease storage unavailable")
	}
	if resolver != nil && resolver.Credentials != nil {
		leases.SetIssuerKeyStore(monetization.NewCredentialIssuerKeyStore(resolver.Credentials))
	}
	return &Service{resolver: resolver, leases: leases}
}

func (s *Service) ClearSession(context.Context) error {
	if s.resolver != nil {
		s.resolver.Clear()
	}
	return s.leases.Clear()
}

// ResolveConsumer verifies the caller with the configured authority. A supplied
// bearer always takes precedence over the operator's stored subscription.
func (s *Service) ResolveConsumer(ctx context.Context) (string, string, error) {
	if s == nil || s.leases.BaseURL == "" {
		return "", "", ErrEntitlementUnavailable
	}
	base := s.leases.BaseURL
	token := monetization.AccessTokenFromContext(ctx)
	if token == "" {
		if s.resolver == nil {
			return "", "", ErrAccessTokenRequired
		}
		access, err := s.resolver.ResolveAt(ctx, base)
		if err != nil {
			return "", "", err
		}
		token = access.AccessToken
	}
	var identity string
	var err error
	if s.resolver != nil {
		identity, err = s.resolver.ResolveIdentityAt(ctx, base, token)
	} else {
		identity, err = credentialclient.ResolveConsumerIdentity(ctx, base, token, s.leases.HTTPClient)
	}
	if errors.Is(err, credentialclient.ErrSubscriptionUnauthorized) {
		return "", "", ErrEntitlementUnauthorized
	}
	if err != nil {
		return "", "", ErrEntitlementUnavailable
	}
	return identity, token, nil
}

// GetEntitlement always verifies a fresh token-bound lease for online work.
// Local usage and the previous operator's cached account cannot grant spending.
func (s *Service) GetEntitlement(ctx context.Context, identity, token string) (*monetization.Snapshot, error) {
	if s == nil || s.leases.BaseURL == "" {
		return nil, ErrEntitlementUnavailable
	}
	if strings.TrimSpace(identity) == "" || token == "" {
		return nil, ErrAccessTokenRequired
	}
	lease, err := s.leases.GetWithAccess(ctx, identity, token)
	if errors.Is(err, entitlementclient.ErrLeaseUnauthorized) {
		return nil, ErrEntitlementUnauthorized
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrEntitlementUnavailable, err)
	}
	snapshot := monetization.SnapshotFromLease(lease, time.Now().UTC())
	return &snapshot, nil
}

func newLeaseStore() (*entitlementclient.FileLeaseStore, error) {
	base := strings.TrimSpace(os.Getenv("APP_DATA_DIR"))
	if base == "" {
		if vrooliHome := strings.TrimSpace(os.Getenv("VROOLI_HOME")); vrooliHome != "" {
			base = filepath.Join(vrooliHome, "device-control")
		} else {
			var err error
			base, err = os.UserConfigDir()
			if err != nil {
				return nil, fmt.Errorf("resolve user config directory: %w", err)
			}
			base = filepath.Join(base, "Vrooli", "Device Control")
		}
	}
	return entitlementclient.NewFileLeaseStore(filepath.Join(base, "monetization", "leases"))
}
