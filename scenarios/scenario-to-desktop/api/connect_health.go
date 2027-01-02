package main

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"scenario-to-desktop-api/build"
	"scenario-to-desktop-api/componentrelease"
	"scenario-to-desktop-api/deploy"
	"scenario-to-desktop-api/desktopoptimize"
	"scenario-to-desktop-api/evidence"
	"scenario-to-desktop-api/generation"
	"scenario-to-desktop-api/pipeline"
	"scenario-to-desktop-api/records"
	"scenario-to-desktop-api/shared/connecterrors"
	"scenario-to-desktop-api/signing"
	"scenario-to-desktop-api/smoketest"
	"scenario-to-desktop-api/state"
	"scenario-to-desktop-api/system"
	"scenario-to-desktop-api/tasks"
	"scenario-to-desktop-api/telemetry"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain/domainconnect"
	optimizationconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/optimization/optimizationconnect"
	"github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/pipeline/pipelineconnect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/shared"
	"github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/shared/sharedconnect"
	"google.golang.org/protobuf/types/known/timestamppb"

	preflightdomain "scenario-to-desktop-api/preflight"
)

type healthConnectService struct{}

func (healthConnectService) Check(_ context.Context, _ *connect.Request[sharedv1.HealthCheckRequest]) (*connect.Response[sharedv1.HealthCheckResponse], error) {
	return connect.NewResponse(&sharedv1.HealthCheckResponse{
		Status:    "healthy",
		CheckedAt: timestamppb.New(time.Now()),
		Service:   "scenario-to-desktop-api",
	}), nil
}

func (s *Server) registerConnectHandlers() {
	options := []connect.HandlerOption{connect.WithInterceptors(connecterrors.Interceptor())}
	path, handler := sharedconnect.NewHealthServiceHandler(healthConnectService{}, options...)
	s.router.PathPrefix(path).Handler(handler)

	path, handler = domainconnect.NewDocumentationServiceHandler(documentationConnectService{server: s}, options...)
	s.router.PathPrefix(path).Handler(handler)

	path, handler = domainconnect.NewOperationsServiceHandler(operationsConnectService{server: s, scenarioHandler: s.scenarioHandler}, options...)
	s.router.PathPrefix(path).Handler(handler)

	path, handler = optimizationconnect.NewDesktopOptimizationServiceHandler(desktopoptimize.ConnectService{}, options...)
	s.router.PathPrefix(path).Handler(handler)

	path, handler = pipelineconnect.NewPipelineServiceHandler(pipeline.NewConnectService(s.pipelineHandler, s.candidateArtifacts), options...)
	pipelineConnectHandler := handler
	authConfig, authErr := authn.FromEnvironment(os.Getenv)
	// Personal-local profiles omit the bearer provider. The DM builder
	// still authenticates with its declared service-token audience.
	authConfig = authConfig.WithScenarioAuthenticator("scenario-to-desktop")
	pipelineHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A release staging call on Run carries its own, narrower service
		// credential. The orchestrator checks the verified context on every
		// entry point, including replay. Ordinary private builds stay local.
		stageRequest := r.URL.Path == pipelineconnect.PipelineServiceRunProcedure && r.Header.Get("Authorization") != ""
		if !stageRequest && r.URL.Path != pipelineconnect.PipelineServiceMaterializeCandidateArtifactProcedure {
			pipelineConnectHandler.ServeHTTP(w, r)
			return
		}
		if authErr != nil {
			http.Error(w, "candidate artifact authentication is unavailable", http.StatusServiceUnavailable)
			return
		}
		authn.Middleware(authConfig)(pipelineConnectHandler).ServeHTTP(w, r)
	})
	s.router.PathPrefix(path).Handler(pipelineHandler)

	path, handler = domainconnect.NewSystemServiceHandler(system.NewConnectService(s.systemHandler), options...)
	s.router.PathPrefix(path).Handler(handler)

	path, handler = domainconnect.NewConfigServiceHandler(generation.NewConnectService(s.configAnalyzer), options...)
	s.router.PathPrefix(path).Handler(handler)

	path, handler = domainconnect.NewSigningServiceHandler(signing.NewConnectService(s.signingHandler), options...)
	s.router.PathPrefix(path).Handler(handler)

	path, handler = domainconnect.NewBuildServiceHandler(build.NewConnectService(s.buildHandler), options...)
	s.router.PathPrefix(path).Handler(handler)

	path, handler = domainconnect.NewSmokeTestServiceHandler(smoketest.NewConnectService(s.smokeTestService, s.smokeTestStore, s.smokeTestCancels), options...)
	s.router.PathPrefix(path).Handler(handler)

	path, handler = domainconnect.NewPreflightServiceHandler(preflightdomain.NewConnectService(s.preflightService), options...)
	s.router.PathPrefix(path).Handler(handler)

	if s.taskSvc != nil {
		path, handler = domainconnect.NewTaskServiceHandler(tasks.NewConnectService(s.taskSvc), options...)
		s.router.PathPrefix(path).Handler(handler)
	}

	if s.liveDesktopService != nil && s.capturesService != nil {
		path, handler = domainconnect.NewEvidenceServiceHandler(evidence.NewConnectService(s.liveDesktopService, s.capturesService), options...)
		s.router.PathPrefix(path).Handler(handler)
	}

	if s.stateHandler != nil {
		path, handler = domainconnect.NewStateServiceHandler(state.NewConnectService(s.stateHandler), options...)
		s.router.PathPrefix(path).Handler(handler)
	}

	if s.telemetryHandler != nil {
		path, handler = domainconnect.NewTelemetryServiceHandler(telemetry.NewConnectService(s.telemetryHandler), options...)
		s.router.PathPrefix(path).Handler(handler)
	}

	if s.recordsHandler != nil {
		path, handler = domainconnect.NewDesktopRecordsServiceHandler(records.NewConnectService(s.recordsHandler), options...)
		s.router.PathPrefix(path).Handler(handler)
	}

	if s.deployHandler != nil {
		path, handler = domainconnect.NewAppReleaseServiceHandler(componentrelease.NewConnectService(componentrelease.Deps{
			Target:      s.deployHandler.Target,
			Website:     func(target *deploy.DeployTarget) componentrelease.Website { return deploy.Website(target) },
			Signer:      componentrelease.VrooliSigner{},
			TrustAnchor: filepath.Join(detectVrooliRoot(), "install", "vrooli-release.pub"),
		}), options...)
		appReleaseHandler := handler
		s.router.PathPrefix(path).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if authErr != nil {
				http.Error(w, "nobody can be recognized right now, so nothing can be published", http.StatusServiceUnavailable)
				return
			}
			authn.Middleware(authConfig)(appReleaseHandler).ServeHTTP(w, r)
		})

		path, handler = domainconnect.NewDeployTargetServiceHandler(deploy.NewConnectService(s.deployHandler), options...)
		s.router.PathPrefix(path).Handler(handler)
	}
}
