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
		http.Error(w, "scenario and artifact_id are required", http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()

	base, err := discovery.ResolveScenarioURLDefault(ctx, "test-genie")
	if err != nil {
		http.Error(w, fmt.Sprintf("resolve test-genie: %v", err), http.StatusBadGateway)
		return
	}

	route := fmt.Sprintf("/api/v1/scenarios/%s/runs/%s/artifacts/%s",
		url.PathEscape(scenario),
		url.PathEscape(runID),
		url.PathEscape(artifactID),
	)

	target, err := ownerEndpoint(base, route)
	if err != nil {
		http.Error(w, "invalid artifact location", http.StatusBadRequest)
		return
	}
	if err := proxyRunArtifact(ctx, w, r, s.httpDoer, target); err != nil {
		http.Error(w, fmt.Sprintf("fetch video: %v", err), http.StatusBadGateway)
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
