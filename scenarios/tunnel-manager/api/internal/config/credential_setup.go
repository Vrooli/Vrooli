package config

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"tunnel-manager/internal/manifest"

	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

func (s *service) GetCredentialStatus(ctx context.Context) (CredentialStatus, error) {
	status, err := s.credentialStatus(ctx)
	if err != nil {
		return CredentialStatus{}, err
	}
	pending, err := s.pendingRotation()
	if err != nil {
		return CredentialStatus{}, err
	}
	if pending {
		status.Ready = false
		status.MissingFields = append(status.MissingFields, "CLOUDFLARE_CONNECTOR_ROTATION_PENDING")
	}
	return status, nil
}

func (s *service) VerifyCredentials(ctx context.Context) (CredentialVerification, error) {
	if s.deps.Verifier == nil {
		return CredentialVerification{}, ErrRemoteUnavailable{Reason: "live credential verification is not configured"}
	}
	cfg, err := s.resolveCFConfig(ctx)
	if err != nil {
		return CredentialVerification{}, err
	}
	// The Access-scope check is required for readiness only when the global
	// public-exposure capability is enabled (otherwise it stays informational).
	accessRequired := false
	if persisted, err := s.deps.Repo.Get(ctx); err == nil {
		accessRequired = persisted.PublicExposureEnabled
	}
	return s.deps.Verifier.Verify(ctx, cfg, s.routeApexes(ctx), accessRequired)
}

// Read rotation state under the same lock used for credential changes.
// Startup and explicit refresh share the recovery path without relocking.
func (s *service) withConnectorLock(ctx context.Context, run func(credentialauthority.Identity) (BootstrapResult, error)) (BootstrapResult, error) {
	release, err := credentialauthority.AcquireCloudflareConnectorLock(ctx)
	if err != nil {
		return BootstrapResult{}, fmt.Errorf("acquire connector lifecycle lock: %w", err)
	}
	defer release()
	credentialMutationMu.Lock()
	defer credentialMutationMu.Unlock()
	id, err := cloudflareIdentity()
	if err != nil {
		return BootstrapResult{}, err
	}
	return run(id)
}

func (s *service) BootstrapCloudflare(ctx context.Context, request BootstrapRequest) (BootstrapResult, error) {
	if s.deps.BootstrapAPI == nil || s.deps.BootstrapAuthority == nil {
		return BootstrapResult{}, fmt.Errorf("Cloudflare bootstrap is not configured")
	}
	return s.withConnectorLock(ctx, func(id credentialauthority.Identity) (BootstrapResult, error) {
		if request.UseStoredAPIToken {
			return s.refreshConnector(ctx, id, request)
		}
		if request.RotateConnectorToken {
			return BootstrapResult{}, fmt.Errorf("connector rotation requires stored credentials")
		}
		pending, err := s.pendingRotation()
		if err != nil {
			return BootstrapResult{}, err
		}
		if pending {
			return BootstrapResult{}, fmt.Errorf("connector rotation is pending; refresh configured credentials before bootstrap")
		}
		return BootstrapCloudflare(ctx, s.deps.BootstrapAPI, s.deps.BootstrapAuthority, request)
	})
}

// BootstrapConfiguredCloudflare completes credentials supplied by generic
// provisioning. An unconfigured account is a normal startup state.
func (s *service) BootstrapConfiguredCloudflare(ctx context.Context) (BootstrapResult, error) {
	if s.deps.BootstrapAPI == nil || s.deps.BootstrapAuthority == nil {
		return BootstrapResult{}, nil
	}
	return s.withConnectorLock(ctx, func(id credentialauthority.Identity) (BootstrapResult, error) {
		pending, err := s.pendingRotation()
		if err != nil {
			return BootstrapResult{}, err
		}
		if pending {
			return s.refreshConnector(ctx, id, BootstrapRequest{UseStoredAPIToken: true})
		}
		store := cloudflareCredentialStore{authority: s.deps.BootstrapAuthority}
		cfg, err := store.Resolve(ctx)
		if err != nil || cfg.APIToken == "" {
			return BootstrapResult{}, err
		}
		if cfg.AccountID != "" && cfg.TunnelID != "" && cfg.ConnectorToken != "" {
			return BootstrapResult{AccountID: cfg.AccountID, TunnelID: cfg.TunnelID, Written: true}, nil
		}
		return BootstrapCloudflare(ctx, s.deps.BootstrapAPI, s.deps.BootstrapAuthority, BootstrapRequest{
			APIToken: cfg.APIToken, AccountID: cfg.AccountID, TunnelID: cfg.TunnelID, TunnelName: s.deps.Env.Getenv("TUNNEL_MANAGER_TUNNEL_NAME"),
		})
	})
}

type connectorRefresh struct {
	api       CloudflareBootstrapAPI
	authority CredentialAuthority
	id        credentialauthority.Identity
	cfg       CFConfig
}

func (s *service) refreshConnector(ctx context.Context, id credentialauthority.Identity, request BootstrapRequest) (BootstrapResult, error) {
	if strings.TrimSpace(request.APIToken) != "" {
		return BootstrapResult{}, fmt.Errorf("stored credential refresh cannot accept an API token")
	}
	if request.AccountID != "" || request.TunnelID != "" || request.TunnelName != "" {
		return BootstrapResult{}, fmt.Errorf("stored credential refresh does not accept tunnel selection")
	}
	store := cloudflareCredentialStore{authority: s.deps.BootstrapAuthority}
	cfg, err := store.Resolve(ctx)
	if err != nil {
		return BootstrapResult{}, err
	}
	r := connectorRefresh{api: s.deps.BootstrapAPI, authority: s.deps.BootstrapAuthority, id: id, cfg: cfg}
	intent, err := r.rotationIntent(request.RotateConnectorToken)
	if err != nil {
		return BootstrapResult{}, err
	}
	if err := r.verify(ctx); err != nil {
		return BootstrapResult{}, err
	}
	return r.execute(ctx, request, intent)
}

func (r connectorRefresh) hasTarget() bool {
	return r.cfg.APIToken != "" && r.cfg.AccountID != "" && r.cfg.TunnelID != ""
}

func (r connectorRefresh) rotationIntent(rotate bool) (*rotationIntent, error) {
	if !r.hasTarget() {
		return nil, fmt.Errorf("stored API token, account id and tunnel id are required for connector refresh")
	}
	raw, err := r.authority.Resolve(r.id, rotationIntentField)
	if errors.Is(err, credentialauthority.ErrUnconfigured) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read connector rotation intent: %w", err)
	}
	var intent rotationIntent
	if json.Unmarshal([]byte(raw), &intent) != nil || intent.AccountID != r.cfg.AccountID || intent.TunnelID != r.cfg.TunnelID || intent.PreviousDigest == "" || intent.Secret == "" {
		return nil, fmt.Errorf("pending rotation intent is invalid or targets different credentials")
	}
	if rotate {
		return nil, fmt.Errorf("rotation is pending; refresh without rotating to reconcile it")
	}
	return &intent, nil
}

func (r connectorRefresh) verify(ctx context.Context) error {
	if err := r.api.VerifyToken(ctx, r.cfg.APIToken); err != nil {
		return fmt.Errorf("verify Cloudflare API token: %w", err)
	}
	tunnels, err := r.api.ListTunnels(ctx, r.cfg.APIToken, r.cfg.AccountID)
	if err != nil {
		return fmt.Errorf("confirm configured Cloudflare tunnel: %w", err)
	}
	if !visibleTunnel(tunnels, r.cfg.TunnelID) {
		return fmt.Errorf("configured Cloudflare tunnel is not visible")
	}
	return nil
}

func (r connectorRefresh) token(ctx context.Context) (string, error) {
	return r.api.ConnectorToken(ctx, r.cfg.APIToken, r.cfg.AccountID, r.cfg.TunnelID)
}

func (r connectorRefresh) execute(ctx context.Context, request BootstrapRequest, intent *rotationIntent) (BootstrapResult, error) {
	result := BootstrapResult{AccountID: r.cfg.AccountID, TunnelID: r.cfg.TunnelID, Adopted: true}
	if request.RotateConnectorToken {
		var err error
		intent, err = r.rotate(ctx, request.DryRun)
		if err != nil {
			return BootstrapResult{}, err
		}
	} else if intent != nil {
		if request.DryRun {
			return BootstrapResult{}, fmt.Errorf("connector rotation is pending; run refresh without dry-run to reconcile")
		}
		if err := r.reconcile(ctx, *intent); err != nil {
			return BootstrapResult{}, err
		}
	}
	if request.DryRun {
		return result, nil
	}
	connector, err := r.fetchReplacement(ctx, intent, request.RotateConnectorToken)
	if err != nil {
		return BootstrapResult{}, err
	}
	if err := r.commit(connector, intent != nil); err != nil {
		return BootstrapResult{}, err
	}
	result.Written = true
	return result, nil
}

// Verify the recovery read before invalidating a connector. Persist the
// intended secret first so a lost PATCH response can be reconciled safely.
func (r connectorRefresh) rotate(ctx context.Context, dryRun bool) (*rotationIntent, error) {
	previous, err := r.token(ctx)
	if err != nil || strings.TrimSpace(previous) == "" {
		return nil, fmt.Errorf("connector token recovery preflight failed")
	}
	if dryRun {
		return nil, nil
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, fmt.Errorf("generate tunnel secret: %w", err)
	}
	intent := rotationIntent{AccountID: r.cfg.AccountID, TunnelID: r.cfg.TunnelID, PreviousDigest: connectorDigest(previous), Secret: base64.StdEncoding.EncodeToString(secret)}
	pending, err := json.Marshal(intent)
	if err != nil {
		return nil, fmt.Errorf("encode rotation intent: %w", err)
	}
	if err := r.authority.Put(r.id, rotationIntentField, string(pending)); err != nil {
		return nil, fmt.Errorf("persist connector rotation intent: %w", err)
	}
	if err := r.api.RotateConnectorSecret(ctx, r.cfg.APIToken, r.cfg.AccountID, r.cfg.TunnelID, intent.Secret); err != nil {
		return nil, fmt.Errorf("rotation outcome may be uncertain; refresh the configured connector without rotating before any retry: %w", err)
	}
	return &intent, nil
}

func (r connectorRefresh) reconcile(ctx context.Context, intent rotationIntent) error {
	current, err := r.token(ctx)
	if err != nil {
		return fmt.Errorf("inspect pending connector rotation: %w", err)
	}
	if connectorMatchesIntent(current, intent) {
		return nil
	}
	if connectorDigest(current) != intent.PreviousDigest {
		return fmt.Errorf("Cloudflare connector changed independently; pending rotation requires operator reconciliation")
	}
	if err := r.api.RotateConnectorSecret(ctx, r.cfg.APIToken, r.cfg.AccountID, r.cfg.TunnelID, intent.Secret); err != nil {
		return fmt.Errorf("reconcile pending connector rotation: %w", err)
	}
	return nil
}

func (r connectorRefresh) fetchReplacement(ctx context.Context, intent *rotationIntent, rotated bool) (string, error) {
	connector, err := r.token(ctx)
	if err != nil {
		return "", fmt.Errorf("fetch Cloudflare connector token; if rotation was requested, refresh without rotating before retry: %w", err)
	}
	connector = strings.TrimSpace(connector)
	if connector == "" {
		return "", fmt.Errorf("Cloudflare returned an empty connector token; after rotation, refresh without rotating before retry")
	}
	if intent == nil {
		return connector, nil
	}
	if connectorDigest(connector) == intent.PreviousDigest {
		if rotated {
			return "", fmt.Errorf("Cloudflare returned the previous connector after rotation; refresh without rotating before retry")
		}
		return "", fmt.Errorf("rotation remains pending and Cloudflare still returns the previous connector; do not rotate again")
	}
	if !connectorMatchesIntent(connector, *intent) {
		return "", fmt.Errorf("Cloudflare connector does not match the pending rotation; intent retained for reconciliation")
	}
	return connector, nil
}

func (r connectorRefresh) commit(connector string, rotating bool) error {
	for field, expected := range map[string]string{"cloudflare-api-token": r.cfg.APIToken, "cloudflare-account-id": r.cfg.AccountID, "cloudflare-tunnel-id": r.cfg.TunnelID} {
		current, err := r.authority.Resolve(r.id, field)
		if err != nil || strings.TrimSpace(current) != expected {
			return fmt.Errorf("configured Cloudflare credentials changed during connector refresh")
		}
	}
	if err := r.authority.Put(r.id, "cloudflare-connector-token", connector); err != nil {
		return fmt.Errorf("store Cloudflare connector token; after rotation, refresh without rotating before retry: %w", err)
	}
	if rotating {
		if err := r.authority.Delete(r.id, rotationIntentField); err != nil {
			return fmt.Errorf("connector stored but rotation intent remains pending; refresh without rotating to reconcile: %w", err)
		}
	}
	return nil
}

// resolveCFConfig returns the resolvable Cloudflare credentials (token in
// memory) from the credential store, falling back to the statically-injected
// CFConfig when no store is wired (test paths).
func (s *service) resolveCFConfig(ctx context.Context) (CFConfig, error) {
	if s.deps.CredentialStore != nil {
		cfg, err := s.deps.CredentialStore.Resolve(ctx)
		if err != nil {
			return CFConfig{}, fmt.Errorf("resolve Cloudflare credentials: %w", err)
		}
		return cfg, nil
	}
	return s.deps.CF, nil
}

// routeApexes returns the distinct apex domains across the routes manifest so
// the verifier probes Zone:DNS:Edit for every zone TM actually publishes into.
// An empty result is intentional when no routes have been configured; there is
// no deployment-specific apex fallback.
func (s *service) routeApexes(ctx context.Context) []string {
	apexes := make([]string, 0, 2)
	if s.deps.Routes != nil {
		if routes, err := s.deps.Routes.List(ctx, manifest.Tier("")); err == nil {
			for _, r := range routes {
				if d := strings.TrimSpace(r.Domain); d != "" {
					apexes = append(apexes, d)
				}
			}
		}
	}
	apexes = dedupeNonEmpty(apexes)
	return apexes
}

func (s *service) SetCloudflareCredentials(ctx context.Context, values CredentialUpdate) (CredentialStatus, error) {
	release, err := credentialauthority.AcquireCloudflareConnectorLock(ctx)
	if err != nil {
		return CredentialStatus{}, err
	}
	defer release()
	credentialMutationMu.Lock()
	defer credentialMutationMu.Unlock()
	pending, err := s.pendingRotation()
	if err != nil {
		return CredentialStatus{}, err
	}
	if pending {
		// A replacement API credential can restore access without changing the
		// tunnel bound into the pending intent. Identity changes remain blocked.
		if strings.TrimSpace(values.APIToken) == "" || strings.TrimSpace(values.AccountID) != "" || strings.TrimSpace(values.TunnelID) != "" {
			return CredentialStatus{}, fmt.Errorf("connector rotation is pending; only API token replacement is allowed")
		}
	}
	if s.deps.CredentialStore == nil {
		return CredentialStatus{}, ErrInvalidConfig{Field: "credentials", Reason: "credential store is not configured"}
	}
	return s.deps.CredentialStore.Save(ctx, values)
}

func (s *service) ClearCloudflareCredentials(ctx context.Context, keys []string) (CredentialStatus, error) {
	release, err := credentialauthority.AcquireCloudflareConnectorLock(ctx)
	if err != nil {
		return CredentialStatus{}, err
	}
	defer release()
	credentialMutationMu.Lock()
	defer credentialMutationMu.Unlock()
	if err := s.requireNoPendingRotation(); err != nil {
		return CredentialStatus{}, err
	}
	if s.deps.CredentialStore == nil {
		return CredentialStatus{}, ErrInvalidConfig{Field: "credentials", Reason: "credential store is not configured"}
	}
	return s.deps.CredentialStore.Delete(ctx, keys)
}
