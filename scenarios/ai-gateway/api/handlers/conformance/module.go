package conformance

import (
	"log"
	"path/filepath"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/maturity-go/assessment"
	conformancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/conformance"
	conformanceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/conformance/conformance_v1connect"
	scenariovalidationconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1/scenariovalidationv1connect"

	internalconformance "ai-gateway/internal/conformance"
	"ai-gateway/internal/module"
)

var ProtoFile = conformancev1.File_ai_gateway_v1_conformance_conformance_proto

func Module(logger *log.Logger, repoRoot string, deps ...Deps) module.Module {
	d := firstDeps(deps)
	d = withRepositoryDefaults(d, repoRoot)
	d = withDefaultModelEvalSource(d)
	d, describer := withMaturityAssessment(d, logger, repoRoot)
	return registerServices(NewConnectHandler(d), describer, d.CandidateEvalForwarder)
}

func firstDeps(deps []Deps) Deps {
	if len(deps) == 0 {
		return Deps{}
	}
	return deps[0]
}

func withRepositoryDefaults(d Deps, repoRoot string) Deps {
	if repoRoot != "" {
		if d.ScenarioDir == "" {
			d.ScenarioDir = filepath.Join(repoRoot, "scenarios", "ai-gateway")
		}
		if d.ModelPolicyPath == "" {
			d.ModelPolicyPath = filepath.Join(repoRoot, "resources", "ollama", "model-policy.json")
		}
		if d.TaskRoleCatalogPath == "" {
			d.TaskRoleCatalogPath = filepath.Join(repoRoot, "scenarios", "ai-gateway", "config", "inference-role-catalog.json")
		}
	}
	return d
}

func withDefaultModelEvalSource(d Deps) Deps {
	if d.ModelEvalSource == nil {
		d.ModelEvalSource = internalconformance.NewDiscoveredSearchHubModelEvalSource(discovery.ResolveScenarioURLDefault, nil)
	}
	if d.ModelEvalExecutor == nil {
		d.ModelEvalExecutor = &DiscoveredAgentManagerModelEvalExecutor{}
	}
	if d.CandidateEvalForwarder == nil {
		d.CandidateEvalForwarder = &DiscoveredCandidateEvalForwarder{}
	}
	return d
}

func withMaturityAssessment(d Deps, logger *log.Logger, repoRoot string) (Deps, assessment.Describer) {
	// DescribeProvider answers readiness from this provider's own descriptor,
	// so a readiness probe no longer costs a full target analysis. A load
	// failure yields the zero Describer, which reports Unimplemented and makes
	// consumers fall back to the legacy probe.
	var describer assessment.Describer
	if repoRoot != "" {
		describer, _ = assessment.LoadDescriber(filepath.Join(repoRoot, "scenarios", "ai-gateway"))
	}
	if d.MaturitySpec == nil && repoRoot != "" {
		spec, err := assessment.LoadSpecFromScenario(filepath.Join(repoRoot, "scenarios", "ai-gateway"))
		if err != nil && logger != nil {
			logger.Printf("conformance: maturity assessment disabled: %v", err)
		}
		d.MaturitySpec = spec
	}
	return d, describer
}

func registerServices(handler *connectHandler, describer assessment.Describer, candidateEval CandidateEvalForwarder) module.Module {
	connectPath, connectHandler := conformanceconnect.NewConformanceServiceHandler(handler)
	sharedPath, sharedHandler := scenariovalidationconnect.NewScenarioValidationServiceHandler(assessment.Serve(handler, describer))
	return module.Module{
		Name: "conformance",
		Mount: func(r *mux.Router) {
			registerCandidateEvalRoute(r, candidateEval, handler.readModelEvalReadiness)
			connectx.RegisterServices(r, connectx.ServiceMount{Path: connectPath, Handler: connectHandler})
			connectx.RegisterServices(r, connectx.ServiceMount{Path: sharedPath, Handler: sharedHandler})
		},
		Endpoints: Endpoints,
	}
}

func Schema() string { return "" }
