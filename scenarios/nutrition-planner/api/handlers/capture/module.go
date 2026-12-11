package capture

import (
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/blobstore"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	gateway "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference/inference_v1connect"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/capture/capture_v1connect"

	"nutrition-planner/internal/assistance"
	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/module"
	"nutrition-planner/internal/providers"
	"nutrition-planner/internal/workspace"
)

type Config struct {
	FoodDataAPIKey   string
	AIGatewayURL     string
	ImportImageBlobs blobstore.BlobStore
}

func Module(db *database.RoutedDB, clock schedule.Clock, workspaces workspace.Service, config Config) module.Module {
	var nutrition providers.NutritionCatalog
	if key := strings.TrimSpace(config.FoodDataAPIKey); key != "" {
		nutrition = providers.USDAFoodDataCentral{APIKey: key, Now: clock.Now}
	}
	var extractor assistance.Extractor
	if base := strings.TrimRight(strings.TrimSpace(config.AIGatewayURL), "/"); usableGatewayURL(base) {
		client := &http.Client{
			Timeout: 45 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
		extractor = assistance.GatewayExtractor{Client: gateway.NewInferenceServiceClient(client, base, connect.WithReadMaxBytes(64<<10))}
	}
	handler := newHandler(workspaces, catalog.NewSQLiteRepository(db, clock), nutrition, extractor, clock)
	handler.imports = assistance.NewImportService(assistance.NewSQLiteImportRepository(db, config.ImportImageBlobs), providers.NewURLFetcher(assistance.MaxRecipeFetchBytes, 4, 10*time.Second), assistance.NewImageToolsOCR(), clock, extractor)
	path, service := rpc.NewCaptureServiceHandler(handler, connect.WithReadMaxBytes(3<<20))
	return module.Module{Name: "capture", Mount: func(r *mux.Router) {
		connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: service})
	}, Endpoints: Endpoints}
}

func Schema() string { return assistance.Schema() }

func usableGatewayURL(base string) bool {
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	return isLocalGatewayHost(host)
}

func isLocalGatewayHost(host string) bool {
	if address, err := netip.ParseAddr(host); err == nil {
		return address.IsLoopback() || address.IsPrivate()
	}
	// The optional gateway is a trusted local service. Accept loopback names,
	// local service-discovery names (including single-label container names),
	// and explicit private local-network names; reject public DNS hosts.
	if host == "localhost" || !strings.Contains(host, ".") {
		return true
	}
	for _, suffix := range []string{".localhost", ".local", ".internal", ".vrooli"} {
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}
	return false
}

var Endpoints = []module.EndpointDescriptor{
	{ID: "capture_get_capabilities", Path: rpc.CaptureServiceGetCaptureCapabilitiesProcedure, Method: "POST", Summary: "Get optional capture capabilities", Category: "capture"},
	{ID: "capture_search_foods", Path: rpc.CaptureServiceSearchFoodsProcedure, Method: "POST", Summary: "Search USDA FoodData Central", Category: "capture"},
	{ID: "capture_review_food", Path: rpc.CaptureServiceReviewFoodProcedure, Method: "POST", Summary: "Review the sourced nutrient values for a food", Category: "capture"},
	{ID: "capture_save_food", Path: rpc.CaptureServiceSaveFoodProcedure, Method: "POST", Summary: "Save a reviewed food to the catalog", Category: "capture"},
	{ID: "capture_extract_meal", Path: rpc.CaptureServiceExtractMealProcedure, Method: "POST", Summary: "Propose a meal draft from notes", Category: "capture"},
	{ID: "capture_stage_meal_import", Path: rpc.CaptureServiceStageMealImportProcedure, Method: "POST", Summary: "Stage a recipe source for review", Category: "capture"},
	{ID: "capture_get_meal_import", Path: rpc.CaptureServiceGetMealImportProcedure, Method: "POST", Summary: "Read a staged recipe and its proposal", Category: "capture"},
	{ID: "capture_run_meal_import", Path: rpc.CaptureServiceRunMealImportProcedure, Method: "POST", Summary: "Read a staged recipe source or retry an interrupted import", Category: "capture"},
	{ID: "capture_cancel_meal_import", Path: rpc.CaptureServiceCancelMealImportProcedure, Method: "POST", Summary: "Cancel a recipe import", Category: "capture"},
}
