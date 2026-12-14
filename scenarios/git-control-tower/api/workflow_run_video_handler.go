package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gorilla/mux"

	"github.com/vrooli/api-core/discovery"
)

type artifactResponseWriter struct {
	http.ResponseWriter
	started bool
}

func (w *artifactResponseWriter) WriteHeader(status int) {
	w.started = true
	w.ResponseWriter.WriteHeader(status)
}

func (w *artifactResponseWriter) Write(p []byte) (int, error) {
	if !w.started {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(p)
}

func (w *artifactResponseWriter) Flush() {
	w.started = true
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

// handleRunArtifact proxies any opaque Test Genie evidence artifact so the
// browser stays single-origin. It forwards the Range
// header so the <video> element can seek, and copies the streaming-relevant
// response headers back. Structured metadata comes from EvidenceService; this
// is only the authorized byte side.
func (s *Server) handleRunArtifact(w http.ResponseWriter, r *http.Request) {
	runID := strings.TrimSpace(mux.Vars(r)["runId"])
	scenario := strings.TrimSpace(r.URL.Query().Get("scenario"))
	artifactID := strings.TrimSpace(mux.Vars(r)["artifactId"])
	if artifactID == "" {
		artifactID = strings.TrimSpace(r.URL.Query().Get("artifact_id"))
	}
	if scenario == "" || artifactID == "" {
		NewResponse(w).BadRequest("scenario and artifact_id are required")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()

	base, err := discovery.ResolveScenarioURLDefault(ctx, "test-genie")
	if err != nil {
		s.logf("WARN: resolve Test Genie for run artifact failed: %v", err)
		NewResponse(w).Error(http.StatusBadGateway, "test-genie is unavailable")
		return
	}

	route := fmt.Sprintf("/api/v1/scenarios/%s/runs/%s/artifacts/%s",
		url.PathEscape(scenario),
		url.PathEscape(runID),
		url.PathEscape(artifactID),
	)

	target, err := ownerEndpoint(base, route)
	if err != nil {
		NewResponse(w).BadRequest("invalid artifact location")
		return
	}
	tracked := &artifactResponseWriter{ResponseWriter: w}
	if err := proxyRunArtifact(ctx, tracked, r, s.httpDoer, target); err != nil {
		s.logf("WARN: workflow video artifact proxy failed: %v", err)
		if !tracked.started {
			NewResponse(w).Error(http.StatusBadGateway, "failed to fetch video artifact")
		}
	}
}

func proxyRunArtifact(ctx context.Context, w http.ResponseWriter, r *http.Request, doer HTTPDoer, target string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil) // #nosec G704 -- The handler constructs target from Test Genie discovery and a validated route.
	if err != nil {
		return err
	}
	if rng := r.Header.Get("Range"); rng != "" {
		req.Header.Set("Range", rng)
	}

	if doer == nil {
		doer = ownerHTTPClient(60 * time.Second)
	}
	resp, err := doer.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	for _, h := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "Cache-Control", "Last-Modified", "ETag"} {
		if v := resp.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
	return nil
}
