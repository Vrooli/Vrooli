// Package delivery owns entitlement-gating policy for paid delivery assets.
package delivery

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
)

var (
	ErrAppKeyRequired             = errors.New("download app key is required")
	ErrPlatformRequired           = errors.New("platform is required")
	ErrIdentityRequired           = errors.New("user identity required for gated downloads")
	ErrRequiresActiveSubscription = errors.New("active subscription required for downloads")
	ErrEntitlementsUnavailable    = errors.New("entitlements unavailable")
	ErrAssetSelectorUnavailable   = errors.New("exact asset selector unavailable")
)

// EntitlementLookup resolves the current subscription status for a caller.
//
// seam: EntitlementLookup
type EntitlementLookup interface {
	GetStatus(userIdentity string) (string, error)
}

// AssetLookup retrieves a catalog asset by its stable delivery identity.
//
// seam: AssetLookup
type AssetLookup interface {
	GetAsset(bundleKey, appKey, platform string) (*Asset, error)
}

// ContextAssetLookup is the request-aware legacy selector. Production
// composition implements it with a routed store; test doubles may continue to
// implement AssetLookup for context-free unit tests.
type ContextAssetLookup interface {
	GetAssetContext(context.Context, string, string, string) (*Asset, error)
}

// ContextAssetSelector resolves one exact delivery-catalog row. The ID is the
// download_assets.id, never the managed artifact ID. Implementations must
// constrain the lookup by bundle, app, and platform as well as this ID.
type ContextAssetSelector interface {
	GetAssetByIDContext(context.Context, string, string, string, int64) (*Asset, error)
}

// EntitlementStatusProvider resolves subscription status while preserving the
// request context at the commerce boundary.
//
// seam: EntitlementStatusProvider
type EntitlementStatusProvider interface {
	GetEntitlementStatus(context.Context, string) (string, error)
}

// DownloadAuthorizer coordinates catalog lookup with entitlement-gating
// policy. It belongs to delivery because it returns delivery assets and does
// not expose any commerce payloads to transport code.
type DownloadAuthorizer struct {
	downloads    AssetLookup
	entitlements EntitlementStatusProvider
	bundleKey    string
}

// NewDownloadAuthorizer wires the dependencies required for gated delivery.
func NewDownloadAuthorizer(downloads AssetLookup, entitlements EntitlementStatusProvider, bundleKey string) *DownloadAuthorizer {
	return &DownloadAuthorizer{downloads: downloads, entitlements: entitlements, bundleKey: bundleKey}
}

// A withdrawn installer is outside the public catalog. Both the retained
// offer and a subscription predating its withdrawal must be proven.
type withdrawnCatalog interface {
	withdrawnAsset(context.Context, string, string, string, int64) (*Asset, time.Time, error)
}

type priorBuyer interface {
	SubscribedBefore(context.Context, string, string, time.Time) (bool, error)
}

func (a *DownloadAuthorizer) priorPurchase(ctx context.Context, app, platform, user string, id int64) (*Asset, error) {
	catalog, ok := a.downloads.(withdrawnCatalog)
	buyer, configured := a.entitlements.(priorBuyer)
	if !ok || !configured || strings.TrimSpace(user) == "" {
		return nil, ErrAssetNotFound
	}
	asset, cutoff, err := catalog.withdrawnAsset(ctx, a.bundleKey, app, platform, id)
	if err != nil {
		return nil, err
	}
	allowed, err := buyer.SubscribedBefore(ctx, user, a.bundleKey, cutoff)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, ErrAssetNotFound
	}
	return asset, nil
}

// Authorize validates a request and returns its resolved delivery asset.
func (a *DownloadAuthorizer) Authorize(ctx context.Context, appKey, platform, userIdentity string) (*Asset, error) {
	trimmedApp := strings.TrimSpace(appKey)
	if trimmedApp == "" {
		// Preserve the established catalog-facing contract: callers see a
		// missing application rather than a lower-level validation detail.
		return nil, ErrAppNotFound
	}
	trimmedPlatform := strings.TrimSpace(platform)
	if trimmedPlatform == "" {
		return nil, ErrPlatformRequired
	}
	var asset *Asset
	var err error
	if contextLookup, ok := a.downloads.(ContextAssetLookup); ok {
		asset, err = contextLookup.GetAssetContext(ctx, a.bundleKey, trimmedApp, trimmedPlatform)
	} else if database.IsTestMode(ctx) {
		// A routed test request must never fall back to the context-free
		// catalog method: that method is allowed to read primary storage.
		return nil, fmt.Errorf("resolve request-routed asset: %w", ErrRequestStorageLeaseUnavailable)
	} else {
		// Preserve the legacy non-routed compatibility contract for callers
		// that have not adopted ContextAssetLookup yet.
		asset, err = a.downloads.GetAsset(a.bundleKey, trimmedApp, trimmedPlatform)
	}
	if errors.Is(err, ErrAssetNotFound) {
		asset, err = a.priorPurchase(ctx, trimmedApp, trimmedPlatform, userIdentity, 0)
	}
	if err != nil {
		return nil, err
	}
	return a.AuthorizeAsset(ctx, asset, trimmedApp, trimmedPlatform, userIdentity)
}

// AuthorizeSelected authorizes the exact catalog row requested by the caller.
// It deliberately has no fallback to the legacy platform-first lookup.
func (a *DownloadAuthorizer) AuthorizeSelected(ctx context.Context, appKey, platform, userIdentity string, assetID int64) (*Asset, error) {
	trimmedApp := strings.TrimSpace(appKey)
	if trimmedApp == "" {
		return nil, ErrAppNotFound
	}
	trimmedPlatform := strings.TrimSpace(platform)
	if trimmedPlatform == "" {
		return nil, ErrPlatformRequired
	}
	selector, ok := a.downloads.(ContextAssetSelector)
	if !ok {
		return nil, ErrAssetSelectorUnavailable
	}
	asset, err := selector.GetAssetByIDContext(ctx, a.bundleKey, trimmedApp, trimmedPlatform, assetID)
	if errors.Is(err, ErrAssetNotFound) && assetID > 0 {
		asset, err = a.priorPurchase(ctx, trimmedApp, trimmedPlatform, userIdentity, assetID)
	}
	if err != nil {
		return nil, err
	}
	if asset == nil || asset.ID != assetID || asset.BundleKey != a.bundleKey || asset.AppKey != trimmedApp || asset.Platform != trimmedPlatform {
		return nil, ErrAssetNotFound
	}
	return a.AuthorizeAsset(ctx, asset, trimmedApp, trimmedPlatform, userIdentity)
}

func (a *DownloadAuthorizer) AuthorizeAsset(ctx context.Context, asset *Asset, appKey, platform, userIdentity string) (*Asset, error) {
	if asset == nil {
		return nil, ErrAssetNotFound
	}
	if err := Authorize(Request{
		AppKey: appKey, Platform: platform, UserIdentity: userIdentity, RequiresEntitlement: asset.RequiresEntitlement,
	}, entitlementStatusLookup{ctx: ctx, provider: a.entitlements}); err != nil {
		return nil, err
	}
	return asset, nil
}

type entitlementStatusLookup struct {
	ctx      context.Context
	provider EntitlementStatusProvider
}

func (l entitlementStatusLookup) GetStatus(userIdentity string) (string, error) {
	if l.provider == nil {
		return "", ErrEntitlementsUnavailable
	}
	return l.provider.GetEntitlementStatus(l.ctx, userIdentity)
}

// Request is the normalized delivery-access decision input.
type Request struct {
	AppKey              string
	Platform            string
	UserIdentity        string
	RequiresEntitlement bool
}

// [REQ:DOWNLOAD-GATE] Authorize validates a delivery request and, when needed, requires an active
// or trialing subscription. Asset retrieval intentionally remains at the
// delivery composition boundary so this policy has no database dependency.
func Authorize(request Request, entitlements EntitlementLookup) error {
	if strings.TrimSpace(request.AppKey) == "" {
		return ErrAppKeyRequired
	}
	if strings.TrimSpace(request.Platform) == "" {
		return ErrPlatformRequired
	}
	if !request.RequiresEntitlement {
		return nil
	}
	identity := strings.TrimSpace(request.UserIdentity)
	if identity == "" {
		return ErrIdentityRequired
	}
	if entitlements == nil {
		return fmt.Errorf("retrieve entitlements: %w", ErrEntitlementsUnavailable)
	}
	status, err := entitlements.GetStatus(identity)
	if err != nil {
		return fmt.Errorf("retrieve entitlements: %w", err)
	}
	if status != "active" && status != "trialing" {
		return ErrRequiresActiveSubscription
	}
	return nil
}
