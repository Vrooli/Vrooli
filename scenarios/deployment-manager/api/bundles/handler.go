package bundles

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"deployment-manager/codesigning"
	"deployment-manager/codesigning/generation"
	"deployment-manager/profiles"
	"deployment-manager/secrets"
)

// ExportBundleRequest is the request body for bundle export endpoint.
type ExportBundleRequest struct {
	Scenario          string `json:"scenario"`
	Tier              string `json:"tier"`
	ArtifactTrustMode string `json:"artifact_trust_mode,omitempty"`
	ProfileID         string `json:"profile_id,omitempty"`
	IncludeSecrets    *bool  `json:"include_secrets,omitempty"`
	OutputDir         string `json:"output_dir,omitempty"`
	StageBundle       *bool  `json:"stage_bundle,omitempty"`
}

// ExportBundleResponse is the response for bundle export endpoint.
type ExportBundleResponse struct {
	Status       string   `json:"status"`
	Schema       string   `json:"schema"`
	Scenario     string   `json:"scenario"`
	Tier         string   `json:"tier"`
	Manifest     Manifest `json:"manifest"`
	Checksum     string   `json:"checksum"`
	GeneratedAt  string   `json:"generated_at"`
	ManifestPath string   `json:"manifest_path,omitempty"`
	OutputDir    string   `json:"output_dir,omitempty"`
}

type stageBundleResult struct {
	ManifestPath string
	Missing      []string
}

// PlanReader supplies the secret plan consumed by bundle export.
type PlanReader interface {
	FetchBundleSecrets(context.Context, string, string) ([]secrets.BundleSecret, error)
}
type Handler struct {
	secretsClient PlanReader
	profileRepo   profiles.Repository
	signingRepo   codesigning.Repository
	signingGen    generation.Generator
	// productionReleaseExportAuthorize protects production release exports
	// that include secret plans. The
	// handler remains usable in isolated domain tests without a transport
	// policy; production wiring must install the verified service boundary.
	productionReleaseExportAuthorize func(context.Context) error
	log                              func(string, map[string]interface{})
}

// NewHandler creates a new bundles handler.
func NewHandler(secretsClient PlanReader, profileRepo profiles.Repository, log func(string, map[string]interface{})) *Handler {
	return &Handler{
		secretsClient: secretsClient,
		profileRepo:   profileRepo,
		signingGen:    generation.NewGenerator(nil),
		log:           log,
	}
}

// NewHandlerWithSigning creates a new bundles handler with signing support.
func NewHandlerWithSigning(secretsClient PlanReader, profileRepo profiles.Repository, signingRepo codesigning.Repository, log func(string, map[string]interface{})) *Handler {
	return &Handler{
		secretsClient: secretsClient,
		profileRepo:   profileRepo,
		signingRepo:   signingRepo,
		signingGen:    generation.NewGenerator(nil),
		log:           log,
	}
}

// WithProductionReleaseExportAuthorization installs the publisher boundary
// for production release exports that include secret plans.
func (h *Handler) WithProductionReleaseExportAuthorization(authorize func(context.Context) error) *Handler {
	h.productionReleaseExportAuthorize = authorize
	return h
}

func (h *Handler) authorizeProductionReleaseExport(ctx context.Context) error {
	if h.productionReleaseExportAuthorize == nil {
		return nil
	}
	return h.productionReleaseExportAuthorize(ctx)
}

// applySwapsToManifest adds profile swaps to the manifest's swap list.
func (h *Handler) applySwapsToManifest(manifest *Manifest, profileSwaps []profiles.Swap) {
	for _, ps := range profileSwaps {
		manifest.Swaps = append(manifest.Swaps, ManifestSwap{
			Original:    ps.From,
			Replacement: ps.To,
			Reason:      ps.Reason,
			Limitations: ps.Limitations,
		})
	}
}

// ExportBundle assembles and exports a signed bundle manifest with checksum.
// This is the endpoint for generating production-ready bundle.json files.
func (h *Handler) ExportBundle(w http.ResponseWriter, r *http.Request) {
	var req ExportBundleRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"invalid JSON: %v"}`, err), http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(req.Scenario) == "" {
		http.Error(w, `{"error":"scenario is required"}`, http.StatusBadRequest)
		return
	}
	if req.Tier == "" {
		req.Tier = "tier-2-desktop"
	}
	includeSecrets := true
	if req.IncludeSecrets != nil {
		includeSecrets = *req.IncludeSecrets
	}
	if includeSecrets {
		trustMode := strings.TrimSpace(req.ArtifactTrustMode)
		if trustMode == "" {
			// Older callers remain fail-closed at the production boundary.
			trustMode = "production"
		}
		if trustMode != "production" && trustMode != "development-local" {
			http.Error(w, `{"error":"artifact_trust_mode must be production or development-local for exports with secret plans"}`, http.StatusBadRequest)
			return
		}
		if trustMode == "production" {
			if err := h.authorizeProductionReleaseExport(r.Context()); err != nil {
				http.Error(w, fmt.Sprintf(`{"error":"production release export with secret plans is unauthorized","details":"%s"}`, err), http.StatusForbidden)
				return
			}
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()

	manifest, err := FetchSkeletonBundle(ctx, req.Scenario)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"failed to build bundle","details":"%s"}`, err.Error()), http.StatusBadGateway)
		return
	}

	// Apply swaps from profile if provided
	if req.ProfileID != "" && h.profileRepo != nil {
		profileSwaps, err := h.profileRepo.GetSwaps(ctx, req.ProfileID)
		if err != nil && err != profiles.ErrNotFound {
			http.Error(w, fmt.Sprintf(`{"error":"failed to load profile swaps: %v"}`, err), http.StatusBadGateway)
			return
		}
		if len(profileSwaps) > 0 {
			h.applySwapsToManifest(manifest, profileSwaps)
		}
	}

	// Apply signing config from profile if available
	if req.ProfileID != "" {
		if err := h.loadSigningConfig(ctx, req.ProfileID, manifest); err != nil {
			h.log("warn", map[string]interface{}{
				"msg":        "failed to load signing config, continuing without",
				"profile_id": req.ProfileID,
				"error":      err.Error(),
			})
			// Non-fatal: continue without signing config
		}
	}

	if includeSecrets {
		secretPlans, err := h.secretsClient.FetchBundleSecrets(ctx, req.Scenario, req.Tier)
		if err != nil {
			http.Error(w, fmt.Sprintf(`{"error":"failed to load secret plans: %v"}`, err), http.StatusBadGateway)
			return
		}
		if err := ApplyBundleSecrets(manifest, secretPlans); err != nil {
			http.Error(w, fmt.Sprintf(`{"error":"failed to merge secrets: %v"}`, err), http.StatusBadRequest)
			return
		}
	}

	// Validate assembled manifest before export.
	if scenarioRoot := resolveScenarioRoot(req.Scenario); scenarioRoot != "" {
		if err := populateAssetMetadata(manifest, scenarioRoot); err != nil {
			http.Error(w, fmt.Sprintf(`{"error":"failed to populate asset metadata","details":"%s"}`, err.Error()), http.StatusBadGateway)
			return
		}
	}
	payload, err := json.Marshal(manifest)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"failed to serialize manifest: %v"}`, err), http.StatusInternalServerError)
		return
	}
	if err := ValidateManifestBytes(payload); err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"assembled manifest failed validation","details":"%s"}`, err.Error()), http.StatusBadRequest)
		return
	}

	// Calculate SHA256 checksum of the manifest content.
	hash := sha256.Sum256(payload)
	checksum := hex.EncodeToString(hash[:])

	generatedAt := time.Now().UTC().Format(time.RFC3339)

	response := ExportBundleResponse{
		Status:      "exported",
		Schema:      "desktop.v0.1",
		Scenario:    req.Scenario,
		Tier:        req.Tier,
		Manifest:    *manifest,
		Checksum:    checksum,
		GeneratedAt: generatedAt,
	}

	stageBundle := false
	if req.StageBundle != nil {
		stageBundle = *req.StageBundle
	}
	if req.OutputDir != "" && req.StageBundle == nil {
		stageBundle = true
	}

	if stageBundle {
		scenarioRoot := resolveScenarioRoot(req.Scenario)
		if scenarioRoot == "" {
			http.Error(w, `{"error":"scenario root not found"}`, http.StatusBadRequest)
			return
		}
		stageResult, err := stageBundleArtifacts(manifest, scenarioRoot, req.OutputDir)
		if err != nil {
			http.Error(w, fmt.Sprintf(`{"error":"failed to stage bundle","details":"%s"}`, err.Error()), http.StatusBadRequest)
			return
		}
		if len(stageResult.Missing) > 0 {
			http.Error(w, fmt.Sprintf(`{"error":"bundle staging missing artifacts","details":"%s"}`, strings.Join(stageResult.Missing, ", ")), http.StatusUnprocessableEntity)
			return
		}
		response.ManifestPath = stageResult.ManifestPath
		response.OutputDir = req.OutputDir
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(response)
}

// writeJSON writes a JSON response.
func (h *Handler) writeJSON(w http.ResponseWriter, status int, payload interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

// loadSigningConfig loads signing configuration for a profile and applies it to the manifest.
// This is called during ExportBundle when a profile has signing configured.
func (h *Handler) loadSigningConfig(ctx context.Context, profileID string, manifest *Manifest) error {
	if h.signingRepo == nil || profileID == "" {
		return nil
	}

	signingConfig, err := h.signingRepo.Get(ctx, profileID)
	if err != nil {
		return fmt.Errorf("failed to load signing config: %w", err)
	}

	if signingConfig != nil && signingConfig.Enabled {
		manifest.CodeSigning = signingConfig
	}

	return nil
}
