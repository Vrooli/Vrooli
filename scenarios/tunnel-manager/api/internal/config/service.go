package config

import (
	"context"
	"net/url"
	"path/filepath"
	"strings"
	"sync"

	"tunnel-manager/internal/cmdrunner"
	"tunnel-manager/internal/envreader"
	"tunnel-manager/internal/manifest"

	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/api-core/storage"
)

// Service is the application-layer surface the config handlers depend on.
// Owns the reconcile policy: compute desired ingress from the routes
// manifest, diff it against live ingress (Cloudflare API in remote mode,
// the local config.yml in local mode), and apply the difference.
type Service interface {
	ApplyGrant(ctx context.Context, hostname, scenario string, on bool) error
	IsPublished(context.Context, manifest.Route) (bool, error)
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
	Roots           *filerouting.RoutedRoots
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
	// tunnel is held while the ingress rules are read and written as a whole,
	// so that no writer puts back what another just took off.
	tunnel sync.Mutex
	// guard is nil until the access domain has handed it over.
	guard AccessGuard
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
	if d.Roots == nil {
		d.Roots = filerouting.New(storage.Paths{StateDir: filepath.Dir(d.LocalConfigPath)})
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
	if s.deps.Env.Getenv("VROOLI_DESKTOP_MODE") == "true" {
		endpoint, _ := discovery.DesktopConnectorEndpoint(ctx)
		cfg.PromEndpoint = strings.TrimPrefix(endpoint, "http://")
		cfg.Mode = ModeRemote
		return cfg, nil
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
