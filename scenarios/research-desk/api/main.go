package main

import (
	"log"
	"os"

	"github.com/vrooli/vrooli/packages/credential-authority-go/eventpublishing"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/preflight"
	"github.com/vrooli/api-core/schedule"
	apiserver "github.com/vrooli/api-core/server"

	"research-desk/handlers/activityapi"
	"research-desk/handlers/capabilitiesapi"
	"research-desk/handlers/healthapi"
	"research-desk/handlers/launchapi"
	"research-desk/handlers/operatorapi"
	"research-desk/internal/server"
)

func main() {
	// Preflight runs first so the binary can re-exec itself after a
	// stale-source rebuild before any listener opens.
	if preflight.Run(preflight.Config{ScenarioName: "research-desk"}) {
		return
	}
	eventpublishing.Register()

	w := newWiring(os.Getenv)
	srv := server.New(
		server.Deps{Clock: schedule.System(), Logger: log.Default()},
		healthapi.Module(healthapi.Deps{ResearchHome: w.researchHomeReadable, WebConsoleAccess: w.webConsoleAccess, Service: "research-desk-api", Version: w.version}),
		capabilitiesapi.Module(w.registry),
		activityapi.Module(activityapi.Deps{Reader: w.reader, ManagedReview: w.launch.ManagedReview, Looks: w.writer, Routes: w.routes, WebConsoleAccess: w.webConsoleAccess, EntryChars: w.entryChars, RunTrees: w.runTrees, RunResults: w.runTrees, ReachReceipts: w.reachReceipts, RunArtifacts: w.runTrees, LandingDimensions: w.landingDimensions, ReadSupervisionEpisode: w.readSupervisionEpisode, ListSupervisionEpisodeIDs: w.listSupervisionEpisodeIDs, Logger: log.Default()}),
		operatorapi.Module(operatorapi.Deps{ResearchDir: w.homeConfig.ResearchDir, Reader: w.reader, Writer: w.writer, Courier: w.courier, Clock: schedule.System()}),
		launchapi.Module(launchapi.Deps{ResearchDir: w.homeConfig.ResearchDir, Service: w.launch, ManagedApproval: w.managed.Approval, ManagedHandoff: w.managed.Handoff, Automatic: w.automaticLaunch, Logger: log.Default()}),
	)

	stop := w.start()

	authConfig, err := authn.FromEnvironment(os.Getenv)
	if err != nil {
		log.Fatalf("authentication configuration failed: %v", err)
	}
	// Verify the reverse dispatch callback with the Desk audience even on local hosts.
	authConfig = authConfig.WithScenarioAuthenticator("research-desk")
	// Even without external providers, the passive middleware converts the
	// verified agent provenance and its separate operation proof to the shared
	// principal contract. Skipping it makes approved agent grants unusable.
	if err := apiserver.Run(apiserver.Config{Handler: srv.Handler(), Authentication: &authConfig, Cleanup: stop}); err != nil {
		log.Fatalf("server error: %v", err)
	}
}
