package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/scenarios/api-library/api/internal/httpjson"
	"github.com/vrooli/scenarios/api-library/api/internal/repository"
)

const (
	researchAssistantTimeout     = 30 * time.Second
	researchAssistantHTTPTimeout = 12 * time.Second
	maxResearchResponseBytes     = 2 << 20
	maxResearchRequestBytes      = 64 << 10
)

var researchTasks *researchTaskGroup

func requestResearchHandler(w http.ResponseWriter, r *http.Request) {
	requestResearchHandlerWithID(w, r, uuid.NewString)
}

func requestResearchHandlerWithID(w http.ResponseWriter, r *http.Request, newID func() string) {
	req, ok := decodeResearchRequest(w, r)
	if !ok {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if req.Capability == "" {
		http.Error(w, "Capability is required", http.StatusBadRequest)
		return
	}

	// Create research request in database
	researchID := newID()
	reqJSON, _ := json.Marshal(req.Requirements)
	err := repository.New(db).CreateResearchRequest(r.Context(), researchID, req.Capability, reqJSON)
	if err != nil {
		slog.Error("failed to create research request", "error", err)
		http.Error(w, "Failed to create research request", http.StatusInternalServerError)
		return
	}

	// The service-owned task group keeps requests independent from the client
	// connection and cancels/drains them during graceful service shutdown.
	if err := researchTasks.Submit(func(ctx context.Context) {
		triggerResearchAssistant(ctx, researchID, req.Capability, req.Requirements)
	}); err != nil {
		message := "Research service is shutting down"
		if errors.Is(err, errResearchTasksFull) {
			message = "Research capacity is temporarily full"
		}
		updateResearchStatus(r.Context(), researchID, "failed", message)
		http.Error(w, message, http.StatusServiceUnavailable)
		return
	}

	response := ResearchResponse{
		ResearchID:    researchID,
		Status:        "queued",
		EstimatedTime: 300, // 5 minutes estimate
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	httpjson.Encode(w, response)
}

func decodeResearchRequest(w http.ResponseWriter, r *http.Request) (ResearchRequest, bool) {
	var req ResearchRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxResearchRequestBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil || decoder.Decode(new(any)) != io.EOF {
		return ResearchRequest{}, false
	}
	return req, true
}

// triggerResearchAssistant calls the research-assistant API to perform research
func triggerResearchAssistant(parent context.Context, researchID string, capability string, requirements map[string]interface{}) {
	ctx, cancel := context.WithTimeout(parent, researchAssistantTimeout)
	defer cancel()
	defer func() {
		if ctx.Err() == nil {
			return
		}
		statusCtx, stop := context.WithTimeout(context.WithoutCancel(parent), 2*time.Second)
		defer stop()
		updateResearchStatus(statusCtx, researchID, "failed", "Research was interrupted before completion")
	}()
	executeResearchAssistant(ctx, researchID, capability, requirements)
}

func executeResearchAssistant(ctx context.Context, researchID string, capability string, requirements map[string]interface{}) {
	researchURL, err := resolveResearchAssistantURL(ctx, configuredResearchAssistantResolver())
	if err != nil {
		slog.Warn("research assistant unavailable", "research_id", researchID, "error", err)
		updateResearchStatus(ctx, researchID, "failed", researchAssistantUnavailableMessage(err))
		return
	}

	// Build search query from capability
	searchQuery := fmt.Sprintf("APIs for %s", capability)
	if req, ok := requirements["features"]; ok {
		if features, ok := req.([]string); ok && len(features) > 0 {
			searchQuery += " with " + strings.Join(features, ", ")
		}
	}

	// Call research-assistant search API
	searchReq := map[string]interface{}{
		"query":    searchQuery,
		"category": "web",
		"limit":    10,
	}

	searchJSON, err := json.Marshal(searchReq)
	if err != nil {
		slog.Error("failed to encode research assistant request", "error", err)
		updateResearchStatus(ctx, researchID, "failed", "Failed to prepare research request")
		return
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, researchAssistantSearchURL(researchURL), bytes.NewReader(searchJSON))
	if err != nil {
		slog.Error("failed to prepare research assistant request", "error", err)
		updateResearchStatus(ctx, researchID, "failed", "Failed to prepare research request")
		return
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	resp, err := researchAssistantHTTPClient().Do(request)
	if err != nil {
		slog.Error("research assistant request failed", "error", err)
		updateResearchStatus(ctx, researchID, "failed", "Failed to connect to research service")
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		slog.Warn("research assistant returned an unsuccessful status", "status_code", resp.StatusCode)
		updateResearchStatus(ctx, researchID, "failed", "Research service returned an error")
		return
	}

	// Parse research results and store discovered APIs
	searchResults, err := decodeResearchResponse(resp.Body)
	if err != nil {
		slog.Error("failed to parse research results", "error", err)
		updateResearchStatus(ctx, researchID, "failed", "Failed to parse research results")
		return
	}

	// Process and store discovered APIs
	processResearchResults(ctx, researchID, capability, searchResults)
}

func researchAssistantHTTPClient() *http.Client {
	return newNoRedirectHTTPClient(researchAssistantHTTPTimeout)
}

func decodeResearchResponse(body io.Reader) (map[string]interface{}, error) {
	raw, err := io.ReadAll(io.LimitReader(body, maxResearchResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read research response: %w", err)
	}
	if len(raw) > maxResearchResponseBytes {
		return nil, fmt.Errorf("research response exceeds %d bytes", maxResearchResponseBytes)
	}
	var output map[string]interface{}
	if err := json.Unmarshal(raw, &output); err != nil {
		return nil, fmt.Errorf("decode research response: %w", err)
	}
	return output, nil
}

type scenarioURLResolver interface {
	ResolveScenarioURLDefault(ctx context.Context, scenarioSlug string) (string, error)
}

const researchAssistantAPIBaseURLEnv = "RESEARCH_ASSISTANT_API_BASE_URL"

func configuredResearchAssistantResolver() scenarioURLResolver {
	return discovery.NewResolverWithOptionalStaticOverride(os.Getenv(researchAssistantAPIBaseURLEnv))
}

func resolveResearchAssistantURL(ctx context.Context, resolver scenarioURLResolver) (string, error) {
	if resolver == nil {
		return "", fmt.Errorf("scenario URL resolver is not configured")
	}
	return resolver.ResolveScenarioURLDefault(ctx, "research-assistant")
}

func researchAssistantSearchURL(baseURL string) string {
	return strings.TrimRight(baseURL, "/") + "/api/search"
}

func researchAssistantUnavailableMessage(err error) string {
	return fmt.Sprintf("Research-assistant service unavailable: %v. Configure %s for an external or deployed service.", err, researchAssistantAPIBaseURLEnv)
}

// updateResearchStatus updates the status of a research request in the database
func updateResearchStatus(ctx context.Context, researchID string, status string, errorMsg string) {
	if err := repository.New(db).UpdateResearchStatus(ctx, researchID, status, errorMsg); err != nil {
		slog.Error("failed to update research status", "error", err)
	}
}

// processResearchResults processes the results from research-assistant and stores discovered APIs
func processResearchResults(ctx context.Context, researchID string, capability string, results map[string]interface{}) {
	processResearchResultsWithID(ctx, researchID, capability, results, uuid.NewString)
}

func processResearchResultsWithID(ctx context.Context, researchID string, capability string, results map[string]interface{}, newID func() string) {
	// Extract search results
	searchResults, ok := results["results"].([]interface{})
	if !ok || len(searchResults) == 0 {
		updateResearchStatus(ctx, researchID, "completed", "No APIs found for the requested capability")
		return
	}

	apiCount := 0
	for _, result := range searchResults {
		if res, ok := result.(map[string]interface{}); ok {
			// Extract API information from search result
			title, _ := res["title"].(string)
			urlStr, _ := res["url"].(string)
			snippet, _ := res["snippet"].(string)

			// Try to identify if this is an API documentation page
			if strings.Contains(strings.ToLower(title+snippet), "api") {
				// Create a new API entry
				apiID := newID()
				apiName := extractAPIName(title, urlStr)
				provider := extractProvider(urlStr)

				noteID := newID()
				noteContent := fmt.Sprintf("Automatically discovered via research for '%s' capability", capability)
				err := repository.New(db).SaveResearchDiscovery(ctx, apiID, apiName, provider, snippet, urlStr, capability, noteID, noteContent)
				if err == nil {
					apiCount++
				} else {
					slog.Warn("failed to save research discovery", "api_id", apiID, "error", err)
				}
			}
		}
	}

	// Update research request status
	if apiCount > 0 {
		msg := fmt.Sprintf("Successfully discovered %d APIs", apiCount)
		updateResearchStatus(ctx, researchID, "completed", msg)
	} else {
		updateResearchStatus(ctx, researchID, "completed", "Research completed but no suitable APIs identified")
	}
}

// extractAPIName attempts to extract a clean API name from title and URL
func extractAPIName(title string, urlStr string) string {
	// Try to extract from title first
	if title != "" {
		// Remove common suffixes
		name := strings.TrimSuffix(title, " API Documentation")
		name = strings.TrimSuffix(name, " API")
		name = strings.TrimSuffix(name, " Documentation")
		name = strings.TrimSuffix(name, " Docs")
		if name != "" {
			return name
		}
	}

	// Fallback to extracting from URL
	u, err := url.Parse(urlStr)
	if err == nil && u.Host != "" {
		parts := strings.Split(u.Host, ".")
		if len(parts) > 0 {
			// Use the first subdomain or domain name
			name := parts[0]
			if name == "www" && len(parts) > 1 {
				name = parts[1]
			}
			return titleWords(name)
		}
	}

	return "Unknown API"
}

// extractProvider attempts to extract the provider from URL
func extractProvider(urlStr string) string {
	u, err := url.Parse(urlStr)
	if err == nil && u.Host != "" {
		// Remove www. prefix
		host := strings.TrimPrefix(u.Host, "www.")
		// Get domain without TLD
		parts := strings.Split(host, ".")
		if len(parts) > 0 {
			return titleWords(parts[0])
		}
	}
	return "Unknown Provider"
}

// getEnv removed to prevent hardcoded defaults
