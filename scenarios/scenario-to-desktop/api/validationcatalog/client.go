package validationcatalog

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/vrooli/api-core/discovery"
	validationmatrix "github.com/vrooli/vrooli/packages/delivery-ramp-go/validationmatrix"
)

type URLResolver interface {
	ResolveScenarioURLDefault(context.Context, string) (string, error)
}

type discoveryResolver struct{}

func (discoveryResolver) ResolveScenarioURLDefault(ctx context.Context, scenario string) (string, error) {
	return discovery.ResolveScenarioURLDefault(ctx, scenario)
}

const defaultCatalogRequestTimeout = 10 * time.Second

type Client struct {
	resolver       URLResolver
	http           *http.Client
	requestTimeout time.Duration
}

func NewWorkflowHealthResolver() *Client {
	return NewClient(discoveryResolver{}, nil)
}

func NewClient(resolver URLResolver, httpClient *http.Client) *Client {
	return &Client{resolver: resolver, http: httpClient, requestTimeout: defaultCatalogRequestTimeout}
}

// httpForOperation returns the caller-injected client unchanged. Without an
// injected client, a fresh bounded client is created for the operation so
// concurrent calls never share mutable timeout state.
func (c *Client) httpForOperation(timeout time.Duration) *http.Client {
	if c.http != nil {
		return c.http
	}
	return &http.Client{Timeout: timeout}
}

func (c *Client) operationTimeout() time.Duration {
	if c.requestTimeout > 0 {
		return c.requestTimeout
	}
	return defaultCatalogRequestTimeout
}

type response struct {
	Journeys []validationmatrix.JourneySelection `json:"journeys"`
}

// desktopSmokeJourney is owned by scenario-to-desktop: it validates the
// generated application shell and native launch path without claiming a
// provider-owned semantic workflow. Keeping it in the catalog adapter lets
// shared validation-matrix policy continue to reject unknown semantic
// journeys while making the platform-only smoke journey selectable for every
// scenario.
var desktopSmokeJourney = validationmatrix.JourneySelection{
	JourneyID:     "desktop-smoke",
	DisplayName:   "Desktop platform smoke",
	Category:      "desktop-platform-smoke",
	ExecutionMode: "platform",
	Required:      true,
}

// packagedWebConsoleMonetizationJourney binds the Web Console paid-surface
// fixture to the exact selected AppImage. The fixture is scenario-owned; S2D
// only runs it and persists its evidence through the matrix contract.
var packagedWebConsoleMonetizationJourney = validationmatrix.JourneySelection{
	JourneyID:            "web-console:sp1/packaged-metered-ai",
	DisplayName:          "Packaged Web Console metered AI refusal",
	SourcePath:           "scenarios/web-console/api:TestWebConsolePackagedMeteringRefusal",
	ExecutionMode:        validationmatrix.ExecutionFixture,
	Required:             true,
	Category:             "packaged-monetization",
	Requirements:         []string{"root-api-artifact-binding", "metered-ai-no-session-refusal", "offline-api"},
	EstimatedDurationSec: 120,
	Safety:               validationmatrix.JourneySafety{Mutating: true, RequiresIsolation: true},
}

func withDesktopSmokeJourney(journeys []validationmatrix.JourneySelection) []validationmatrix.JourneySelection {
	for _, journey := range journeys {
		if journey.JourneyID == desktopSmokeJourney.JourneyID {
			return journeys
		}
	}
	result := append([]validationmatrix.JourneySelection(nil), journeys...)
	return append(result, desktopSmokeJourney)
}

func withPackagedWebConsoleMonetizationJourney(scenario string, journeys []validationmatrix.JourneySelection) []validationmatrix.JourneySelection {
	if strings.TrimSpace(scenario) != "web-console" {
		return journeys
	}
	for index, journey := range journeys {
		if journey.JourneyID == packagedWebConsoleMonetizationJourney.JourneyID {
			// This stable ID is owned by the S2D packaged fixture. Replace an older
			// provider snapshot for the same ID so persisted selections point at the
			// test the executor actually runs.
			result := append([]validationmatrix.JourneySelection(nil), journeys...)
			result[index] = packagedWebConsoleMonetizationJourney
			return result
		}
	}
	result := append([]validationmatrix.JourneySelection(nil), journeys...)
	return append(result, packagedWebConsoleMonetizationJourney)
}

func (c *Client) Resolve(ctx context.Context, scenario string) (validationmatrix.CatalogSnapshot, error) {
	if c == nil || c.resolver == nil {
		return validationmatrix.CatalogSnapshot{}, fmt.Errorf("workflow validation catalog client is unavailable")
	}
	scenario = strings.TrimSpace(scenario)
	if scenario == "" {
		return validationmatrix.CatalogSnapshot{}, fmt.Errorf("scenario is required")
	}
	requestCtx, cancel := context.WithTimeout(ctx, c.operationTimeout())
	defer cancel()
	base, err := c.resolver.ResolveScenarioURLDefault(requestCtx, "workflow-health")
	if err != nil {
		return validationmatrix.CatalogSnapshot{}, fmt.Errorf("resolve workflow-health URL: %w", err)
	}
	endpoint := strings.TrimRight(base, "/") + "/api/v1/validation/catalog?scenario=" + url.QueryEscape(scenario)
	req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return validationmatrix.CatalogSnapshot{}, fmt.Errorf("build catalog request: %w", err)
	}
	resp, err := c.httpForOperation(c.operationTimeout()).Do(req)
	if err != nil {
		return validationmatrix.CatalogSnapshot{}, fmt.Errorf("read workflow-health catalog: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return validationmatrix.CatalogSnapshot{}, fmt.Errorf("workflow-health catalog returned HTTP %d", resp.StatusCode)
	}
	var payload response
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return validationmatrix.CatalogSnapshot{}, fmt.Errorf("decode workflow-health catalog: %w", err)
	}
	journeys := withDesktopSmokeJourney(payload.Journeys)
	journeys = withPackagedWebConsoleMonetizationJourney(scenario, journeys)
	return validationmatrix.CatalogSnapshot{Journeys: journeys}, nil
}
