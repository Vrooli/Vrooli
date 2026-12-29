// Package delivery owns update-feed HTTP transport. Domain persistence and
// policy live in internal/delivery; this package translates HTTP concerns only.
package delivery

import (
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/vrooli/api-core/desktopupdate"
	internal "landing-page-business-suite-api/internal/delivery"
)

type UpdateAppLookup interface {
	GetApp(bundleKey, appKey string) (*internal.App, error)
}

type UpdateAssetLookup interface {
	GetAssetByVariant(bundleKey, appKey, platform, variantKey string) (*internal.Asset, error)
}

type UpdateArtifactResolver interface {
	GetArtifact(context.Context, string, int64) (*internal.Artifact, error)
	GetCurrentArtifactByFilename(context.Context, string, string, string, string) (*internal.Artifact, error)
	PresignGetArtifact(context.Context, string, internal.Artifact) (string, error)
}

type UpdateVerifier interface {
	GetArtifact(context.Context, string, int64) (*internal.Artifact, error)
	PresignGetArtifact(context.Context, string, internal.Artifact) (string, error)
	HeadArtifact(context.Context, string, internal.Artifact) error
	ReadArtifact(context.Context, string, internal.Artifact) (io.ReadCloser, int64, string, error)
}

type UpdateChannelLookup interface {
	ListChannels(bundleKey, appKey string) ([]internal.ChannelInfo, error)
}

type UpdateChannelHaltLookup interface {
	IsChannelHalted(bundleKey, appKey, variantKey string) (bool, error)
}

type UpdatePolicyLookup interface {
	GetApp(bundleKey, appKey string) (*internal.App, error)
	UpdateAppPolicy(bundleKey, appKey string, policy internal.UpdatePolicy) error
}

// UpdateDependencies holds the small edge adapters required to keep the
// delivery transport independent from the API root's mux and response package.
type UpdateDependencies struct {
	Trials          TrialStore
	BundleKey       func() string
	PathParam       func(*http.Request, string) (string, bool)
	WriteError      func(http.ResponseWriter, int, string, string)
	WriteData       func(http.ResponseWriter, any)
	DecodeJSON      func(http.ResponseWriter, *http.Request, any) bool
	AuthorizeUpdate func(context.Context, *internal.Asset) error
	RecordEvent     func(context.Context, string, string, string, string) error
}

func (d UpdateDependencies) appKey(r *http.Request) (string, bool) { return d.PathParam(r, "app_key") }

func RequireUpdateAPIKey(deps UpdateDependencies, apps UpdateAppLookup) func(http.HandlerFunc) http.HandlerFunc {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			appKey, ok := deps.appKey(r)
			if !ok || appKey == "" {
				deps.WriteError(w, http.StatusBadRequest, "app_key is required", "validation")
				return
			}
			app, err := apps.GetApp(deps.BundleKey(), appKey)
			if err != nil {
				if errors.Is(err, internal.ErrAppNotFound) {
					deps.WriteError(w, http.StatusNotFound, "app not found", "not_found")
					return
				}
				deps.WriteError(w, http.StatusInternalServerError, "failed to look up app", "server_error")
				return
			}
			if app.UpdateAPIKey != "" {
				provided := strings.TrimSpace(r.Header.Get("X-Update-Key"))
				if provided == "" || subtle.ConstantTimeCompare([]byte(provided), []byte(app.UpdateAPIKey)) != 1 {
					deps.WriteError(w, http.StatusForbidden, "invalid or missing update API key", "forbidden")
					return
				}
			}
			next(w, r)
		}
	}
}

func UpdateFile(deps UpdateDependencies, assets UpdateAssetLookup, artifacts UpdateArtifactResolver) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		appKey, _ := deps.appKey(r)
		channel, ok := deps.PathParam(r, "channel")
		if !ok || channel == "" {
			deps.WriteError(w, http.StatusBadRequest, "channel is required", "validation")
			return
		}
		file, ok := deps.PathParam(r, "file")
		if !ok || file == "" {
			deps.WriteError(w, http.StatusBadRequest, "file is required", "validation")
			return
		}
		bundleKey, variantKey := deps.BundleKey(), ChannelToVariantKey(channel)
		if halted, err := channelHalted(assets, bundleKey, appKey, variantKey); err != nil {
			deps.WriteError(w, http.StatusInternalServerError, "failed to read channel halt state", "server_error")
			return
		} else if halted {
			deps.WriteError(w, http.StatusGone, "channel is halted; no new offers are available", "channel_halted")
			return
		}
		if isLinuxProofRequest(file) {
			serveLinuxUpdateProof(w, r, deps, assets, artifacts, bundleKey, appKey, channel, variantKey, file)
			return
		}
		if platform := ManifestFilenameToPlatform(file); platform != "" {
			asset, err := assets.GetAssetByVariant(bundleKey, appKey, platform, variantKey)
			if err != nil {
				if errors.Is(err, internal.ErrAssetNotFound) {
					deps.WriteError(w, http.StatusNotFound, "no asset found for platform/channel", "not_found")
				} else {
					deps.WriteError(w, http.StatusInternalServerError, "failed to look up asset", "server_error")
				}
				return
			}
			if asset.ArtifactID == nil {
				deps.WriteError(w, http.StatusNotFound, "no managed artifact linked", "not_found")
				return
			}
			artifact, err := artifacts.GetArtifact(r.Context(), bundleKey, *asset.ArtifactID)
			if err != nil || artifact == nil {
				deps.WriteError(w, http.StatusNotFound, "artifact not found", "not_found")
				return
			}
			if platform == "windows" || artifact.Platform == "windows" {
				if platform != "windows" || artifact.Platform != "windows" {
					deps.WriteError(w, 409, "update target does not match this installer", "target_mismatch")
					return
				}
				if _, err := artifact.WindowsOffer(asset, bundleKey, appKey, channel, platform); err != nil {
					deps.WriteError(w, 409, "Windows release evidence is missing or stale", "release_mismatch")
					return
				}
			}
			if artifact.SHA512 == "" {
				deps.WriteError(w, http.StatusNotFound, "artifact missing sha512 — re-upload with SHA512", "not_found")
				return
			}
			if deps.RecordEvent != nil {
				if err := deps.RecordEvent(r.Context(), bundleKey, appKey, platform, "update_check"); err != nil {
					deps.WriteError(w, http.StatusInternalServerError, "Update check could not be recorded", "server_error")
					return
				}
			}
			notes := asset.ReleaseNotes
			var trialID int64
			if platform == "linux" && channel == "stable" {
				candidate, offer, lookupErr := trialArtifact(r, deps, artifacts, appKey, internal.TrialVisit{Event: "offer"})
				if lookupErr != nil {
					deps.WriteError(w, 503, "Trial state unavailable.", "server_error")
					return
				}
				if offer != nil {
					artifact = candidate
					notes = offer.Notes
					trialID = offer.ID
				}
			}
			body, err := buildManifest(artifact, notes, trialID, channel, appKey)
			if err != nil {
				deps.WriteError(w, http.StatusInternalServerError, "cannot encode update manifest", "server_error")
				return
			}
			w.Header().Set("Content-Type", "application/x-yaml")
			w.Header().Set("Cache-Control", "private, no-store")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(body)
			return
		}
		artifact, asset, err := downloadTarget(r, deps, assets, artifacts, appKey, channel, variantKey, file)
		if err != nil {
			deps.WriteError(w, 404, "installer is no longer current", "not_found")
			return
		}
		if artifact.Platform == "windows" || asset.Platform == "windows" {
			if _, err := artifact.WindowsOffer(asset, bundleKey, appKey, channel, "windows"); err != nil || artifact.OriginalFilename != file {
				deps.WriteError(w, 409, "Windows offer is no longer current", "release_mismatch")
				return
			}
		}
		if asset.RequiresEntitlement {
			if deps.AuthorizeUpdate == nil {
				deps.WriteError(w, http.StatusServiceUnavailable, "entitlement check unavailable", "server_error")
				return
			}
			if err := deps.AuthorizeUpdate(r.Context(), asset); err != nil {
				switch {
				case errors.Is(err, internal.ErrIdentityRequired):
					deps.WriteError(w, http.StatusUnauthorized, "sign in to download", "unauthorized")
				case errors.Is(err, internal.ErrRequiresActiveSubscription):
					deps.WriteError(w, http.StatusForbidden, "active subscription required", "forbidden")
				default:
					deps.WriteError(w, http.StatusServiceUnavailable, "entitlement check unavailable", "server_error")
				}
				return
			}
		}
		signedURL, err := artifacts.PresignGetArtifact(r.Context(), bundleKey, *artifact)
		if err != nil {
			deps.WriteError(w, http.StatusInternalServerError, "failed to generate download URL", "server_error")
			return
		}
		if err := validateDownloadRedirect(signedURL); err != nil {
			deps.WriteError(w, http.StatusInternalServerError, "generated download URL is unsafe", "server_error")
			return
		}
		// The redirect contains a short-lived provider URL. Do not let an
		// intermediary cache that credential-bearing location after expiry.
		w.Header().Set("Cache-Control", "no-store")
		if deps.RecordEvent != nil {
			if err := deps.RecordEvent(r.Context(), bundleKey, appKey, artifact.Platform, "update_download"); err != nil {
				deps.WriteError(w, http.StatusInternalServerError, "Update download could not be recorded", "server_error")
				return
			}
		}
		http.Redirect(w, r, signedURL, http.StatusFound)
	}
}

func validateDownloadRedirect(raw string) error {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.Fragment != "" {
		return errors.New("download redirect must be an absolute URL without userinfo")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return errors.New("download redirect must use http or https")
	}
	return nil
}

func ChannelDiscovery(deps UpdateDependencies, channels UpdateChannelLookup) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		appKey, _ := deps.appKey(r)
		result, err := channels.ListChannels(deps.BundleKey(), appKey)
		if err != nil {
			deps.WriteError(w, http.StatusInternalServerError, "failed to list channels", "server_error")
			return
		}
		deps.WriteData(w, result)
	}
}

func VerifyUpdate(deps UpdateDependencies, assets UpdateAssetLookup, artifacts UpdateVerifier) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		appKey, _ := deps.appKey(r)
		channel, platform, expectedVersion := r.URL.Query().Get("channel"), r.URL.Query().Get("platform"), r.URL.Query().Get("expected_version")
		expectedSHA512 := strings.TrimSpace(r.URL.Query().Get("expected_sha512"))
		if channel == "" || platform == "" || expectedVersion == "" || expectedSHA512 == "" {
			deps.WriteError(w, http.StatusBadRequest, "channel, platform, expected_version, and expected_sha512 are required", "validation")
			return
		}
		bundleKey := deps.BundleKey()
		if halted, err := channelHalted(assets, bundleKey, appKey, ChannelToVariantKey(channel)); err != nil {
			deps.WriteError(w, http.StatusInternalServerError, "failed to read channel halt state", "server_error")
			return
		} else if halted {
			deps.WriteError(w, http.StatusGone, "channel is halted; no new offers are available", "channel_halted")
			return
		}
		asset, err := assets.GetAssetByVariant(bundleKey, appKey, platform, ChannelToVariantKey(channel))
		if err != nil {
			if errors.Is(err, internal.ErrAssetNotFound) {
				deps.WriteError(w, http.StatusNotFound, "no asset found for platform/channel", "not_found")
			} else {
				deps.WriteError(w, http.StatusInternalServerError, "failed to look up asset", "server_error")
			}
			return
		}
		if asset.ArtifactID == nil {
			deps.WriteError(w, http.StatusNotFound, "no managed artifact linked", "not_found")
			return
		}
		artifact, err := artifacts.GetArtifact(r.Context(), bundleKey, *asset.ArtifactID)
		if err != nil || artifact == nil {
			deps.WriteError(w, http.StatusNotFound, "artifact not found", "not_found")
			return
		}
		expectedWindows := r.URL.Query().Get("expected_windows_package_digest")
		osPlatform, _, _ := internal.NormalizeCatalogPlatform(platform)
		verifiedWindows := ""
		if osPlatform == "windows" || artifact.Platform == "windows" || expectedWindows != "" {
			receipt, err := artifact.WindowsOffer(asset, bundleKey, appKey, channel, platform)
			if err != nil || osPlatform != "windows" {
				deps.WriteError(w, 409, "Windows deployment differs from the current offer", "release_mismatch")
				return
			}
			verifiedWindows, err = receipt.Digest()
			if err != nil || verifiedWindows != expectedWindows {
				deps.WriteError(w, 409, "Windows verification requires the approved package digest", "release_mismatch")
				return
			}
		}
		versionMatch := artifact.ReleaseVersion == expectedVersion
		metadataSHA512Match := digestMatches(artifact.SHA512, expectedSHA512)
		resp := map[string]any{
			"app_key":          appKey,
			"channel":          channel,
			"platform":         platform,
			"expected_version": expectedVersion,
			"match":            versionMatch && artifact.SHA512 != "" && metadataSHA512Match,
			"actual_version":   artifact.ReleaseVersion, "actual_sha512": artifact.SHA512,
			"sha512_match": metadataSHA512Match,
		}
		if verifiedWindows != "" {
			resp[desktopupdate.WindowsDigest] = verifiedWindows
		}
		if architecture, _ := artifact.Metadata["architecture"].(string); strings.TrimSpace(architecture) != "" {
			resp["architecture"] = strings.TrimSpace(architecture)
		}
		if r.URL.Query().Get("deep") == "true" {
			artifactAccessible := artifacts.HeadArtifact(r.Context(), bundleKey, *artifact) == nil
			resp["artifact_accessible"] = artifactAccessible
			signedURL, err := artifacts.PresignGetArtifact(r.Context(), bundleKey, *artifact)
			presignValid := err == nil && validateDownloadRedirect(signedURL) == nil
			resp["presign_valid"] = presignValid

			bytesVerified, actualSize, actualSHA512 := false, int64(0), ""
			if artifactAccessible && presignValid {
				body, declaredSize, _, readErr := artifacts.ReadArtifact(r.Context(), bundleKey, *artifact)
				if body != nil {
					if readErr == nil {
						var installer string
						if verifiedWindows != "" {
							installer = artifact.SHA256
						}
						actualSize, actualSHA512, readErr = digestArtifact(body, declaredSize, artifact.SizeBytes, installer)
						bytesVerified = readErr == nil && digestMatches(actualSHA512, artifact.SHA512) &&
							(artifact.SizeBytes <= 0 || actualSize == artifact.SizeBytes)
					} else {
						_ = body.Close()
					}
				}
			}
			resp["bytes_verified"] = bytesVerified
			resp["actual_size_bytes"] = actualSize
			resp["actual_sha512"] = actualSHA512
			sha512Match := bytesVerified && digestMatches(actualSHA512, expectedSHA512)
			resp["sha512_match"] = sha512Match
			resp["match"] = versionMatch && artifact.SHA512 != "" && sha512Match
		}
		deps.WriteData(w, resp)
	}
}

func channelHalted(value interface{}, bundleKey, appKey, variantKey string) (bool, error) {
	lookup, ok := value.(UpdateChannelHaltLookup)
	if !ok {
		return false, nil
	}
	return lookup.IsChannelHalted(bundleKey, appKey, variantKey)
}

func digestArtifact(body io.ReadCloser, declaredSize, expectedSize int64, installerSHA256 string) (int64, string, error) {
	defer body.Close()
	hash := sha512.New()
	var source io.Reader = body
	if expectedSize > 0 && expectedSize < 1<<62 {
		source = io.LimitReader(body, expectedSize+1)
	}
	installer := sha256.New()
	var output io.Writer = hash
	if installerSHA256 != "" {
		output = io.MultiWriter(hash, installer)
	}
	count, err := io.Copy(output, source)
	if err != nil {
		return count, "", err
	}
	if installerSHA256 != "" && hex.EncodeToString(installer.Sum(nil)) != installerSHA256 {
		return count, "", errors.New("stored Windows installer differs from its approved bytes")
	}
	if declaredSize > 0 && count != declaredSize {
		return count, "", errors.New("artifact byte count differs from provider content length")
	}
	return count, base64.StdEncoding.EncodeToString(hash.Sum(nil)), nil
}

func digestMatches(actual, expected string) bool {
	actual = strings.TrimSpace(strings.TrimPrefix(actual, "sha512:"))
	expected = strings.TrimSpace(strings.TrimPrefix(expected, "sha512:"))
	if actual == "" || expected == "" {
		return false
	}
	if subtle.ConstantTimeCompare([]byte(actual), []byte(expected)) == 1 {
		return true
	}
	actualBytes, actualErr := decodeDigest(actual)
	expectedBytes, expectedErr := decodeDigest(expected)
	if actualErr == nil && expectedErr == nil {
		return subtle.ConstantTimeCompare(actualBytes, expectedBytes) == 1
	}
	return false
}

func decodeDigest(value string) ([]byte, error) {
	if len(value) == 128 {
		return hex.DecodeString(value)
	}
	if decoded, err := base64.StdEncoding.DecodeString(value); err == nil {
		return decoded, nil
	}
	return hex.DecodeString(value)
}

func GetUpdatePolicy(deps UpdateDependencies, apps UpdatePolicyLookup) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		appKey, ok := deps.appKey(r)
		if !ok || appKey == "" {
			deps.WriteError(w, http.StatusBadRequest, "app_key is required", "validation")
			return
		}
		app, err := apps.GetApp(deps.BundleKey(), appKey)
		if err != nil {
			if errors.Is(err, internal.ErrAppNotFound) {
				deps.WriteError(w, http.StatusNotFound, "app not found", "not_found")
			} else {
				deps.WriteError(w, http.StatusInternalServerError, "failed to look up app", "server_error")
			}
			return
		}
		deps.WriteData(w, app.UpdatePolicy)
	}
}

func PutUpdatePolicy(deps UpdateDependencies, apps UpdatePolicyLookup) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		appKey, ok := deps.appKey(r)
		if !ok || appKey == "" {
			deps.WriteError(w, http.StatusBadRequest, "app_key is required", "validation")
			return
		}
		var policy internal.UpdatePolicy
		if !deps.DecodeJSON(w, r, &policy) {
			return
		}
		if policy.CheckIntervalHours < 1 {
			deps.WriteError(w, http.StatusBadRequest, "check_interval_hours must be >= 1", "validation")
			return
		}
		if !map[string]bool{"optional": true, "recommended": true, "mandatory": true}[policy.UpdateMode] {
			deps.WriteError(w, http.StatusBadRequest, "update_mode must be optional, recommended, or mandatory", "validation")
			return
		}
		if err := apps.UpdateAppPolicy(deps.BundleKey(), appKey, policy); err != nil {
			if errors.Is(err, internal.ErrAppNotFound) {
				deps.WriteError(w, http.StatusNotFound, "app not found", "not_found")
			} else {
				deps.WriteError(w, http.StatusInternalServerError, "failed to update policy", "server_error")
			}
			return
		}
		deps.WriteData(w, policy)
	}
}
