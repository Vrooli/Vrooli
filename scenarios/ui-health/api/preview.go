package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"path/filepath"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/devrouting"
	"github.com/vrooli/api-core/health"
	"github.com/vrooli/maturity-go/assessment"
	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
	validationconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1/scenariovalidationv1connect"
	reindexv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/reindex"
	reindexconnect "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/reindex/reindex_v1connect"
	searchconnect "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/search/search_v1connect"
	"ui-health/handlers/reindex"
	"ui-health/handlers/search"
	"ui-health/handlers/validation"
	"ui-health/internal/aisearch"
	"ui-health/internal/codefacts"
	"ui-health/internal/services/manifestvalidation"
)

// A browser lease can inspect this application's own static UI and rehearse a
// dry-run reindex. Keep fix, cross-scenario, runtime and live search owners
// outside its route graph, including requests made through direct Connect.
func previewRoutes(logger *log.Logger, repoRoot string) func(devrouting.Workspace) http.Handler {
	return func(devrouting.Workspace) http.Handler {
		svc, err := aisearch.NewLocalPreview(repoRoot)
		if err != nil {
			return nil
		}
		spec, err := assessment.LoadSpecFromScenario(filepath.Join(repoRoot, "scenarios", "ui-health"))
		if err != nil {
			return nil
		}
		check := validation.NewConnectHandler(validation.Deps{Logger: logger, RepoRoot: repoRoot, MaturitySpec: spec, CodeFacts: codefacts.LocalOnly{}, Validator: manifestvalidation.New(repoRoot, logger)})
		routes := http.NewServeMux()
		routes.Handle("GET /health", health.New("ui-health-preview").Version("1.0.0").Handler())
		routes.Handle(validationconnect.ScenarioValidationServiceValidateScenarioProcedure, connect.NewUnaryHandler(validationconnect.ScenarioValidationServiceValidateScenarioProcedure, func(ctx context.Context, req *connect.Request[validationv1.ValidateScenarioRequest]) (*connect.Response[validationv1.ValidateScenarioResponse], error) {
			if req.Msg.GetScenario() != "ui-health" || req.Msg.GetPath() != "" || req.Msg.GetIncludeExecution() {
				return nil, connect.NewError(connect.CodePermissionDenied, errors.New("only static UI Health validation is available"))
			}
			return check.ValidateScenario(ctx, req)
		}))
		path, handler := searchconnect.NewSearchServiceHandler(search.NewConnectHandler(search.Deps{Logger: logger, Searcher: svc}))
		routes.Handle(path, handler)
		jobs := reindex.NewConnectHandler(reindex.Deps{Logger: logger, Reindexer: reindex.ServiceAdapter{Service: svc}})
		routes.Handle(reindexconnect.ReindexServiceReindexProcedure, connect.NewUnaryHandler(reindexconnect.ReindexServiceReindexProcedure, func(ctx context.Context, req *connect.Request[reindexv1.ReindexRequest]) (*connect.Response[reindexv1.ReindexResponse], error) {
			if !req.Msg.GetDryRun() || req.Msg.GetScenario() != "ui-health" {
				return nil, connect.NewError(connect.CodePermissionDenied, errors.New("isolated indexing requires a ui-health dry run"))
			}
			return jobs.Reindex(ctx, req)
		}))
		routes.Handle(reindexconnect.ReindexServiceReindexStatusProcedure, connect.NewUnaryHandler(reindexconnect.ReindexServiceReindexStatusProcedure, jobs.ReindexStatus))
		return routes
	}
}
