package serviceofferprototype

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
)

func TestProposalPreviewExposesOneOfferAndItsDerivedSurfaces(t *testing.T) {
	module := Module()
	router := mux.NewRouter()
	module.Mount(router)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, previewPath, nil))
	require.Equal(t, http.StatusOK, response.Code)
	require.Equal(t, "no-store", response.Header().Get("Cache-Control"))

	var body previewResponse
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.Equal(t, "company-market-scan", body.Offer.ID)
	require.Equal(t, body.Offer.ID, body.Surfaces.Page.Slug)
	require.Equal(t, body.Offer.ID, body.Surfaces.Checkout.OfferID)
	require.Equal(t, body.Offer.ID, body.Surfaces.MPP.OfferID)
	require.Equal(t, body.Offer.MCPToolName, body.Surfaces.MCP.Name)
	require.Equal(t, "pending", string(body.Offer.OperatorApproval))
	require.Equal(t, "open", body.Offer.Legal.Status)
	require.NotEmpty(t, body.Sample)
}

func TestProposalSampleEndpointServesTheSamePublicArtifact(t *testing.T) {
	module := Module()
	router := mux.NewRouter()
	module.Mount(router)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, previewPath+"/sample", nil))
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Body.String(), "Apple FY2026 Form 10-K")
	require.Contains(t, response.Body.String(), "$478.8 billion")
	require.Contains(t, response.Body.String(), "Not checked:")
	require.Contains(t, response.Body.String(), "Securities and Exchange Commission")
}

func TestWebsiteVerificationSelectsOneStagedOffer(t *testing.T) {
	router := mux.NewRouter()
	Module().Mount(router)
	get := func(path string, status int) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, status, w.Code)
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		return w
	}
	const query = "?offer_id=website-verification&offer_version=1"
	var body previewResponse
	require.NoError(t, json.Unmarshal(get(previewPath+query, 200).Body.Bytes(), &body))
	require.Equal(t, "website-verification", body.Offer.ID)
	require.Equal(t, "/services/website-verification/", body.Surfaces.Plugin.LandingPath)
	require.Empty(t, body.Surfaces.Plugin.CheckoutPath)
	require.Equal(t, body.Surfaces.Plugin.LandingPath+"sample/website-verification.md", body.Surfaces.Page.FreeSamplePath)
	require.Contains(t, body.Surfaces.LLMSTxt, body.Surfaces.Page.FreeSamplePath)
	require.Contains(t, body.Sample, "126 pixels")
	require.Equal(t, body.Offer.ID, body.Surfaces.MPP.OfferID)
	require.Equal(t, body.Offer.X402PriceID, body.Surfaces.MPP.PriceID)
	require.Equal(t, body.Offer.ProposedPrice, body.Surfaces.Page.ProposedPrice)
	require.Equal(t, "pending", string(body.Offer.OperatorApproval))
	require.Equal(t, "open", body.Offer.Legal.Status)
	require.Equal(t, "test", body.Surfaces.Checkout.Mode)
	require.Equal(t, "after-delivery-verification", body.Surfaces.Checkout.CaptureWhen)
	require.JSONEq(t, string(body.Offer.IntakeSchema), string(body.Surfaces.MCP.InputSchema))
	paths := body.Surfaces.OpenAPI["paths"].(map[string]any)
	require.NotEmpty(t, body.Surfaces.OpenAPI["security"])
	for _, path := range []string{"site-challenge", "preflight"} {
		op := paths["/api/v1/service-orders/"+path].(map[string]any)["post"].(map[string]any)
		require.NotContains(t, op, "security", "site actions must inherit buyer proof")
		request := op["requestBody"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
		require.Len(t, request["properties"], 3)
		require.Contains(t, request["properties"], "job_input")
		require.Equal(t, false, request["additionalProperties"])
		require.Contains(t, op["responses"], "200")
	}
	recovery := paths["/api/v1/service-orders/recover"].(map[string]any)["post"].(map[string]any)
	require.NotContains(t, recovery, "security")
	require.Contains(t, recovery["responses"], "404")
	availability := paths["/api/v1/service-orders/availability"].(map[string]any)["get"].(map[string]any)
	require.Empty(t, availability["security"])
	response := availability["responses"].(map[string]any)["200"].(map[string]any)
	data := response["content"].(map[string]any)["application/json"].(map[string]any)
	fields := data["schema"].(map[string]any)["properties"].(map[string]any)
	require.Equal(t, float64(body.Offer.ProposedPrice.AmountMinor), fields["amount_minor"].(map[string]any)["const"])
	require.Equal(t, "sandbox", fields["mode"].(map[string]any)["const"])
	require.Equal(t, body.Sample, get(previewPath+"/sample"+query, 200).Body.String())
	get(previewPath+"?offer_id=website-verification", 400)
	get(previewPath+query+"&offer_id=company-market-scan", 400)
	get(previewPath+query+"&offer_id=%", 400)
	get(previewPath+"?offer_id=website-verification&offer_version=01", 400)
	get(previewPath+"?offer_id=website-verification&offer_version=2", 404)
	get(previewPath+"?offer_id=../website-verification&offer_version=1", 404)
}

func TestApprovedQuoteRequiresExactDeployedDecision(t *testing.T) {
	router := mux.NewRouter()
	Module().Mount(router)
	quote := func(approved bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, previewPath+"?offer_id=website-verification&offer_version=1", nil)
		if approved {
			req.Header.Set("X-Vrooli-Service-Quote", "production")
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		return response
	}
	t.Setenv("OFFER_DESK_VERIFICATION_REVIEW", "")
	require.Equal(t, http.StatusServiceUnavailable, quote(true).Code)
	raw, err := os.ReadFile("../../internal/serviceoffer/testdata/website-verification-offer.json")
	require.NoError(t, err)
	decision := func(content []byte) string {
		return fmt.Sprintf(`{"offer_sha256":"%x","operator_approval":"approved","legal":{"reviewed_at":"2026-01-01T00:00:00Z","status":"pass","evidence":["synthetic-only"]}}`, sha256.Sum256(content))
	}
	t.Setenv("OFFER_DESK_VERIFICATION_REVIEW", decision(append(raw, ' ')))
	require.Equal(t, http.StatusServiceUnavailable, quote(true).Code)
	t.Setenv("OFFER_DESK_VERIFICATION_REVIEW", decision(raw))
	approved := quote(true)
	require.Equal(t, http.StatusOK, approved.Code)
	require.NotContains(t, approved.Body.String(), "synthetic-only")
	require.Contains(t, approved.Body.String(), `"checkout_mode":"production"`)
	require.Contains(t, quote(false).Body.String(), `"checkout_mode":"test"`)
}
