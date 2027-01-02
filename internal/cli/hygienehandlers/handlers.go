package hygienehandlers

import (
	"context"
	"io"
	"os"
	"strings"

	"github.com/vrooli/api-core/demand"
	hygieneapp "github.com/vrooli/vrooli/internal/app/hygiene"
	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/cli/hygienecli"
	"github.com/vrooli/vrooli/internal/cli/rootcli"
	"github.com/vrooli/vrooli/internal/clifreshness"
	"github.com/vrooli/vrooli/internal/cliout"
)

type hygieneService struct {
	root         string
	home         string
	ctx          context.Context
	demandClient demand.LeaseClient
}

type hygieneResponse struct {
	report hygieneapp.Report
	mode   hygienecli.OutputMode
}

//nolint:gocyclo // scope flags are intentionally explicit so mutually exclusive hygiene lanes remain unambiguous.
func Handler[C any](deps rootcli.HandlerDeps[C]) rootcli.Handler[C] {
	return handlerWithService(deps, func(root, home string) hygieneapp.Service {
		return hygieneapp.Service{Root: root, Home: home, DemandClient: verifiedDemandClient()}
	})
}

func handlerWithService[C any](deps rootcli.HandlerDeps[C], buildService func(root, home string) hygieneapp.Service) rootcli.Handler[C] {
	return rootcli.BindService(deps.Stdout,
		deps.OutputFormat,
		func(ctx C, _ cliout.Format) (hygieneService, error) {
			home, err := deps.HomeDir(ctx)
			if err != nil {
				return hygieneService{}, err
			}
			service := buildService(deps.Root(ctx), home)
			return hygieneService{root: service.Root, home: home, ctx: operationContext(ctx), demandClient: service.DemandClient}, nil
		},
		func(ctx C, args []string) (hygienecli.Request, error) {
			req, err := hygienecli.ParseRequest(args)
			if err != nil {
				return hygienecli.Request{}, rootcli.UsageErrorf("", "%s", err.Error())
			}
			return req, nil
		},
		func(service hygieneService, req hygienecli.Request) (hygieneResponse, error) {
			includeContract := !req.PlansOnly && !req.DriftOnly && !req.TidinessOnly
			includePlans := !req.ContractOnly && !req.DriftOnly && !req.TidinessOnly
			includeDrift := !req.PlansOnly && !req.ContractOnly && !req.NoDrift && !req.TidinessOnly
			includeFreshness := !req.PlansOnly && !req.ContractOnly && !req.DriftOnly && !req.NoFreshness && !req.TidinessOnly
			appService := buildService(service.root, service.home)
			appService.DemandClient = service.demandClient
			report, err := appService.RunContext(service.ctx, hygieneapp.Request{
				FixSafe:                 req.FixSafe,
				Plans:                   req.Plans,
				FailOn:                  req.FailOn,
				IncludePlans:            includePlans,
				IncludeContract:         includeContract,
				IncludeDrift:            includeDrift,
				IncludeFreshness:        includeFreshness,
				IncludeTidiness:         req.TidinessOnly || (!req.PlansOnly && !req.ContractOnly && !req.DriftOnly),
				RequirePlanProvider:     req.PlansOnly,
				RequireContractProvider: req.ContractOnly,
				RequireTidinessProvider: req.TidinessOnly,
			})
			if err != nil {
				return hygieneResponse{}, err
			}
			return hygieneResponse{report: report, mode: req.OutputMode}, nil
		},
		func(w io.Writer, format cliout.Format, response hygieneResponse) error {
			if err := hygienecli.Render(w, format, response.report, response.mode); err != nil {
				return err
			}
			if !response.report.Success {
				return rootcli.ExitCodeError{Code: 1, Silent_: true}
			}
			return nil
		},
	)
}

func operationContext(value any) context.Context {
	provider, ok := value.(interface{ OperationContext() context.Context })
	if !ok {
		return context.Background()
	}
	ctx := provider.OperationContext()
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

// verifiedDemandClient reuses this already-fresh CLI build for the hygiene
// providers' scoped demand leases. Without the inherited proof, each lease
// subprocess resolves and fingerprints the full root CLI module again.
func verifiedDemandClient() demand.LeaseClient {
	if !clifreshness.CurrentProcessVerified() {
		return nil
	}
	token := strings.TrimSpace(buildinfo.BuildContextFingerprint)
	if len(token) != 64 {
		return nil
	}
	executable, err := os.Executable()
	if err != nil || strings.TrimSpace(executable) == "" {
		return nil
	}
	return demand.Client{VrooliPath: executable, LocalRefreshToken: token}
}
