package serviceofferprototype

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
)

func TestPS2OwnedRehearsalOpenAPI(t *testing.T) {
	router := mux.NewRouter()
	Module().Mount(router)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, previewPath, nil))
	require.Equal(t, 200, response.Code)
	var body previewResponse
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	api := body.Surfaces.OpenAPI
	paths := api["paths"].(map[string]any)
	require.Contains(t, paths, "/api/v1/service-orders/offer")
	require.Contains(t, paths, "/api/v1/service-orders")
	require.NotContains(t, paths, body.Offer.MPPResourcePath)
	require.NotContains(t, paths, body.Surfaces.Page.CheckoutPath)
	post := paths["/api/v1/service-orders"].(map[string]any)["post"].(map[string]any)
	schema := post["requestBody"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
	properties := schema["properties"].(map[string]any)
	require.Equal(t, float64(1), properties["offer_version"].(map[string]any)["const"])
	require.Equal(t, "browsing_agent", properties["door"].(map[string]any)["const"])
	require.Equal(t, false, properties["job_input"].(map[string]any)["additionalProperties"])
	require.NotContains(t, properties, "amount_minor")
	require.NotContains(t, properties, "payment_signature")
}
