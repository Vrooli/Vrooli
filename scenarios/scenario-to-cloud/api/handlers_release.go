package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"

	"github.com/gorilla/mux"

	"scenario-to-cloud/apierrors"
	"scenario-to-cloud/bundle"
	"scenario-to-cloud/internal/httputil"
	"scenario-to-cloud/release"
	"scenario-to-cloud/releasesvc"
)

func (s *Server) releaseService() (*releasesvc.Service, error) {
	if s == nil {
		return nil, apierrors.Internal("release service unavailable", nil)
	}
	return s.releaseSvc, s.releaseErr
}

// newDefaultReleaseService binds the repository root, the bundle store and
// the control-plane release authority (argv seam) as the production signer.
func newDefaultReleaseService() (*releasesvc.Service, error) {
	repoRoot, err := bundle.FindRepoRootFromCWD()
	if err != nil {
		return nil, err
	}
	storeDir, err := bundle.GetLocalBundlesDir()
	if err != nil {
		return nil, err
	}
	return releasesvc.New(releasesvc.Config{RepoRoot: repoRoot, StoreDir: storeDir, Signer: release.ArgvSigner{RepoRoot: repoRoot}}), nil
}

// registerReleaseRoutes mounts the REST release surface beside the Connect
// ReleasesService. Mount line for main.go setupRoutes:
//
//	s.registerReleaseRoutes(api)
func (s *Server) registerReleaseRoutes(api *mux.Router) {
	api.HandleFunc("/releases/build", s.handleBuildRelease).Methods("POST")
	api.HandleFunc("/releases/{digest}", s.handleGetRelease).Methods("GET")
	api.HandleFunc("/releases/{digest}/bundle", s.handleStreamReleaseBundle).Methods("GET")
	api.HandleFunc("/releases/{digest}/verify", s.handleVerifyRelease).Methods("POST")
	if svc, err := s.releaseService(); err == nil {
		path, handler := svc.Handler()
		s.router.PathPrefix(path).Handler(handler)
	}
}

// handleStreamReleaseBundle exposes only the bundle already attached to an
// immutable release. The final trailers are authoritative: a consumer must
// check X-Artifact-Verified after reading the complete body.
func (s *Server) handleStreamReleaseBundle(w http.ResponseWriter, r *http.Request) {
	svc, err := s.releaseService()
	if err != nil {
		apierrors.Write(w, apierrors.Internal("release service unavailable", err))
		return
	}
	digest := mux.Vars(r)["digest"]
	// Re-run the owner's full trust and archive checks immediately before
	// exposing the stored bytes. This endpoint never accepts a filesystem path.
	rel, err := svc.VerifiedBundle(r.Context(), digest)
	if err != nil {
		apierrors.Write(w, err)
		return
	}
	const maxStreamBytes int64 = 8 << 30
	expectedSize := rel.Inputs.Bundle.SizeBytes
	if expectedSize <= 0 || expectedSize > maxStreamBytes {
		apierrors.Write(w, apierrors.Newf(apierrors.CodeReleaseVerificationFailed, "release bundle size %d is outside the streaming bound", expectedSize))
		return
	}
	path := rel.BundlePath()
	f, err := os.Open(path)
	if err != nil {
		apierrors.Write(w, apierrors.Internal("open verified release bundle", err))
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != expectedSize {
		apierrors.Write(w, apierrors.New(apierrors.CodeReleaseVerificationFailed, "stored release bundle size changed after verification"))
		return
	}

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="bundle.tar.gz"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Artifact-Expected-Size-Bytes", fmt.Sprint(expectedSize))
	w.Header().Set("X-Release-Digest", rel.Digest)
	w.Header().Set("X-Source-Commit", rel.Inputs.Source.Commit)
	w.Header().Set("X-Source-Snapshot", rel.Inputs.Source.Snapshot)
	w.Header().Set("X-Source-Content-Manifest-SHA256", rel.Inputs.Source.ContentManifestSHA256)
	w.Header().Set("X-Source-Dirty", fmt.Sprint(rel.Inputs.Source.Dirty))
	w.Header().Set("Trailer", "X-Artifact-SHA256, X-Artifact-Size-Bytes, X-Artifact-Verified, X-Artifact-Verification-Error")
	w.WriteHeader(http.StatusOK)
	h := sha256.New()
	n, copyErr := io.CopyN(io.MultiWriter(w, h), f, expectedSize)
	verified := copyErr == nil && n == expectedSize && hex.EncodeToString(h.Sum(nil)) == rel.Manifest.BundleSHA256
	if verified {
		// Reject a file that grew between stat and the bounded copy.
		var extra [1]byte
		_, extraErr := f.Read(extra[:])
		verified = extraErr == io.EOF
	}
	w.Header().Set("X-Artifact-SHA256", hex.EncodeToString(h.Sum(nil)))
	w.Header().Set("X-Artifact-Size-Bytes", fmt.Sprint(n))
	w.Header().Set("X-Artifact-Verified", fmt.Sprint(verified))
	if !verified {
		reason := "streamed bytes did not match the immutable release identity"
		if copyErr != nil {
			reason = copyErr.Error()
		}
		w.Header().Set("X-Artifact-Verification-Error", reason)
	}
}

func (s *Server) handleBuildRelease(w http.ResponseWriter, r *http.Request) {
	svc, err := s.releaseService()
	if err != nil {
		apierrors.Write(w, apierrors.Internal("release service unavailable", err))
		return
	}
	var req releasesvc.BuildRequest
	if !httputil.DecodeRequestBody(w, r, &req) {
		return
	}
	rel, err := svc.Build(r.Context(), req)
	if err != nil {
		apierrors.Write(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"schema_version": releasesvc.SchemaVersion, "release": rel})
}

func (s *Server) handleGetRelease(w http.ResponseWriter, r *http.Request) {
	svc, err := s.releaseService()
	if err != nil {
		apierrors.Write(w, apierrors.Internal("release service unavailable", err))
		return
	}
	rel, err := svc.Get(mux.Vars(r)["digest"])
	if err != nil {
		apierrors.Write(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"schema_version": releasesvc.SchemaVersion, "release": rel})
}

func (s *Server) handleVerifyRelease(w http.ResponseWriter, r *http.Request) {
	svc, err := s.releaseService()
	if err != nil {
		apierrors.Write(w, apierrors.Internal("release service unavailable", err))
		return
	}
	var req releasesvc.VerifyRequest
	if r.ContentLength != 0 && !httputil.DecodeRequestBody(w, r, &req) {
		return
	}
	report, err := svc.Verify(r.Context(), mux.Vars(r)["digest"], req)
	if err != nil {
		if typed := apierrors.As(err); typed != nil {
			err = typed.WithDetail("report", report)
		}
		apierrors.Write(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"schema_version": releasesvc.SchemaVersion, "report": report})
}
