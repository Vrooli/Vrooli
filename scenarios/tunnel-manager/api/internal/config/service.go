package config

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"tunnel-manager/internal/cmdrunner"
	"tunnel-manager/internal/envreader"
	"tunnel-manager/internal/manifest"

	"github.com/vrooli/api-core/schedule"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

// Service is the application-layer surface the config handlers depend on.
// Owns the reconcile policy: compute desired ingress from the routes
// manifest, diff it against live ingress (Cloudflare API in remote mode,
// the local config.yml in local mode), and apply the difference.
type Service interface {
	// GetConfig returns the persisted tunnel configuration (defaults when
	// none has been written yet).
	GetConfig(ctx context.Context) (TunnelConfig, error)

	// GetConfigState returns the persisted tunnel configuration plus
	// process-level readiness derived from non-secret credential presence.
	GetConfigState(ctx context.Context) (ConfigState, error)

	// GetCredentialStatus returns browser-safe Cloudflare credential
	// presence/source metadata. It never returns the API token value.
	GetCredentialStatus(ctx context.Context) (CredentialStatus, error)

	// VerifyCredentials performs LIVE read-only Cloudflare probes and returns a
	// per-check verdict (token authenticates? account/tunnel reachable? apex
	// zone resolvable + DNS-edit scope?). It is the opt-in counterpart to the
	// presence-only GetCredentialStatus and never returns secret values. The
	// same probe gates expose so a present-but-unscoped token fails fast with a
	// remediation instead of producing a dead public URL.
	VerifyCredentials(ctx context.Context) (CredentialVerification, error)

	// BootstrapCloudflare consumes one operator API token, adopts or creates
	// the named tunnel, and writes the complete authority-backed credential set
	// only after all remote reads succeed.
	BootstrapCloudflare(ctx context.Context, request BootstrapRequest) (BootstrapResult, error)

	// SetCloudflareCredentials stores write-only Cloudflare credentials in the
	// configured credential store and returns redacted status metadata.
	SetCloudflareCredentials(ctx context.Context, values CredentialUpdate) (CredentialStatus, error)

	// ClearCloudflareCredentials removes one or more authority-backed Cloudflare
	// credential values and returns redacted status metadata.
	ClearCloudflareCredentials(ctx context.Context, keys []string) (CredentialStatus, error)

	// Sync reconciles live ingress with the desired manifest ADDITIVELY: it
	// publishes desired hostnames merged onto current live, never dropping
	// unmanaged or ignored entries. Drift (unmanaged) and orphaned entries are
	// surfaced but removed only when prune is true (a batch prune removes
	// orphaned entries; per-hostname removal is PruneIngress). dryRun computes
	// the report without applying. NoChanges is set when nothing would change.
	Sync(ctx context.Context, dryRun, prune bool) (SyncResult, error)

	// EnsureDNSRecord reconciles one explicitly owned deployment DNS record.
	// It is separate from Sync so local tunnel hostnames cannot be mistaken for
	// VPS deployment hostnames.
	EnsureDNSRecord(ctx context.Context, spec DNSRecordSpec, dryRun bool) (DNSResult, error)
	UpdateDNSRecord(ctx context.Context, spec DNSRecordSpec, dryRun bool) (DNSResult, error)
	EnsureSPFRecord(ctx context.Context, providerProfile, hostname, mechanism string, ttl int, dryRun bool) (SPFResult, error)

	// SwitchMode migrates between remote and local management and persists
	// the new mode. It is PURE: it never writes ingress. Switching to remote
	// requires the remote read path to be available (a read-only credential
	// resolve) so the operator is never stranded in a mode they cannot
	// reconcile; switching never pushes. Apply is a separate explicit Sync.
	// Returns the previous and current modes.
	SwitchMode(ctx context.Context, target Mode) (prev, cur Mode, err error)

	// GetDrift reconciles the desired manifest, the live ingress, and the
	// ownership ledger into a classified read model (no writes). It is the
	// single source of truth for "what is live vs. what TM wants vs. what is
	// unmanaged" in either mode.
	GetDrift(ctx context.Context) (DriftReport, error)

	// AdoptIngress brings an unmanaged live hostname under management. It
	// creates a scenario route when scenario is supplied (or the live target
	// resolves to a known scenario), otherwise an external route, and records
	// MANAGED/EXTERNAL ownership. Returns the reclassified entry.
	AdoptIngress(ctx context.Context, hostname, scenario, target string) (IngressEntry, error)

	// IgnoreIngress records a live hostname as IGNORED so reconcile never
	// pushes or prunes it. Returns the reclassified entry.
	IgnoreIngress(ctx context.Context, hostname, note string) (IngressEntry, error)

	// PruneIngress removes a single named hostname from live ingress and the
	// ownership ledger — the only path that removes a specific entry. Returns
	// false when the hostname was neither live nor tracked.
	PruneIngress(ctx context.Context, hostname string) (bool, error)

	// SetPublicExposure flips the global /public Access-bypass switch and
	// persists it. It is PURE: it never writes to Cloudflare — the next Sync
	// reconciles the live Access apps. Returns the updated config.
	SetPublicExposure(ctx context.Context, enabled bool) (TunnelConfig, error)

	// GetAccessStatus returns the read model for the /public Access-bypass
	// capability: the global switch, whether the Access client is configured,
	// the per-host effective decisions, and the dry-run plan (apps a reconcile
	// would create/remove). Pure — no mutation, no live Cloudflare calls.
	GetAccessStatus(ctx context.Context) (AccessStatus, error)

	// GetAuthenticationBinding resolves the non-secret Cloudflare Access
	// verifier coordinates for one enabled scenario route. It is read-only and
	// is the lifecycle's shared binding seam; callers never provide an audience
	// tag per scenario.
	GetAuthenticationBinding(ctx context.Context, scenario, hostname string) (AccessRuntimeBinding, error)
	PreviewLeaseBinding(ctx context.Context, scenario string) (AccessRuntimeBinding, error)
}

// DerivedCredentialBootstrapper is an optional lifecycle seam for the
// owning component. Generic onboarding only provisions operator credentials;
// the component that owns a derived credential is responsible for obtaining
// it when its normal lifecycle starts.
type DerivedCredentialBootstrapper interface {
	BootstrapConfiguredCloudflare(context.Context) (BootstrapResult, error)
}

// Deps wires the seams the config service depends on. IngressClient is nil
// when Cloudflare credentials are absent — remote operations then return
// ErrRemoteUnavailable instead of touching the network.
type Deps struct {
	Repo            ConfigRepository
	Routes          RoutesReader
	RoutesWriter    RoutesManager
	Scenarios       ScenarioResolver
	Ingress         IngressClient
	Ledger          OwnershipLedger
	CredentialStore CredentialStore
	// Verifier performs live read-only credential/scope probes for
	// VerifyCredentials. Nil disables live verification (the RPC returns a
	// failed-precondition).
	Verifier CredentialVerifier
	// DNS creates/removes the proxied CNAMEs that make exposed hostnames
	// publicly resolvable. Nil disables DNS automation (ingress-only, the old
	// behaviour) so local mode and credential-less installs are unaffected.
	DNS DNSClient
	// ManagedDNS handles explicit deployment DNS records. It is intentionally
	// separate from DNS, which is the local tunnel CNAME compatibility seam.
	ManagedDNS ManagedDNSClient
	// DNSLedger tracks which DNS records TM created so prune/revoke only ever
	// deletes TM-created CNAMEs. Nil disables DNS removal (records are still
	// created, but never auto-deleted — the safe direction).
	DNSLedger DNSLedger
	// Access creates/removes the <host>/public Cloudflare Access Bypass apps
	// that make public assets fetchable by anonymous clients (the /public
	// convention). Nil disables the capability entirely (the default — no
	// Access app is ever touched).
	Access AccessClient
	// AccessMetadata resolves primary-app verifier metadata. It is read-only;
	// unlike Access, it cannot create, update, or delete Access applications.
	AccessMetadata AccessMetadataReader
	// AccessLedger tracks which Access apps TM created so prune only ever
	// deletes TM-created apps. Nil disables Access removal (apps are still
	// created, but never auto-deleted — the safe direction).
	AccessLedger       AccessLedger
	CF                 CFConfig
	CredentialStatus   CredentialStatus
	BootstrapAPI       CloudflareBootstrapAPI
	BootstrapAuthority CredentialAuthority
	Runner             cmdrunner.Runner
	Clock              schedule.Clock
	// Env is the process-environment seam used for lifecycle-provided
	// endpoints and bootstrap defaults.
	Env envreader.Reader
	// LocalConfigPath is where local mode writes the cloudflared config.yml.
	// Defaults to ~/.cloudflared/config.yml when empty.
	LocalConfigPath string
}

type service struct {
	deps Deps
}

// Serialize credential mutations across config service instances in this API
// process. External authority writers are checked again before refresh commits.
var credentialMutationMu sync.Mutex

const rotationIntentField = "cloudflare-connector-rotation-intent"

type rotationIntent struct {
	AccountID      string `json:"account_id"`
	TunnelID       string `json:"tunnel_id"`
	PreviousDigest string `json:"previous_digest"`
	Secret         string `json:"secret"`
}

func connectorDigest(token string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(token)))
	return hex.EncodeToString(sum[:])
}

// Cloudflared's token wire format carries the account, tunnel, and base64
// secret as fields a, t, and s. Never include decoded content in errors.
func connectorMatchesIntent(token string, intent rotationIntent) bool {
	candidates := []string{strings.TrimSpace(token)}
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) >= 2 {
		candidates = append(candidates, parts[1])
	}
	for _, candidate := range candidates {
		for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
			raw, err := enc.DecodeString(candidate)
			if err != nil {
				continue
			}
			var payload struct {
				Account string `json:"a"`
				Tunnel  string `json:"t"`
				Secret  string `json:"s"`
			}
			if json.Unmarshal(raw, &payload) == nil && strings.EqualFold(payload.Account, intent.AccountID) && strings.EqualFold(payload.Tunnel, intent.TunnelID) && payload.Secret == intent.Secret {
				return true
			}
		}
	}
	return false
}

func (s *service) pendingRotation() (bool, error) {
	if s.deps.BootstrapAuthority == nil {
		return false, nil
	}
	identity, err := credentialauthority.ParseIdentity(cloudflareCredentialID)
	if err != nil {
		return false, err
	}
	_, err = s.deps.BootstrapAuthority.Resolve(identity, rotationIntentField)
	if err == nil {
		return true, nil
	}
	if !errors.Is(err, credentialauthority.ErrUnconfigured) {
		return false, fmt.Errorf("read connector rotation intent: %w", err)
	}
	return false, nil
}

func (s *service) requireNoPendingRotation() error {
	pending, err := s.pendingRotation()
	if err != nil {
		return err
	}
	if pending {
		return fmt.Errorf("connector rotation is pending; refresh configured credentials before changing them")
	}
	return nil
}

// NewService constructs the production Service.
func NewService(d Deps) Service {
	if d.Runner == nil {
		d.Runner = cmdrunner.Default
	}
	if d.Clock == nil {
		d.Clock = schedule.System()
	}
	if d.Env == nil {
		d.Env = envreader.System{}
	}
	if d.LocalConfigPath == "" {
		d.LocalConfigPath = filepath.Join(d.Env.Getenv("HOME"), ".cloudflared", "config.yml")
	}
	return &service{deps: d}
}

// Compile-time guarantee.
var _ Service = (*service)(nil)

func (s *service) GetConfig(ctx context.Context) (TunnelConfig, error) {
	cfg, err := s.deps.Repo.Get(ctx)
	if err != nil {
		return TunnelConfig{}, err
	}
	if endpoint := metricsEndpointFromEnvironment(s.deps.Env); endpoint != "" && (strings.TrimSpace(cfg.PromEndpoint) == "" || cfg.PromEndpoint == DefaultPromEndpoint) {
		cfg.PromEndpoint = endpoint
	}
	return cfg, nil
}

func (s *service) GetConfigState(ctx context.Context) (ConfigState, error) {
	cfg, err := s.GetConfig(ctx)
	if err != nil {
		return ConfigState{}, err
	}
	readiness, err := s.readiness(ctx, cfg)
	if err != nil {
		return ConfigState{}, err
	}
	return ConfigState{
		Config:    cfg,
		Readiness: readiness,
	}, nil
}

func (s *service) EnsureDNSRecord(ctx context.Context, spec DNSRecordSpec, dryRun bool) (DNSResult, error) {
	if err := validateDNSRecordSpec(spec); err != nil {
		return DNSResult{}, err
	}
	if dryRun {
		return DNSResult{}, nil
	}
	if s.deps.ManagedDNS == nil {
		return DNSResult{}, ErrRemoteUnavailable{Reason: "managed deployment DNS is not configured"}
	}
	return s.deps.ManagedDNS.EnsureManagedRecord(ctx, spec)
}

func (s *service) UpdateDNSRecord(ctx context.Context, spec DNSRecordSpec, dryRun bool) (DNSResult, error) {
	if err := validateDNSRecordSpec(spec); err != nil {
		return DNSResult{}, err
	}
	if s.deps.ManagedDNS == nil {
		return DNSResult{}, ErrRemoteUnavailable{Reason: "managed deployment DNS is not configured"}
	}
	if dryRun {
		// The provider client performs a read and returns the prospective record
		// without writing when its operation is represented as a dry run by the
		// caller. The service keeps the credential boundary explicit here.
		return DNSResult{}, nil
	}
	return s.deps.ManagedDNS.UpdateManagedRecord(ctx, spec)
}

func (s *service) EnsureSPFRecord(ctx context.Context, providerProfile, hostname, mechanism string, ttl int, dryRun bool) (SPFResult, error) {
	if s.deps.ManagedDNS == nil {
		return SPFResult{}, ErrRemoteUnavailable{Reason: "managed deployment DNS is not configured"}
	}
	return s.deps.ManagedDNS.MergeSPFRecord(ctx, providerProfile, hostname, mechanism, ttl, dryRun)
}

// metricsEndpointFromEnvironment follows the endpoint exported by the
// managed cloudflared resource through tunnel-manager's scenario environment.
// The persisted default remains the standalone fallback for direct library
// use, while a lifecycle-managed process always reports the actual resource
// endpoint rather than stale legacy-port metadata.
func metricsEndpointFromEnvironment(environment envreader.Reader) string {
	raw := strings.TrimSpace(environment.Getenv("TUNNEL_METRICS_URL"))
	if raw == "" {
		return ""
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "http" || parsed.Host == "" || parsed.Path != "" && parsed.Path != "/" {
		return ""
	}
	return parsed.Host
}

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

func (s *service) BootstrapCloudflare(ctx context.Context, request BootstrapRequest) (BootstrapResult, error) {
	release, err := credentialauthority.AcquireCloudflareConnectorLock(ctx)
	if err != nil {
		return BootstrapResult{}, fmt.Errorf("acquire connector lifecycle lock: %w", err)
	}
	defer release()
	credentialMutationMu.Lock()
	defer credentialMutationMu.Unlock()
	if s.deps.BootstrapAPI == nil || s.deps.BootstrapAuthority == nil {
		return BootstrapResult{}, fmt.Errorf("Cloudflare bootstrap is not configured")
	}
	if request.RotateConnectorToken && !request.UseStoredAPIToken {
		return BootstrapResult{}, fmt.Errorf("connector rotation requires stored credentials")
	}
	if !request.UseStoredAPIToken {
		identity, err := credentialauthority.ParseIdentity(cloudflareCredentialID)
		if err != nil {
			return BootstrapResult{}, err
		}
		_, err = s.deps.BootstrapAuthority.Resolve(identity, rotationIntentField)
		if err == nil {
			return BootstrapResult{}, fmt.Errorf("connector rotation is pending; refresh configured credentials before bootstrap")
		}
		if !errors.Is(err, credentialauthority.ErrUnconfigured) {
			return BootstrapResult{}, fmt.Errorf("read connector rotation intent: %w", err)
		}
	}
	if request.UseStoredAPIToken {
		if strings.TrimSpace(request.APIToken) != "" {
			return BootstrapResult{}, fmt.Errorf("stored credential refresh cannot accept an API token")
		}
		if request.AccountID != "" || request.TunnelID != "" || request.TunnelName != "" {
			return BootstrapResult{}, fmt.Errorf("stored credential refresh does not accept tunnel selection")
		}
		identity, err := credentialauthority.ParseIdentity(cloudflareCredentialID)
		if err != nil {
			return BootstrapResult{}, err
		}
		request.APIToken, _ = s.deps.BootstrapAuthority.Resolve(identity, "cloudflare-api-token")
		request.AccountID, _ = s.deps.BootstrapAuthority.Resolve(identity, "cloudflare-account-id")
		request.TunnelID, _ = s.deps.BootstrapAuthority.Resolve(identity, "cloudflare-tunnel-id")
		if strings.TrimSpace(request.APIToken) == "" || strings.TrimSpace(request.AccountID) == "" || strings.TrimSpace(request.TunnelID) == "" {
			return BootstrapResult{}, fmt.Errorf("stored API token, account id and tunnel id are required for connector refresh")
		}
		var intent rotationIntent
		rawIntent, intentErr := s.deps.BootstrapAuthority.Resolve(identity, rotationIntentField)
		if intentErr != nil && !errors.Is(intentErr, credentialauthority.ErrUnconfigured) {
			return BootstrapResult{}, fmt.Errorf("read connector rotation intent: %w", intentErr)
		}
		if intentErr == nil {
			if err := json.Unmarshal([]byte(rawIntent), &intent); err != nil || intent.AccountID != request.AccountID || intent.TunnelID != request.TunnelID || intent.PreviousDigest == "" || intent.Secret == "" {
				return BootstrapResult{}, fmt.Errorf("pending rotation intent is invalid or targets different credentials")
			}
			if request.RotateConnectorToken {
				return BootstrapResult{}, fmt.Errorf("rotation is pending; refresh without rotating to reconcile it")
			}
		}
		if err := s.deps.BootstrapAPI.VerifyToken(ctx, request.APIToken); err != nil {
			return BootstrapResult{}, fmt.Errorf("verify Cloudflare API token: %w", err)
		}
		tunnels, err := s.deps.BootstrapAPI.ListTunnels(ctx, request.APIToken, request.AccountID)
		if err != nil {
			return BootstrapResult{}, fmt.Errorf("confirm configured Cloudflare tunnel: %w", err)
		}
		found := false
		for _, tunnel := range tunnels {
			if !tunnel.Deleted && strings.EqualFold(strings.TrimSpace(tunnel.ID), strings.TrimSpace(request.TunnelID)) {
				found = true
				break
			}
		}
		if !found {
			return BootstrapResult{}, fmt.Errorf("configured Cloudflare tunnel is not visible")
		}
		result := BootstrapResult{AccountID: strings.TrimSpace(request.AccountID), TunnelID: strings.TrimSpace(request.TunnelID), Adopted: true}
		var oldConnector string
		if request.RotateConnectorToken {
			// Verify the recovery fetch path before invalidating the old token.
			var err error
			oldConnector, err = s.deps.BootstrapAPI.ConnectorToken(ctx, request.APIToken, request.AccountID, request.TunnelID)
			if err != nil || strings.TrimSpace(oldConnector) == "" {
				return BootstrapResult{}, fmt.Errorf("connector token recovery preflight failed")
			}
		}
		if request.DryRun {
			if intentErr == nil {
				return BootstrapResult{}, fmt.Errorf("connector rotation is pending; run refresh without dry-run to reconcile")
			}
			return result, nil
		}
		if request.RotateConnectorToken {
			secret := make([]byte, 32)
			if _, err := rand.Read(secret); err != nil {
				return BootstrapResult{}, fmt.Errorf("generate tunnel secret: %w", err)
			}
			intent = rotationIntent{AccountID: request.AccountID, TunnelID: request.TunnelID, PreviousDigest: connectorDigest(oldConnector), Secret: base64.StdEncoding.EncodeToString(secret)}
			pending, _ := json.Marshal(intent)
			if err := s.deps.BootstrapAuthority.Put(identity, rotationIntentField, string(pending)); err != nil {
				return BootstrapResult{}, fmt.Errorf("persist connector rotation intent: %w", err)
			}
			if err := s.deps.BootstrapAPI.RotateConnectorSecret(ctx, request.APIToken, request.AccountID, request.TunnelID, intent.Secret); err != nil {
				return BootstrapResult{}, fmt.Errorf("rotation outcome may be uncertain; refresh the configured connector without rotating before any retry: %w", err)
			}
		}
		if intentErr == nil {
			current, err := s.deps.BootstrapAPI.ConnectorToken(ctx, request.APIToken, request.AccountID, request.TunnelID)
			if err != nil {
				return BootstrapResult{}, fmt.Errorf("inspect pending connector rotation: %w", err)
			}
			if !connectorMatchesIntent(current, intent) {
				if connectorDigest(current) != intent.PreviousDigest {
					return BootstrapResult{}, fmt.Errorf("Cloudflare connector changed independently; pending rotation requires operator reconciliation")
				}
				// Reapply the same durable desired secret only while the provider
				// still returns the pre-rotation token.
				if err := s.deps.BootstrapAPI.RotateConnectorSecret(ctx, request.APIToken, request.AccountID, request.TunnelID, intent.Secret); err != nil {
					return BootstrapResult{}, fmt.Errorf("reconcile pending connector rotation: %w", err)
				}
			}
		}
		connector, err := s.deps.BootstrapAPI.ConnectorToken(ctx, request.APIToken, request.AccountID, request.TunnelID)
		if err != nil {
			return BootstrapResult{}, fmt.Errorf("fetch Cloudflare connector token; if rotation was requested, refresh without rotating before retry: %w", err)
		}
		if strings.TrimSpace(connector) == "" {
			return BootstrapResult{}, fmt.Errorf("Cloudflare returned an empty connector token; after rotation, refresh without rotating before retry")
		}
		if request.RotateConnectorToken && strings.TrimSpace(connector) == strings.TrimSpace(oldConnector) {
			return BootstrapResult{}, fmt.Errorf("Cloudflare returned the previous connector after rotation; refresh without rotating before retry")
		}
		if intentErr == nil && connectorDigest(connector) == intent.PreviousDigest {
			return BootstrapResult{}, fmt.Errorf("rotation remains pending and Cloudflare still returns the previous connector; do not rotate again")
		}
		if (request.RotateConnectorToken || intentErr == nil) && !connectorMatchesIntent(connector, intent) {
			return BootstrapResult{}, fmt.Errorf("Cloudflare connector does not match the pending rotation; intent retained for reconciliation")
		}
		for field, expected := range map[string]string{"cloudflare-api-token": request.APIToken, "cloudflare-account-id": request.AccountID, "cloudflare-tunnel-id": request.TunnelID} {
			current, err := s.deps.BootstrapAuthority.Resolve(identity, field)
			if err != nil || current != expected {
				return BootstrapResult{}, fmt.Errorf("configured Cloudflare credentials changed during connector refresh")
			}
		}
		if err := s.deps.BootstrapAuthority.Put(identity, "cloudflare-connector-token", strings.TrimSpace(connector)); err != nil {
			return BootstrapResult{}, fmt.Errorf("store Cloudflare connector token; after rotation, refresh without rotating before retry: %w", err)
		}
		if request.RotateConnectorToken || intentErr == nil {
			if err := s.deps.BootstrapAuthority.Delete(identity, rotationIntentField); err != nil {
				return BootstrapResult{}, fmt.Errorf("connector stored but rotation intent remains pending; refresh without rotating to reconcile: %w", err)
			}
		}
		result.Written = true
		return result, nil
	}
	return BootstrapCloudflare(ctx, s.deps.BootstrapAPI, s.deps.BootstrapAuthority, request)
}

// BootstrapConfiguredCloudflare completes the derived Cloudflare credential
// set after generic credential provisioning has supplied the API token. It is
// intentionally owned by tunnel-manager rather than onboarding. Missing
// operator credentials are a normal no-op so a fresh install can start and
// report readiness without turning every scenario startup into an error.
func (s *service) BootstrapConfiguredCloudflare(ctx context.Context) (BootstrapResult, error) {
	if s.deps.BootstrapAPI == nil || s.deps.BootstrapAuthority == nil {
		return BootstrapResult{}, nil
	}
	identity, err := credentialauthority.ParseIdentity(cloudflareCredentialID)
	if err != nil {
		return BootstrapResult{}, err
	}
	_, intentErr := s.deps.BootstrapAuthority.Resolve(identity, rotationIntentField)
	if intentErr == nil {
		return s.BootstrapCloudflare(ctx, BootstrapRequest{UseStoredAPIToken: true})
	}
	if !errors.Is(intentErr, credentialauthority.ErrUnconfigured) {
		return BootstrapResult{}, fmt.Errorf("read connector rotation intent: %w", intentErr)
	}
	release, err := credentialauthority.AcquireCloudflareConnectorLock(ctx)
	if err != nil {
		return BootstrapResult{}, fmt.Errorf("acquire connector lifecycle lock: %w", err)
	}
	_, intentErr = s.deps.BootstrapAuthority.Resolve(identity, rotationIntentField)
	if intentErr == nil {
		release()
		return s.BootstrapCloudflare(ctx, BootstrapRequest{UseStoredAPIToken: true})
	}
	if !errors.Is(intentErr, credentialauthority.ErrUnconfigured) {
		release()
		return BootstrapResult{}, fmt.Errorf("read connector rotation intent: %w", intentErr)
	}
	defer release()
	credentialMutationMu.Lock()
	defer credentialMutationMu.Unlock()
	apiToken, err := s.deps.BootstrapAuthority.Resolve(identity, "cloudflare-api-token")
	if err != nil || strings.TrimSpace(apiToken) == "" {
		return BootstrapResult{}, nil
	}
	accountID, _ := s.deps.BootstrapAuthority.Resolve(identity, "cloudflare-account-id")
	tunnelID, _ := s.deps.BootstrapAuthority.Resolve(identity, "cloudflare-tunnel-id")
	connectorToken, _ := s.deps.BootstrapAuthority.Resolve(identity, "cloudflare-connector-token")
	if strings.TrimSpace(accountID) != "" && strings.TrimSpace(tunnelID) != "" && strings.TrimSpace(connectorToken) != "" {
		return BootstrapResult{AccountID: strings.TrimSpace(accountID), TunnelID: strings.TrimSpace(tunnelID), Written: true}, nil
	}
	name := strings.TrimSpace(s.deps.Env.Getenv("TUNNEL_MANAGER_TUNNEL_NAME"))
	if name == "" {
		name = "vrooli"
	}
	return BootstrapCloudflare(ctx, s.deps.BootstrapAPI, s.deps.BootstrapAuthority, BootstrapRequest{
		APIToken: apiToken, AccountID: accountID, TunnelID: tunnelID, TunnelName: name,
	})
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

func (s *service) Sync(ctx context.Context, dryRun, prune bool) (SyncResult, error) {
	cfg, err := s.deps.Repo.Get(ctx)
	if err != nil {
		return SyncResult{}, fmt.Errorf("read config: %w", err)
	}
	// Operate against the real tunnel: when CF credentials are complete the live
	// ingress lives on Cloudflare regardless of the persisted (default-local)
	// mode. Apply stays additive, so this never drops pre-existing ingress.
	cfg.Mode = s.effectiveMode(ctx, cfg)

	desired, err := s.desiredEntries(ctx)
	if err != nil {
		return SyncResult{}, err
	}

	if dryRun {
		if report, handled, err := s.remoteSetupReport(ctx, cfg); handled || err != nil {
			return report, err
		}
	}

	live, err := s.liveIngress(ctx, cfg.Mode)
	if err != nil {
		return SyncResult{}, err
	}
	ledger, err := s.ledgerEntries(ctx)
	if err != nil {
		return SyncResult{}, err
	}

	rep := reconcile(cfg.Mode, desired, live, ledger)
	wouldAdd, unmanaged, orphaned := partitionDrift(rep)

	// A batch prune removes orphaned entries only — entries TM created whose
	// routes are gone. Genuinely unmanaged drift is NEVER batch-removed; it
	// requires an explicit per-entry decision (adopt / ignore / prune).
	var pruneSet []string
	if prune {
		pruneSet = orphaned
	}

	result := SyncResult{
		Mode:           cfg.Mode,
		Added:          wouldAdd,
		DriftUnmanaged: unmanaged,
		Orphaned:       orphaned,
		Pruned:         pruneSet,
		Removed:        pruneSet,
		NoChanges:      len(wouldAdd) == 0 && len(pruneSet) == 0,
	}
	result.Message = syncMessage(cfg.Mode, dryRun, result)

	if dryRun {
		return result, nil
	}

	if !result.NoChanges {
		if err := s.applyAdditive(ctx, cfg, desired, live, ledger, pruneSet); err != nil {
			return SyncResult{}, err
		}
		return result, nil
	}

	// NoChanges means the ingress manifest already matches — but DNS is a
	// separate surface from ingress. A hostname whose ingress rule was pushed
	// before DNS automation existed (or whose CNAME was deleted out of band)
	// still resolves to NXDOMAIN, and the ingress-diff short-circuit would skip
	// it forever. Run an independent, additive DNS pass on the remote path so an
	// already-published host still gets its proxied CNAME. reconcileDNS is
	// idempotent and ledger-guarded, so this never clobbers an out-of-band record.
	if cfg.Mode != ModeLocal {
		ignored := make(map[string]bool)
		for _, l := range ledger {
			if l.Owner == OwnerIgnored {
				ignored[l.Hostname] = true
			}
		}
		if err := s.reconcileDNS(ctx, desired, ignored, nil); err != nil {
			return SyncResult{}, err
		}
		// Independent Access pass too: a host published before the capability
		// was enabled (or whose bypass app was deleted out of band) still needs
		// its <host>/public bypass, and the ingress-diff short-circuit would
		// skip it forever. Idempotent + ledger-guarded, so this never clobbers.
		if err := s.reconcileAccess(ctx, desired, ignored, nil, cfg.PublicExposureEnabled); err != nil {
			return SyncResult{}, err
		}
	}
	return result, nil
}

// remoteSetupReport returns a setup-required SyncResult when a remote-mode
// dry-run cannot reach Cloudflare (credentials absent). handled is true when
// the caller should return the report instead of proceeding.
func (s *service) remoteSetupReport(ctx context.Context, cfg TunnelConfig) (SyncResult, bool, error) {
	if cfg.Mode != ModeRemote {
		return SyncResult{}, false, nil
	}
	credsMissing := s.deps.Ingress == nil && s.deps.CredentialStore == nil
	if !credsMissing {
		if _, err := s.remoteIngress(ctx); err != nil {
			if _, ok := err.(ErrRemoteUnavailable); !ok {
				return SyncResult{}, false, err
			}
			credsMissing = true
		}
	}
	if !credsMissing {
		return SyncResult{}, false, nil
	}
	readiness, err := s.readiness(ctx, cfg)
	if err != nil {
		return SyncResult{}, false, err
	}
	return SyncResult{
		Mode:          cfg.Mode,
		SetupRequired: true,
		MissingFields: readiness.MissingFields,
		Message:       readiness.ModeReason,
	}, true, nil
}

// partitionDrift splits a reconcile report into the add/unmanaged/orphaned
// hostname lists a sync reports, each sorted for deterministic output.
func partitionDrift(rep DriftReport) (wouldAdd, unmanaged, orphaned []string) {
	for _, e := range rep.Entries {
		switch e.State {
		case StateMissing:
			wouldAdd = append(wouldAdd, e.Hostname)
		case StateUnmanaged:
			unmanaged = append(unmanaged, e.Hostname)
		case StateOrphaned:
			orphaned = append(orphaned, e.Hostname)
		}
	}
	sort.Strings(wouldAdd)
	sort.Strings(unmanaged)
	sort.Strings(orphaned)
	return wouldAdd, unmanaged, orphaned
}

// syncMessage builds the operator-facing explanation for a sync result.
func syncMessage(mode Mode, dryRun bool, r SyncResult) string {
	switch {
	case r.NoChanges:
		return fmt.Sprintf("Ingress already matches the desired manifest in %s mode (%d unmanaged, %d orphaned).", mode, len(r.DriftUnmanaged), len(r.Orphaned))
	case dryRun:
		return fmt.Sprintf("Dry-run in %s mode: %d to add, %d to prune, %d unmanaged drift, %d orphaned.", mode, len(r.Added), len(r.Pruned), len(r.DriftUnmanaged), len(r.Orphaned))
	default:
		return fmt.Sprintf("Ingress reconciled additively in %s mode: %d added, %d pruned (%d unmanaged left intact).", mode, len(r.Added), len(r.Pruned), len(r.DriftUnmanaged))
	}
}

func (s *service) SwitchMode(ctx context.Context, target Mode) (Mode, Mode, error) {
	if target != ModeRemote && target != ModeLocal {
		return ModeUnspecified, ModeUnspecified, ErrInvalidConfig{Field: "target_mode", Reason: fmt.Sprintf("unknown mode %q (use remote or local)", target)}
	}

	cfg, err := s.deps.Repo.Get(ctx)
	if err != nil {
		return ModeUnspecified, ModeUnspecified, fmt.Errorf("read config: %w", err)
	}
	prev := cfg.Mode
	if prev == target {
		// Idempotent: no-op when already in the target mode.
		return prev, target, nil
	}

	// SwitchMode is PURE — it never writes ingress (that footgun is gone).
	// Switching to remote requires the remote read path be available so the
	// operator is never stranded in a mode they cannot reconcile. This is a
	// read-only credential resolve that constructs (but never calls) the
	// Cloudflare client; it pushes nothing.
	if target == ModeRemote {
		if _, err := s.remoteIngress(ctx); err != nil {
			return ModeUnspecified, ModeUnspecified, err
		}
	}

	cfg.Mode = target
	if _, err := s.deps.Repo.Upsert(ctx, cfg); err != nil {
		return ModeUnspecified, ModeUnspecified, fmt.Errorf("persist mode: %w", err)
	}
	return prev, target, nil
}

// GetDrift reconciles desired ∪ live ∪ ledger into a classified read model.
// It performs reads only — never an apply. In remote mode the live read goes
// through the Cloudflare API (ErrRemoteUnavailable when creds are absent); in
// local mode it parses ~/.cloudflared/config.yml best-effort.
func (s *service) GetDrift(ctx context.Context) (DriftReport, error) {
	cfg, err := s.deps.Repo.Get(ctx)
	if err != nil {
		return DriftReport{}, fmt.Errorf("read config: %w", err)
	}
	// Read live ingress from the real tunnel (Cloudflare) whenever credentials
	// are complete, even if the persisted mode is still the local default — see
	// effectiveMode. This is what makes the drift view show pre-existing remote
	// ingress instead of an empty local config.yml.
	cfg.Mode = s.effectiveMode(ctx, cfg)
	desired, err := s.desiredEntries(ctx)
	if err != nil {
		return DriftReport{}, err
	}
	live, err := s.liveIngress(ctx, cfg.Mode)
	if err != nil {
		return DriftReport{}, err
	}
	ledger, err := s.ledgerEntries(ctx)
	if err != nil {
		return DriftReport{}, err
	}
	return reconcile(cfg.Mode, desired, live, ledger), nil
}

// ledgerEntries reads the ownership ledger, tolerating an unwired ledger
// (returns no records ⇒ everything live-but-undesired is UNMANAGED, the safe
// default).
func (s *service) ledgerEntries(ctx context.Context) ([]LedgerEntry, error) {
	if s.deps.Ledger == nil {
		return nil, nil
	}
	return s.deps.Ledger.List(ctx)
}

// desiredEntries computes the desired ingress set with provenance — one entry
// per enabled route, tagged scenario vs external so reconcile can classify
// EXTERNAL_OK distinctly from MANAGED. The catch-all is added only by the
// apply boundary, never here.
func (s *service) desiredEntries(ctx context.Context) ([]DesiredEntry, error) {
	routes, err := s.deps.Routes.List(ctx, manifest.Tier(""))
	if err != nil {
		return nil, fmt.Errorf("list routes: %w", err)
	}
	out := make([]DesiredEntry, 0, len(routes))
	for _, r := range routes {
		if !r.Enabled {
			continue
		}
		out = append(out, DesiredEntry{
			Hostname:       extractHostname(r.PublicURL()),
			Service:        routeServiceTarget(r),
			Source:         routeSource(r),
			Scenario:       r.Scenario,
			LeaseID:        r.LeaseID,
			PublicExposure: manifest.NormalizePublicExposure(r.PublicExposure),
		})
	}
	return out, nil
}

// routeServiceTarget is the local service URL the tunnel forwards a route to.
// For scenario routes this is http://localhost:<local_port>; Phase 3 external
// routes carry a free-form target, honoured here once the manifest model
// grows the field.
func routeServiceTarget(r manifest.Route) string {
	if t := routeExternalTarget(r); t != "" {
		return t
	}
	return fmt.Sprintf("http://localhost:%d", r.LocalPort)
}

// routeSource maps a manifest route to its reconcile provenance. Scenario
// routes (the only kind before Phase 3) classify as MANAGED when live;
// external routes classify as EXTERNAL_OK.
func routeSource(r manifest.Route) RouteSource {
	if r.Source == manifest.SourceExternal {
		return SourceExternal
	}
	return SourceScenario
}

// routeExternalTarget returns the explicit service target for an external
// route, or "" for scenario routes (which derive http://localhost:<port>).
func routeExternalTarget(r manifest.Route) string {
	if r.Source == manifest.SourceExternal {
		return r.ServiceTarget
	}
	return ""
}

// effectiveMode resolves the mode whose ingress is the real source of truth for
// reads, reconcile, and per-entry drift actions. When Cloudflare credentials
// are complete the live tunnel IS Cloudflare, so TM operates against the real
// remote tunnel even while the persisted mode is still the local default.
//
// This is the fix for the drift view showing only manifest-derived state: a
// user who configured CF credentials but never flipped the mode toggle (local
// is the default) was previously shown drift computed against the local
// ~/.cloudflared/config.yml — which is empty for a dashboard/remote-managed
// tunnel — so every desired route looked MISSING and the real pre-existing
// remote ingress was invisible. With complete credentials the tunnel is
// remote-managed by definition, so we read and reconcile against Cloudflare.
//
// This never silently writes: apply is always additive and only runs on an
// explicit Sync/Prune. It falls back to the persisted/default mode when remote
// is unavailable (no or partial credentials), where ingress is the local
// cloudflared config.yml.
func (s *service) effectiveMode(ctx context.Context, cfg TunnelConfig) Mode {
	if defaultedMode(cfg.Mode) == ModeRemote {
		return ModeRemote
	}
	if _, err := s.remoteIngress(ctx); err == nil {
		return ModeRemote
	}
	return ModeLocal
}

// liveIngress reads the currently-applied ingress for the active mode.
func (s *service) liveIngress(ctx context.Context, mode Mode) ([]IngressRule, error) {
	if mode == ModeLocal {
		return s.readLocalIngress()
	}
	ingress, err := s.remoteIngress(ctx)
	if err != nil {
		return nil, err
	}
	return ingress.ReadIngress(ctx)
}

// applyAdditive publishes the desired ingress merged onto current live —
// never a full replace that drops unmanaged or ignored entries. It pushes the
// union (desired services win for matching hostnames), removing only the named
// pruneSet, then records ownership in the ledger so future reconciles can tell
// managed/external from drift.
func (s *service) applyAdditive(ctx context.Context, cfg TunnelConfig, desired []DesiredEntry, live []IngressRule, ledger []LedgerEntry, pruneSet []string) error {
	pruneByHost := make(map[string]bool, len(pruneSet))
	for _, h := range pruneSet {
		pruneByHost[h] = true
	}
	ignored := make(map[string]bool)
	for _, l := range ledger {
		if l.Owner == OwnerIgnored {
			ignored[l.Hostname] = true
		}
	}

	merged := mergeIngress(desired, live, ignored, pruneByHost)

	if cfg.Mode == ModeLocal {
		if err := s.writeLocalIngress(cfg, merged); err != nil {
			return err
		}
		if _, err := s.deps.Runner(ctx, "vrooli", "resource", "restart", "cloudflared"); err != nil {
			return fmt.Errorf("restart managed cloudflared resource: %w", err)
		}
	} else {
		ingress, err := s.remoteIngress(ctx)
		if err != nil {
			return err
		}
		if err := ingress.PushIngress(ctx, merged); err != nil {
			return fmt.Errorf("push ingress: %w", err)
		}
		// DNS automation lives only on the remote/Cloudflare path: a pushed
		// ingress rule is reachable only once <host> CNAMEs to the tunnel.
		// Local mode manages its own resolver, so it is intentionally skipped.
		if err := s.reconcileDNS(ctx, desired, ignored, pruneByHost); err != nil {
			return err
		}
		// Access bypass for the /public convention rides the same remote path:
		// a no-op unless the capability is enabled (global switch or a route
		// override), and ownership-guarded so it never touches a foreign app.
		if err := s.reconcileAccess(ctx, desired, ignored, pruneByHost, cfg.PublicExposureEnabled); err != nil {
			return err
		}
	}

	s.recordOwnership(ctx, desired, ignored, pruneByHost)
	return nil
}

// reconcileDNS ensures a proxied CNAME for every desired managed hostname and
// removes the CNAMEs for pruned hostnames TM created. It is additive and
// ownership-guarded: a record TM did not create is never deleted (the DNS
// ledger gates removal), and EnsureRecord never clobbers an out-of-band record.
// A nil DNS client makes this a no-op (DNS automation disabled). EnsureRecord
// failures propagate so a present-but-unscoped token surfaces as an error here
// (the regression guard) rather than silently producing a dead URL.
func (s *service) reconcileDNS(ctx context.Context, desired []DesiredEntry, ignored, prune map[string]bool) error {
	if s.deps.DNS == nil {
		return nil
	}
	for _, d := range desired {
		if d.Hostname == "" || ignored[d.Hostname] || prune[d.Hostname] {
			continue
		}
		res, err := s.deps.DNS.EnsureRecord(ctx, d.Hostname)
		if err != nil {
			return fmt.Errorf("ensure DNS for %q: %w", d.Hostname, err)
		}
		if res.Created && s.deps.DNSLedger != nil {
			// Best-effort: tracking failure must not fail an applied DNS record.
			_ = s.deps.DNSLedger.Put(ctx, DNSRecordEntry{Hostname: d.Hostname, RecordID: res.RecordID})
		}
	}
	for host := range prune {
		s.removeManagedDNS(ctx, host)
	}
	return nil
}

// removeManagedDNS deletes the CNAME for a pruned hostname only when the DNS
// ledger attributes it to TM, then clears the ledger row. With no ledger wired
// it is a no-op (removal disabled — the safe direction). Removal is best-effort:
// a transient Cloudflare failure must not fail the whole reconcile (the record
// becomes an orphan a later prune retries).
func (s *service) removeManagedDNS(ctx context.Context, hostname string) {
	if s.deps.DNSLedger == nil {
		return
	}
	_, found, err := s.deps.DNSLedger.Get(ctx, hostname)
	if err != nil || !found {
		return
	}
	if _, err := s.deps.DNS.RemoveRecord(ctx, hostname); err != nil {
		return // leave the ledger row so a later prune retries the delete.
	}
	_, _ = s.deps.DNSLedger.Delete(ctx, hostname)
}

// effectiveExposure resolves a route's per-route override against the global
// switch into a single decision: should this host have a /public Access bypass?
// enabled/disabled win outright; inherit defers to the global switch.
func effectiveExposure(routeOverride manifest.PublicExposure, globalEnabled bool) bool {
	switch manifest.NormalizePublicExposure(routeOverride) {
	case manifest.PublicExposureEnabled:
		return true
	case manifest.PublicExposureDisabled:
		return false
	default: // inherit
		return globalEnabled
	}
}

// accessPlan is the pure desired-state computation for the /public bypass:
// the hosts that should have a bypass app (Ensure) and the ledgered hosts whose
// bypass should be removed (Remove). It is the single source of truth shared by
// reconcileAccess (apply) and GetAccessStatus (preview), so dry-run shows
// exactly what apply would do.
type accessPlan struct {
	Ensure []string
	Remove []string
}

// planAccess computes the access plan from the desired routes, the ignore/prune
// sets, the hosts currently in the access ledger, and the global switch. A host
// is ensured when its effective decision is on and it is not ignored/pruned;
// every ledgered host NOT ensured is removed (covering off, disabled, ignored,
// pruned, and orphaned in one rule). Deterministic ordering for stable output.
func planAccess(desired []DesiredEntry, ignored, prune map[string]bool, ledgerHosts []string, globalEnabled bool) accessPlan {
	ensureSet := make(map[string]bool)
	var ensure []string
	for _, d := range desired {
		if d.Hostname == "" || ignored[d.Hostname] || prune[d.Hostname] {
			continue
		}
		if !effectiveExposure(d.PublicExposure, globalEnabled) {
			continue
		}
		if !ensureSet[d.Hostname] {
			ensureSet[d.Hostname] = true
			ensure = append(ensure, d.Hostname)
		}
	}
	var remove []string
	seenRemove := make(map[string]bool)
	for _, h := range ledgerHosts {
		if h == "" || ensureSet[h] || seenRemove[h] {
			continue
		}
		seenRemove[h] = true
		remove = append(remove, h)
	}
	sort.Strings(ensure)
	sort.Strings(remove)
	return accessPlan{Ensure: ensure, Remove: remove}
}

// reconcileAccess ensures/removes the <host>/public Cloudflare Access Bypass
// apps that implement the public-asset convention. It is additive and
// ownership-guarded, mirroring reconcileDNS: an app TM did not create is never
// deleted (the access ledger gates removal), EnsurePublicBypass never modifies
// an existing TM app, and the AccessClient itself refuses any path other than
// /public or any non-bypass decision. A nil AccessClient makes this a no-op
// (capability disabled). EnsurePublicBypass failures propagate so an
// enabled-but-unscoped token surfaces here (the regression guard, mirroring
// DNS) rather than silently leaving assets gated.
func (s *service) reconcileAccess(ctx context.Context, desired []DesiredEntry, ignored, prune map[string]bool, globalEnabled bool) error {
	if s.deps.Access == nil {
		return nil
	}
	var ledgerHosts []string
	if s.deps.AccessLedger != nil {
		entries, err := s.deps.AccessLedger.List(ctx)
		if err != nil {
			return fmt.Errorf("list access ledger: %w", err)
		}
		for _, e := range entries {
			ledgerHosts = append(ledgerHosts, e.Host)
		}
	}
	plan := planAccess(desired, ignored, prune, ledgerHosts, globalEnabled)
	for _, host := range plan.Ensure {
		res, err := s.deps.Access.EnsurePublicBypass(ctx, host)
		if err != nil {
			return fmt.Errorf("ensure public bypass for %q: %w", host, err)
		}
		if res.Created && s.deps.AccessLedger != nil {
			// Best-effort: tracking failure must not fail an applied bypass.
			_ = s.deps.AccessLedger.Put(ctx, AccessAppEntry{Host: host, AppID: res.AppID, PolicyID: res.PolicyID})
		}
	}
	for _, host := range plan.Remove {
		s.removeManagedAccess(ctx, host)
	}
	return nil
}

// removeManagedAccess deletes the <host>/public bypass app only when the access
// ledger attributes it to TM, then clears the ledger row. With no ledger wired
// it is a no-op (removal disabled — the safe direction). Removal is best-effort:
// a transient Cloudflare failure must not fail the whole reconcile (the app
// stays ledgered so a later reconcile retries the delete).
func (s *service) removeManagedAccess(ctx context.Context, host string) {
	if s.deps.AccessLedger == nil {
		return
	}
	_, found, err := s.deps.AccessLedger.Get(ctx, host)
	if err != nil || !found {
		return
	}
	if _, err := s.deps.Access.RemovePublicBypass(ctx, host); err != nil {
		return // leave the ledger row so a later reconcile retries the delete.
	}
	_, _ = s.deps.AccessLedger.Delete(ctx, host)
}

// SetPublicExposure flips the global /public Access-bypass switch and persists
// it. Pure: the next Sync reconciles the live Access apps.
func (s *service) SetPublicExposure(ctx context.Context, enabled bool) (TunnelConfig, error) {
	cfg, err := s.deps.Repo.Get(ctx)
	if err != nil {
		return TunnelConfig{}, fmt.Errorf("read config: %w", err)
	}
	cfg.PublicExposureEnabled = enabled
	updated, err := s.deps.Repo.Upsert(ctx, cfg)
	if err != nil {
		return TunnelConfig{}, fmt.Errorf("persist public exposure: %w", err)
	}
	return updated, nil
}

// GetAccessStatus computes the /public Access-bypass read model + dry-run plan
// from (config, desired routes, access ledger) with no mutation and no live
// Cloudflare calls, so the preview matches what the next Sync would apply.
func (s *service) GetAccessStatus(ctx context.Context) (AccessStatus, error) {
	cfg, err := s.deps.Repo.Get(ctx)
	if err != nil {
		return AccessStatus{}, fmt.Errorf("read config: %w", err)
	}
	desired, err := s.desiredEntries(ctx)
	if err != nil {
		return AccessStatus{}, err
	}
	ignored := make(map[string]bool)
	if ledger, err := s.ledgerEntries(ctx); err == nil {
		for _, l := range ledger {
			if l.Owner == OwnerIgnored {
				ignored[l.Hostname] = true
			}
		}
	}

	var ledgerHosts []string
	managed := make(map[string]AccessAppEntry)
	if s.deps.AccessLedger != nil {
		entries, err := s.deps.AccessLedger.List(ctx)
		if err != nil {
			return AccessStatus{}, fmt.Errorf("list access ledger: %w", err)
		}
		for _, e := range entries {
			ledgerHosts = append(ledgerHosts, e.Host)
			managed[e.Host] = e
		}
	}

	plan := planAccess(desired, ignored, nil, ledgerHosts, cfg.PublicExposureEnabled)

	seen := make(map[string]bool)
	var hosts []AccessHostState
	for _, d := range desired {
		if d.Hostname == "" || seen[d.Hostname] {
			continue
		}
		seen[d.Hostname] = true
		entry, isManaged := managed[d.Hostname]
		hosts = append(hosts, AccessHostState{
			Host:            d.Hostname,
			Override:        manifest.NormalizePublicExposure(d.PublicExposure),
			EffectiveBypass: !ignored[d.Hostname] && effectiveExposure(d.PublicExposure, cfg.PublicExposureEnabled),
			Managed:         isManaged,
			AppID:           entry.AppID,
		})
	}
	// Orphaned ledger hosts (TM created a bypass, the route is gone): surface
	// them so the operator sees a prune candidate.
	for _, h := range ledgerHosts {
		if seen[h] {
			continue
		}
		seen[h] = true
		hosts = append(hosts, AccessHostState{
			Host:            h,
			Override:        manifest.PublicExposureInherit,
			EffectiveBypass: false,
			Managed:         true,
			AppID:           managed[h].AppID,
		})
	}
	sort.Slice(hosts, func(i, j int) bool { return hosts[i].Host < hosts[j].Host })

	var toCreate []string
	for _, h := range plan.Ensure {
		if _, ok := managed[h]; !ok {
			toCreate = append(toCreate, h)
		}
	}

	return AccessStatus{
		Enabled:    cfg.PublicExposureEnabled,
		Configured: s.deps.Access != nil,
		Hosts:      hosts,
		ToCreate:   toCreate,
		ToRemove:   plan.Remove,
	}, nil
}

// GetAuthenticationBinding resolves the primary Access application's public
// verifier metadata for an enabled scenario route. Route ownership stays in
// Tunnel Manager, so lifecycle callers identify a scenario rather than
// carrying a hostname/audience configuration for every application.
func (s *service) GetAuthenticationBinding(ctx context.Context, scenario, hostname string) (AccessRuntimeBinding, error) {
	return s.authenticationBinding(ctx, scenario, hostname, false)
}

// PreviewLeaseBinding verifies a prospective hostname without granting a lease.
// Expose selects by scenario, so an ambiguous route must never pass this check.
func (s *service) PreviewLeaseBinding(ctx context.Context, scenario string) (AccessRuntimeBinding, error) {
	return s.authenticationBinding(ctx, scenario, "", true)
}

func (s *service) authenticationBinding(ctx context.Context, scenario, hostname string, preview bool) (AccessRuntimeBinding, error) {
	scenario = strings.TrimSpace(scenario)
	hostname = strings.TrimSpace(strings.ToLower(hostname))
	if scenario == "" && hostname == "" {
		return AccessRuntimeBinding{}, ErrInvalidConfig{Field: "scenario", Reason: "scenario or hostname is required"}
	}
	if s.deps.Routes == nil {
		return AccessRuntimeBinding{}, ErrInvalidConfig{Field: "routes", Reason: "route management is not configured"}
	}
	if s.deps.AccessMetadata == nil {
		return AccessRuntimeBinding{}, ErrRemoteUnavailable{Reason: "Cloudflare Access metadata is not configured"}
	}
	routes, err := s.deps.Routes.List(ctx, manifest.Tier(""))
	if err != nil {
		return AccessRuntimeBinding{}, fmt.Errorf("list routes for authentication binding: %w", err)
	}
	var matched string
	count := 0
	for _, route := range routes {
		if preview && route.Scenario == scenario && (route.Source == manifest.SourceExternal || (!route.Enabled && route.Tier != manifest.TierLeased)) {
			return AccessRuntimeBinding{}, ErrInvalidConfig{Field: "route", Reason: "only managed leased routes can be previewed before activation"}
		}
		if (!route.Enabled && !preview) || route.Source == manifest.SourceExternal {
			continue
		}
		routeHost := strings.ToLower(extractHostname(route.PublicURL()))
		if hostname != "" && routeHost != hostname {
			continue
		}
		if scenario != "" && route.Scenario != scenario {
			continue
		}
		matched = routeHost
		count++
	}
	if count == 0 {
		return AccessRuntimeBinding{}, ErrInvalidConfig{Field: "route", Reason: fmt.Sprintf("no enabled scenario route found for %q", scenario)}
	}
	if count > 1 {
		return AccessRuntimeBinding{}, ErrInvalidConfig{Field: "route", Reason: fmt.Sprintf("multiple enabled routes found for %q; declare hostname", scenario)}
	}
	binding, err := s.deps.AccessMetadata.ResolveRuntimeBinding(ctx, matched)
	if err != nil {
		return AccessRuntimeBinding{}, fmt.Errorf("resolve Cloudflare Access binding for %q: %w", matched, err)
	}
	if strings.TrimSpace(binding.TeamDomain) == "" || strings.TrimSpace(binding.Audience) == "" {
		return AccessRuntimeBinding{}, fmt.Errorf("resolve Cloudflare Access binding for %q: incomplete metadata", matched)
	}
	return binding, nil
}

// mergeIngress computes the additive union to publish: start from current live
// (preserving every unmanaged/ignored/foreign entry), overlay desired
// scenario+external entries (their service wins), drop the named pruneSet, and
// append the catch-all. Ignored hostnames are never pushed from desired even
// if a route would otherwise publish them — the operator's "never touch this"
// decision is authoritative.
func mergeIngress(desired []DesiredEntry, live []IngressRule, ignored, prune map[string]bool) []IngressRule {
	byHost := make(map[string]IngressRule)
	var order []string
	put := func(r IngressRule) {
		if r.Hostname == "" {
			return // catch-all is appended once at the end
		}
		if _, seen := byHost[r.Hostname]; !seen {
			order = append(order, r.Hostname)
		}
		byHost[r.Hostname] = r
	}
	for _, r := range live {
		put(r)
	}
	for _, d := range desired {
		if d.Hostname == "" || ignored[d.Hostname] {
			continue
		}
		put(IngressRule{Hostname: d.Hostname, Service: d.Service})
	}

	out := make([]IngressRule, 0, len(order)+1)
	for _, h := range order {
		if prune[h] {
			continue
		}
		out = append(out, byHost[h])
	}
	out = append(out, catchAll())
	return out
}

// recordOwnership upserts MANAGED/EXTERNAL ledger entries for what we just
// published and clears ledger records for pruned hostnames, so a route later
// removed from the manifest classifies as ORPHANED (a prune candidate) rather
// than reappearing as fresh UNMANAGED drift.
func (s *service) recordOwnership(ctx context.Context, desired []DesiredEntry, ignored, prune map[string]bool) {
	if s.deps.Ledger == nil {
		return
	}
	for _, d := range desired {
		if d.Hostname == "" || ignored[d.Hostname] || prune[d.Hostname] {
			continue
		}
		owner := OwnerManaged
		if d.Source == SourceExternal {
			owner = OwnerExternal
		}
		// Best-effort: ownership tracking must not fail an otherwise-applied
		// reconcile.
		_ = s.deps.Ledger.Put(ctx, LedgerEntry{Hostname: d.Hostname, Owner: owner, Scenario: d.Scenario})
	}
	for h := range prune {
		_, _ = s.deps.Ledger.Delete(ctx, h)
	}
}

func (s *service) remoteIngress(ctx context.Context) (IngressClient, error) {
	if s.deps.CredentialStore == nil {
		if s.deps.Ingress == nil {
			return nil, ErrRemoteUnavailable{}
		}
		return s.deps.Ingress, nil
	}
	cfg, err := s.deps.CredentialStore.Resolve(ctx)
	if err != nil {
		return nil, fmt.Errorf("resolve Cloudflare credentials: %w", err)
	}
	if !cfConfigComplete(cfg) {
		return nil, ErrRemoteUnavailable{}
	}
	if s.deps.Ingress != nil {
		return s.deps.Ingress, nil
	}
	return NewCFClient(nil, cfg), nil
}

func (s *service) readiness(ctx context.Context, cfg TunnelConfig) (ConfigReadiness, error) {
	status, err := s.credentialStatus(ctx)
	if err != nil {
		return ConfigReadiness{}, err
	}
	missing := status.MissingFields
	remoteAvailable := status.Ready
	if len(missing) == 0 && !status.Ready && !cfConfigComplete(s.deps.CF) {
		missing = append([]string(nil), cloudflareCredentialFields...)
		status.MissingFields = append([]string(nil), missing...)
		status.Ready = false
	}
	if s.deps.CredentialStore == nil && len(missing) == 0 && cfConfigComplete(s.deps.CF) {
		remoteAvailable = true
		status.Ready = true
	}
	if s.deps.CredentialStore == nil && s.deps.Ingress != nil {
		remoteAvailable = true
		status.Ready = true
	}
	// Report the effective mode so the UI badge/copy match what drift actually
	// reconciles against: complete credentials ⇒ remote, even when the persisted
	// mode is still the local default.
	desiredMode := s.effectiveMode(ctx, cfg)
	syncReady := desiredMode == ModeLocal || remoteAvailable
	return ConfigReadiness{
		DesiredMode:      desiredMode,
		RemoteAvailable:  remoteAvailable,
		MissingFields:    append([]string(nil), missing...),
		CredentialSource: credentialStatusSource(status),
		CredentialRef:    status.Ref,
		CredentialStatus: status,
		LocalConfigPath:  s.deps.LocalConfigPath,
		SyncReady:        syncReady,
		ModeReason:       readinessReason(desiredMode, remoteAvailable),
	}, nil
}

func (s *service) credentialStatus(ctx context.Context) (CredentialStatus, error) {
	if s.deps.CredentialStore != nil {
		return s.deps.CredentialStore.Status(ctx)
	}
	status := s.deps.CredentialStatus
	if hasCredentialStatus(status) {
		if len(status.Fields) == 0 {
			status.Ready = len(status.MissingFields) == 0
		}
		return status, nil
	}
	return statusFromCFConfig(s.deps.CF), nil
}

func hasCredentialStatus(status CredentialStatus) bool {
	return len(status.Fields) > 0 || len(status.MissingFields) > 0 || status.Source != "" || status.Ref != "" || status.Ready
}

func cfConfigComplete(cfg CFConfig) bool {
	return cfg.APIToken != "" && cfg.AccountID != "" && cfg.TunnelID != ""
}

func defaultedMode(mode Mode) Mode {
	if mode == ModeUnspecified {
		return DefaultMode
	}
	return mode
}

func credentialStatusSource(status CredentialStatus) string {
	if status.Source == "" {
		return credentialSourceMissing
	}
	return status.Source
}

func readinessReason(mode Mode, remoteAvailable bool) string {
	if mode != ModeRemote {
		return "Local mode is ready; sync writes the cloudflared config file and restarts cloudflared."
	}
	if remoteAvailable {
		return "Remote mode is ready; Cloudflare API credentials are present."
	}
	return "Remote mode is unavailable until CLOUDFLARE_ACCOUNT_ID, CLOUDFLARE_TUNNEL_ID, and CLOUDFLARE_API_TOKEN are configured."
}

func statusFromCFConfig(cfg CFConfig) CredentialStatus {
	fields := []CredentialFieldStatus{
		{Name: cloudflareAccountIDField, Present: cfg.AccountID != ""},
		{Name: cloudflareTunnelIDField, Present: cfg.TunnelID != ""},
		{Name: cloudflareAPITokenField, Present: cfg.APIToken != "", Ref: cfg.TokenRef},
	}
	for i := range fields {
		if fields[i].Present {
			fields[i].Source = cfg.Source
			fields[i].Writable = false
		} else {
			fields[i].Source = credentialSourceMissing
			fields[i].Writable = true
		}
	}
	status := buildCredentialStatus(fields)
	if cfg.Source != "" && cfg.Source != "none" {
		status.Source = cfg.Source
	}
	if cfg.TokenRef != "" {
		status.Ref = cfg.TokenRef
	}
	if len(cfg.Missing) > 0 {
		status.MissingFields = append([]string(nil), cfg.Missing...)
		status.Ready = false
	}
	return status
}

// readLocalIngress parses the ingress hostnames/services out of the local
// cloudflared config.yml. A missing file is treated as empty ingress (the
// first sync writes it).
func (s *service) readLocalIngress() ([]IngressRule, error) {
	data, err := os.ReadFile(s.deps.LocalConfigPath)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read local config: %w", err)
	}
	return parseIngressYAML(data), nil
}

// writeLocalIngress renders the cloudflared config.yml from the desired
// ingress, backing up any existing file first.
func (s *service) writeLocalIngress(cfg TunnelConfig, desired []IngressRule) error {
	dir := filepath.Dir(s.deps.LocalConfigPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	if existing, err := os.ReadFile(s.deps.LocalConfigPath); err == nil {
		backup := fmt.Sprintf("%s.backup.%s", s.deps.LocalConfigPath, s.deps.Clock.Now().UTC().Format("20060102-150405"))
		if err := os.WriteFile(backup, existing, 0o600); err != nil {
			return fmt.Errorf("write backup: %w", err)
		}
	}
	if err := os.WriteFile(s.deps.LocalConfigPath, renderConfigYAML(cfg, desired), 0o600); err != nil {
		return fmt.Errorf("write local config: %w", err)
	}
	return nil
}

// catchAll is the trailing ingress rule cloudflared requires.
func catchAll() IngressRule { return IngressRule{Service: "http_status:404"} }

// extractHostname strips the URL scheme and path, returning only the
// hostname. e.g. "https://api.example.invalid/x" → "api.example.invalid".
// Ported from the old adapter/systemd.go so config and tunnel derive
// hostnames identically.
func extractHostname(publicURL string) string {
	host := strings.TrimPrefix(publicURL, "https://")
	host = strings.TrimPrefix(host, "http://")
	if i := strings.IndexByte(host, '/'); i >= 0 {
		host = host[:i]
	}
	return host
}

// renderConfigYAML writes a minimal cloudflared config.yml by hand. We do
// NOT pull in a YAML dependency (dependency changes require SDA, out of
// scope); the shape cloudflared needs is small and stable enough to emit
// directly.
func renderConfigYAML(cfg TunnelConfig, rules []IngressRule) []byte {
	var b bytes.Buffer
	if cfg.TunnelID != "" {
		fmt.Fprintf(&b, "tunnel: %s\n", cfg.TunnelID)
	}
	if cfg.CredRef != "" {
		fmt.Fprintf(&b, "credentials-file: %s\n", cfg.CredRef)
	}
	b.WriteString("ingress:\n")
	for _, r := range rules {
		if r.Hostname != "" {
			fmt.Fprintf(&b, "  - hostname: %s\n    service: %s\n", r.Hostname, r.Service)
		} else {
			fmt.Fprintf(&b, "  - service: %s\n", r.Service)
		}
	}
	return b.Bytes()
}

// parseIngressYAML extracts ingress hostname/service pairs from a minimal
// cloudflared config.yml. It only understands the shape renderConfigYAML
// emits (and the equivalent the operator writes) — enough to diff against
// the manifest. Lines are matched on the `hostname:`/`service:` keys.
func parseIngressYAML(data []byte) []IngressRule {
	var (
		rules   []IngressRule
		inItem  bool
		current IngressRule
	)
	flush := func() {
		if inItem {
			rules = append(rules, current)
		}
		current = IngressRule{}
		inItem = false
	}
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		switch {
		case strings.HasPrefix(line, "- hostname:"):
			flush()
			inItem = true
			current.Hostname = strings.TrimSpace(strings.TrimPrefix(line, "- hostname:"))
		case strings.HasPrefix(line, "- service:"):
			flush()
			inItem = true
			current.Service = strings.TrimSpace(strings.TrimPrefix(line, "- service:"))
		case strings.HasPrefix(line, "hostname:") && inItem:
			current.Hostname = strings.TrimSpace(strings.TrimPrefix(line, "hostname:"))
		case strings.HasPrefix(line, "service:") && inItem:
			current.Service = strings.TrimSpace(strings.TrimPrefix(line, "service:"))
		}
	}
	flush()
	// Drop any empty placeholder items.
	out := rules[:0]
	for _, r := range rules {
		if r.Hostname == "" && r.Service == "" {
			continue
		}
		out = append(out, r)
	}
	return out
}
