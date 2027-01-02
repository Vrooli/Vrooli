package artifactcustody

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

const ReadCapability = "scenario-to-desktop:read"

// RegisterReadRoute mounts an authenticated, read-only endpoint for finalized
// candidate bytes. The authenticator middleware is scoped to this route so
// unrelated legacy S2D APIs keep their current auth behavior.
func RegisterReadRoute(router *mux.Router, store *Store, middleware func(http.Handler) http.Handler) {
	router.Handle("/api/v1/release-artifacts/{objectID}", middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if _, err := authn.RequireCapability(r.Context(), ReadCapability); err != nil {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		objectID := strings.TrimSpace(mux.Vars(r)["objectID"])
		lease, err := store.PinObject(objectID, 2*time.Hour)
		if err != nil {
			http.Error(w, "artifact unavailable", http.StatusNotFound)
			return
		}
		defer store.Release(lease.ID)
		reader, ref, err := store.Open(objectID)
		if err != nil {
			http.Error(w, "artifact unavailable", http.StatusNotFound)
			return
		}
		defer reader.Close()
		if ref.Prebuild != nil && ref.Qualification.CandidateID == "" {
			http.Error(w, "candidate has not been finalized", http.StatusConflict)
			return
		}
		qualified := ref.Qualification
		if ref.Prebuild != nil {
			qualified.Package = ref.readPackage()
			if qualified.Package.Validate(qualified.Target) != nil {
				http.Error(w, "candidate metadata is incomplete", http.StatusConflict)
				return
			}
		}
		identity, err := json.Marshal(qualified)
		if err != nil {
			http.Error(w, "artifact metadata unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", stringInt64(ref.Size))
		w.Header().Set("X-Vrooli-Artifact-SHA256", ref.SHA256)
		w.Header().Set("X-Vrooli-Artifact-Qualification", base64.RawURLEncoding.EncodeToString(identity))
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = io.Copy(w, reader)
	}))).Methods(http.MethodGet)
}

func stringInt64(v int64) string {
	return strconv.FormatInt(v, 10)
}

// The response projects verified custody metadata. It never accepts package
// fields from the reader, the build host or the selected download filename.
func (r ArtifactRef) readPackage() *deliveryramp.CustodyPackage {
	p := r.Prebuild
	if p == nil || len(p.Targets) != 1 {
		return nil
	}
	t := p.Targets[0]
	inputs := p.SourceBuildIdentity.BuildInputs
	return &deliveryramp.CustodyPackage{
		ObjectID: r.ObjectID, SourceReleaseDigest: r.SourceReleaseDigest, ArtifactDigest: r.SHA256,
		Platform: t.Platform, Architecture: t.Architecture, Format: t.Format, InstallationScopes: p.InstallationScopes,
		SizeBytes: r.Size, SignerRef: r.SignerRef, SignatureDigest: r.SignatureDigest,
		PayloadDigest: inputs["windows.payload_sha256"], InventoryDigest: inputs["windows.inventory_sha256"],
	}
}
