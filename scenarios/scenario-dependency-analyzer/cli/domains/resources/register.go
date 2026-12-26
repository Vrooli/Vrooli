package resources

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"connectrpc.com/connect"
	"scenario-dependency-analyzer/cli/internal/support"

	"github.com/vrooli/cli-core/cliapp"
	resourceusagev1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-dependency-analyzer/v1/resource_usage"
	resourceusageconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-dependency-analyzer/v1/resource_usage/resource_usage_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
)

// Register exposes the resources command group: the federated resource-usage
// search leaf ("which scenarios use postgres").
func Register(core *cliapp.ScenarioApp) cliapp.CommandGroup {
	return cliapp.CommandGroup{
		Title: "Resources",
		Commands: []cliapp.Command{
			{
				Name:        "resources",
				Description: "Search local resource usage across the fleet (which scenarios use a resource)",
				NeedsAPI:    true,
				Run: func(args []string) error {
					return run(core, args)
				},
			},
		},
	}
}

func run(core *cliapp.ScenarioApp, args []string) error {
	if len(args) > 0 && strings.EqualFold(strings.TrimSpace(args[0]), "inventory") {
		return runInventory(core, args[1:])
	}
	if len(args) > 0 && strings.EqualFold(strings.TrimSpace(args[0]), "search") {
		args = args[1:]
	}
	return runSearch(core, args)
}

type inventoryRequest struct {
	Query                string `json:"query"`
	Limit                int    `json:"limit,omitempty"`
	IncludeRuntimeStatus bool   `json:"includeRuntimeStatus,omitempty"`
}

type inventoryResponse struct {
	Query        string                 `json:"query"`
	Results      []inventoryResult      `json:"results"`
	Scan         inventoryScan          `json:"scan"`
	Degradations []inventoryDegradation `json:"degradations"`
}

type inventoryResult struct {
	ID                 string                  `json:"id"`
	Title              string                  `json:"title"`
	Score              float64                 `json:"score"`
	Snippet            string                  `json:"snippet"`
	Path               string                  `json:"path"`
	Resource           map[string]any          `json:"resource"`
	EvidenceBasis      string                  `json:"evidenceBasis"`
	RuntimeStatusKnown bool                    `json:"runtimeStatusKnown"`
	RuntimeStatus      *inventoryRuntimeStatus `json:"runtimeStatus,omitempty"`
}

type inventoryRuntimeStatus struct {
	State         string `json:"state"`
	Installed     bool   `json:"installed"`
	Running       bool   `json:"running"`
	HealthKnown   bool   `json:"healthKnown"`
	Healthy       *bool  `json:"healthy"`
	EvidenceBasis string `json:"evidenceBasis"`
	CheckedAt     string `json:"checkedAt"`
}

type inventoryScan struct {
	Basis              string `json:"basis"`
	ResourcesScanned   int    `json:"resourcesScanned"`
	ResourcesFailed    int    `json:"resourcesFailed"`
	Complete           bool   `json:"complete"`
	RuntimeStatusKnown bool   `json:"runtimeStatusKnown"`
}

type inventoryDegradation struct {
	Resource string `json:"resource,omitempty"`
	Code     string `json:"code"`
	Reason   string `json:"reason"`
}

// runInventory reads declaration-backed catalog and manifest anatomy.
// Health-only owner probes are optional and capped by the API.
func runInventory(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("resources inventory")
	var limit int
	var jsonOutput bool
	var includeRuntimeStatus bool
	fs.IntVar(&limit, "limit", 10, "Maximum declared resources to return")
	fs.BoolVar(&includeRuntimeStatus, "runtime-status", false, "Opt in to health-only checks for at most 3 ranked resources")
	fs.BoolVar(&jsonOutput, "json", false, "Output raw JSON")
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	query := strings.TrimSpace(strings.Join(fs.Args(), " "))
	if query == "" {
		return fmt.Errorf("usage: %s resources inventory <query> [--limit n] [--runtime-status] [--json]", support.AppName)
	}
	body, err := json.Marshal(inventoryRequest{Query: query, Limit: limit, IncludeRuntimeStatus: includeRuntimeStatus})
	if err != nil {
		return fmt.Errorf("encode resource inventory request: %w", err)
	}
	httpClient, baseURL := cliapp.NewConnectHTTPClientWithTimeout(core, 45*time.Second)
	endpoint, err := url.JoinPath(baseURL, "api/v1/resources/inventory/search")
	if err != nil {
		return fmt.Errorf("build resource inventory endpoint: %w", err)
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create resource inventory request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return cliapp.WrapAPIError("search declared resource inventory", err, nil)
	}
	defer resp.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("read resource inventory response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("search declared resource inventory: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(responseBody)))
	}
	var result inventoryResponse
	if err := json.Unmarshal(responseBody, &result); err != nil {
		return fmt.Errorf("decode resource inventory response: %w", err)
	}
	if jsonOutput {
		return support.PrintReportJSON(result)
	}
	rows := make([]string, 0, len(result.Results))
	for _, hit := range result.Results {
		state := "runtime UNKNOWN (not probed)"
		if hit.RuntimeStatus != nil {
			state = "runtime " + hit.RuntimeStatus.State + " (checked " + hit.RuntimeStatus.CheckedAt + ")"
		}
		rows = append(rows, fmt.Sprintf("%s (%.3f) — %s [%s]", hit.Title, hit.Score, hit.Snippet, state))
	}
	runtimeSummary := "Runtime status: unknown (not probed)"
	if includeRuntimeStatus {
		runtimeSummary = fmt.Sprintf("Runtime health-only probes requested; complete %t", result.Scan.RuntimeStatusKnown)
	}
	summary := []string{fmt.Sprintf("Query: %s", query), fmt.Sprintf("Declared resources: %d", len(result.Results)), fmt.Sprintf("Catalog scan complete: %t", result.Scan.Complete), runtimeSummary}
	for _, degradation := range result.Degradations {
		summary = append(summary, fmt.Sprintf("Degraded: %s — %s", degradation.Code, degradation.Reason))
	}
	return support.PrintList(false, cliapp.ListReport{Summary: summary, ResultsHeading: "Declared Resource Inventory", Results: rows, RetrievalHints: []string{fmt.Sprintf("%s resources inventory %q --json", support.AppName, query)}}, nil)
}

// runSearch queries the .resources federated leaf (SearchResourceUsage).
func runSearch(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("resources search")
	var limit int
	var jsonOutput bool
	fs.IntVar(&limit, "limit", 10, "Maximum hits to return")
	fs.BoolVar(&jsonOutput, "json", false, "Output raw JSON")
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	query := strings.TrimSpace(strings.Join(fs.Args(), " "))
	if query == "" {
		return fmt.Errorf("usage: %s resources search <query> [--limit n] [--json]", support.AppName)
	}

	httpClient, baseURL := cliapp.NewConnectHTTPClientWithTimeout(core, 45*time.Second)
	client := resourceusageconnect.NewResourceUsageServiceClient(httpClient, baseURL)
	resp, err := client.SearchResourceUsage(context.Background(), connect.NewRequest(&resourceusagev1.SearchResourceUsageRequest{
		Query: query,
		Limit: int32(limit),
	}))
	if err != nil {
		return cliapp.WrapAPIError("search resource usage", err, nil)
	}
	if jsonOutput {
		body, err := protojson.MarshalOptions{Multiline: true, Indent: "  "}.Marshal(resp.Msg)
		if err != nil {
			return fmt.Errorf("render search JSON: %w", err)
		}
		fmt.Fprintln(os.Stdout, string(body))
		return nil
	}

	hits := resp.Msg.GetResults()
	results := make([]string, 0, len(hits))
	for _, h := range hits {
		results = append(results, fmt.Sprintf("%s (%.3f) — %s", h.GetResource(), h.GetRelevanceScore(), h.GetSummary()))
	}
	report := cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("Query: %s", query), fmt.Sprintf("Hits: %d", len(hits))},
		ResultsHeading: "Resource Usage Hits",
		Results:        results,
		RetrievalHints: []string{fmt.Sprintf("%s resources search %q --json", support.AppName, query)},
	}
	return support.PrintList(false, report, nil)
}
