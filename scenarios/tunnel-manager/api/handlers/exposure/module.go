package exposure

import (
	"log"
	"os"

	"tunnel-manager/internal/authz"
	"tunnel-manager/internal/cmdrunner"
	"tunnel-manager/internal/module"
	"tunnel-manager/internal/scenarioroot"

	"github.com/vrooli/api-core/schedule"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/database"

	exposureconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/exposure/exposure_v1connect"

	internalconfig "tunnel-manager/internal/config"
	internalexposure "tunnel-manager/internal/exposure"
	"tunnel-manager/internal/manifest"
)

// NewProductionService shares the route store and guarded tunnel writer
// with the access service. The API and scheduler must use this same broker.
func NewProductionService(db *database.RoutedDB, clk schedule.Clock, manifestReader manifest.Store, configSvc internalconfig.Service) internalexposure.Service {
	repo := internalexposure.NewSQLiteRepository(db, clk)

	if os.Getenv("VROOLI_DESKTOP_MODE") == "true" {
		return internalexposure.NewDesktopService(repo, manifestReader, configSvc, clk)
	}
	scenarioFiles := scenarioroot.New()
	ports := internalexposure.NewFilePortResolver(scenarioFiles)
	return internalexposure.NewService(
		repo,
		manifestReader,
		configSvc,
		// The runner shares the port resolver so it can skip the slow
		// `vrooli scenario start` shell when the scenario is already serving.
		internalexposure.NewCLIRunner(cmdrunner.Default, ports),
		ports,
		clk,
		// Auto-fix ranged scenarios into a free in-band fixed UI port via
		// structure-health on expose, and release TM-assigned ports on revoke.
		internalexposure.WithPortAssigner(
			&internalexposure.StructureHealthPortAssigner{},
			internalexposure.NewSQLitePortOwnership(db, clk),
		),
	)
}

func ModuleWithService(svc internalexposure.Service, logger *log.Logger) module.Module {
	connectPath, connectHandler := exposureconnect.NewExposureServiceHandler(NewConnectHandler(Deps{
		Service:    svc,
		Logger:     logger,
		Authorizer: authz.FromEnv(),
	}))
	return module.Module{
		Name: "exposure",
		Mount: func(r *mux.Router) {
			connectx.RegisterServices(r, connectx.ServiceMount{Path: connectPath, Handler: connectHandler})
		},
		Endpoints: Endpoints,
	}
}

// Schema re-exports internalexposure.Schema so the modules registry
// collects endpoint descriptors and schema from one symbol per handler.
func Schema() string { return internalexposure.Schema() }
