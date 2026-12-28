package delivery

import (
	"context"
	"net/http"
	"strings"

	component "github.com/vrooli/vrooli/packages/desktop-component"
	internal "landing-page-business-suite-api/internal/delivery"
)

// ComponentRegistrationDependencies expose only the identity lookup and the two
// writes needed after a release-authority-signed package is uploaded: a
// component becomes an asset, a whole app becomes a release.
type ComponentRegistrationDependencies struct {
	BundleKey   func() string
	GetArtifact func(context.Context, string, int64) (*internal.Artifact, error)
	UpsertAsset func(context.Context, internal.Asset) (*internal.Asset, error)
	// SaveAppRelease keeps a whole app's release for the list of apps.
	SaveAppRelease func(context.Context, string, int64, component.SignedEntry) error
	DecodeJSON     func(http.ResponseWriter, *http.Request, any) bool
	WriteError     func(http.ResponseWriter, int, string, string)
	WriteData      func(http.ResponseWriter, any)
}

type registerComponentRequest struct {
	ArtifactID int64                 `json:"artifact_id"`
	Platform   string                `json:"platform"`
	Entry      component.SignedEntry `json:"entry"`
}

// RegisterComponent associates an already committed artifact with its signed
// public metadata. LPBS stores and serves the signature; it never signs it.
func RegisterComponent(deps ComponentRegistrationDependencies) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			deps.WriteError(w, http.StatusMethodNotAllowed, "POST required", "method_not_allowed")
			return
		}
		if !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
			deps.WriteError(w, http.StatusUnsupportedMediaType, "application/json required", "validation")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
		var payload registerComponentRequest
		if !deps.DecodeJSON(w, r, &payload) {
			return
		}
		entry := payload.Entry.Entry
		if _, err := entry.CanonicalBytes(); err != nil {
			deps.WriteError(w, http.StatusBadRequest, "invalid component entry", "validation")
			return
		}
		if payload.ArtifactID <= 0 || strings.TrimSpace(payload.Platform) == "" {
			deps.WriteError(w, http.StatusBadRequest, "artifact_id and platform are required", "validation")
			return
		}
		if deps.GetArtifact == nil || deps.UpsertAsset == nil || deps.SaveAppRelease == nil {
			deps.WriteError(w, http.StatusServiceUnavailable, "component registration service unavailable", "unavailable")
			return
		}
		artifact, err := deps.GetArtifact(r.Context(), deps.BundleKey(), payload.ArtifactID)
		if err != nil || artifact == nil {
			deps.WriteError(w, http.StatusNotFound, "committed component artifact not found", "not_found")
			return
		}
		artifactOS, artifactArch, artifactTargetErr := internal.NormalizeCatalogPlatform(payload.Platform)
		storedPlatform, _, storedPlatformErr := internal.NormalizeCatalogPlatform(artifact.Platform)
		storedArch, _ := artifact.Metadata["architecture"].(string)
		if artifact.BundleKey != deps.BundleKey() || artifact.AppKey != entry.ID || artifact.ReleaseVersion != entry.Version || artifact.SHA256 != entry.SHA256 || artifact.SizeBytes != entry.Size {
			deps.WriteError(w, http.StatusConflict, "component entry does not match committed artifact", "artifact_identity_mismatch")
			return
		}
		entryOS := entry.OS
		if entryOS == "darwin" {
			entryOS = "mac"
		}
		if artifactTargetErr != nil || storedPlatformErr != nil || storedPlatform != artifactOS || storedArch != artifactArch || artifact.ContentType != "application/gzip" || entryOS != artifactOS || entry.Arch != artifactArch {
			deps.WriteError(w, http.StatusConflict, "component artifact platform or content type mismatch", "artifact_identity_mismatch")
			return
		}
		if entry.Kind == component.KindApp {
			if err := deps.SaveAppRelease(r.Context(), deps.BundleKey(), payload.ArtifactID, payload.Entry); err != nil {
				deps.WriteError(w, http.StatusConflict, "app release could not be saved: "+err.Error(), "catalog")
				return
			}
			deps.WriteData(w, map[string]any{"artifact_id": payload.ArtifactID, "sha256": entry.SHA256, "size": entry.Size})
			return
		}
		asset := internal.Asset{
			BundleKey: deps.BundleKey(), AppKey: entry.ID, Platform: artifactOS,
			VariantKey:     "component-" + entry.OS + "-" + entry.Arch,
			ArtifactSource: "managed", ArtifactID: &payload.ArtifactID,
			ReleaseVersion: entry.Version, Checksum: entry.SHA256,
			RequiresEntitlement: false,
			Metadata:            map[string]interface{}{"kind": "component", "component": payload.Entry},
		}
		if _, err := deps.UpsertAsset(r.Context(), asset); err != nil {
			deps.WriteError(w, http.StatusInternalServerError, "component catalog registration failed", "catalog")
			return
		}
		deps.WriteData(w, map[string]any{"artifact_id": payload.ArtifactID, "sha256": entry.SHA256, "size": entry.Size})
	}
}
