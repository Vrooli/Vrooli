package lighthouse

import (
	"log"

	internallh "performance-health/internal/lighthouse"
	"performance-health/internal/module"

	"github.com/gorilla/mux"
	lighthousev1 "github.com/vrooli/vrooli/packages/proto/gen/go/performance-health/v1/lighthouse"
	lighthouseconnect "github.com/vrooli/vrooli/packages/proto/gen/go/performance-health/v1/lighthouse/lighthouse_v1connect"
)

// ProtoFile is the FileDescriptor backing the Connect-mounted LighthouseService.
var ProtoFile = lighthousev1.File_performance_health_v1_lighthouse_lighthouse_proto

// Module mounts the production Lighthouse CLI and per-page threshold policy.
func Module(logger *log.Logger, repoRoot string) module.Module {
	svc := internallh.NewService(&internallh.CLIRunner{RepoRoot: repoRoot})
	handler := NewHandler(svc, logger)
	path, connectHandler := lighthouseconnect.NewLighthouseServiceHandler(handler)
	return module.Module{
		Name: "lighthouse",
		Mount: func(r *mux.Router) {
			r.PathPrefix(path).Handler(connectHandler)
		},
		Endpoints: Endpoints,
	}
}

// Schema returns the empty schema: lighthouse owns no database tables.
func Schema() string { return "" }

// Endpoints is the static endpoint metadata for codegen and the parity test.
var Endpoints = []module.EndpointDescriptor{
	{
		ID:          "lighthouse_run_lighthouse",
		Path:        lighthouseconnect.LighthouseServiceRunLighthouseProcedure,
		Method:      "POST",
		Summary:     "Score a scenario's UI with Lighthouse",
		Description: "Measure configured pages or a single declared route via the private owner socket.",
		Category:    "lighthouse",
		Request:     &module.Schema{Type: "object", Properties: map[string]string{"scenario": "string", "path": "string", "routePath": "string", "coldLoads": "uint32"}},
		Response:    &module.Schema{Type: "object", Properties: map[string]string{"scenario": "string", "outcome": "LighthouseOutcome", "pages": "array<PageScore>", "reason": "string", "scope": "LighthouseScope", "routePath": "string", "coldLoads": "uint32"}},
		Errors:      []module.ErrorDesc{{Status: 400, Code: "invalid_argument", Description: "Scenario is missing"}, {Status: 500, Code: "internal", Description: "Lighthouse run failure"}},
	},
}
