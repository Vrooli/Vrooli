package control

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

// The strategy list carries the static substrate catalogue beside the live
// verdicts, so a consumer can answer "what substrates exist and what does each
// need" without hard-coding the table.
func TestListStrategiesReturnsSubstrateCatalogue(t *testing.T) {
	router := mux.NewRouter()
	registry := strategyregistry.New(fakes.New("fixture", strategy.StatusAvailable, strategy.CapScreenshot))
	Module(internal.New(registry)).Mount(router)

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/strategies", nil))
	require.Equal(t, http.StatusOK, response.Code)

	var body struct {
		Strategies []map[string]any `json:"strategies"`
		Catalogue  []struct {
			Kind     string   `json:"kind"`
			Label    string   `json:"label"`
			Hosts    []string `json:"hosts"`
			Evidence string   `json:"evidence"`
		} `json:"substrate_catalogue"`
		LocalNode struct {
			Kind      string   `json:"kind"`
			Substrate []string `json:"substrates"`
		} `json:"local_node"`
		HostTools []struct {
			Name      string `json:"name"`
			Source    string `json:"source"`
			Available bool   `json:"available"`
		} `json:"host_tools"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.NotEmpty(t, body.Strategies)
	require.NotEmpty(t, body.Catalogue)
	// The list also names why each declaration-only step is unavailable, so a
	// caller never has to re-derive the capability gaps.
	require.Contains(t, body.Strategies[0], "unavailable_step_kinds")
	require.NotEmpty(t, body.Strategies[0]["unavailable_step_kinds"])
	require.Equal(t, "local", body.LocalNode.Kind)
	require.Contains(t, body.LocalNode.Substrate, "host-native")

	// Host-tool readiness is a data query: every declared tool reports a source,
	// available or not, so the UX can guide an install without guessing.
	tools := map[string]string{}
	for _, tool := range body.HostTools {
		tools[tool.Name] = tool.Source
	}
	require.Contains(t, tools, "adb")
	require.Contains(t, tools, "ffmpeg")
	for name, source := range tools {
		require.Contains(t, []string{"bundled", "path", "missing"}, source, name)
	}

	byKind := map[string]string{}
	for _, substrate := range body.Catalogue {
		byKind[substrate.Kind] = substrate.Evidence
	}
	require.Contains(t, byKind, "host-native")
	require.Contains(t, byKind, "macos-host")
	require.Equal(t, "release-grade", byKind["host-native"])
}
