package artifacts

import (
	"context"
	"io"
	"log"
	"net/http"

	"vrooli-bridge/handlers/runaccess"
	internalartifacts "vrooli-bridge/internal/artifacts"
	"vrooli-bridge/internal/dispatch"
	internalmachines "vrooli-bridge/internal/machines"
	"vrooli-bridge/internal/module"
	"vrooli-bridge/internal/nodeauth"
	"vrooli-bridge/internal/registry"
	internalruns "vrooli-bridge/internal/runs"

	"github.com/vrooli/api-core/nodereach/jobcase"
	"github.com/vrooli/api-core/schedule"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/discovery"

	artifactsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/artifacts/artifacts_v1connect"
)

// Module returns the artifacts domain's contribution to the API: the generated
// Connect-RPC ArtifactsService handler. The artifacts domain ships non-git
// artifacts to nodes via device-sync-hub directed delivery (OT-P1-003); this
// module is the single place its proto-free seams are bound to the concrete
// registry (revocation) and the device-sync-hub directed-delivery client. Whole
// folders use folderService instead, whose contents nodes move on FolderRoute. It
// owns its own durable distributions table, so it re-exports Schema().
type ArtifactReceiptRecorder interface {
	RecordDeliveryReceipt(context.Context, internalartifacts.DeliveryReceipt) error
}

func Module(db internalartifacts.SQLExecutor, clk schedule.Clock, registrySvc registry.Service, runsSvc internalruns.Service, verifier *nodeauth.Verifier, logger *log.Logger, placementPusher ArtifactPlacementPusher, folderService *internalartifacts.FolderService, cases *runaccess.Access) (module.Module, ArtifactReceiptRecorder, internalartifacts.Service, *internalartifacts.ClosureShipmentService) {
	svc := internalartifacts.NewService(
		internalartifacts.NewSQLiteRepository(db, clk),
		nodeReaderAdapter{svc: registrySvc},
		newDeviceSyncDelivery(placementPusher),
		clk,
		internalartifacts.WithProducedRepository(internalartifacts.NewSQLiteProducedRepository(db, clk)),
		internalartifacts.WithRunReader(runReaderAdapter{svc: runsSvc, cases: cases}),
	)
	closureShipments := internalartifacts.NewClosureShipmentService(internalartifacts.NewSQLiteClosureShipmentRepository(db), nil, clk.Now)
	machineSvc := internalmachines.NewService(internalmachines.NewSQLiteRepository(db, clk))
	selectionVerifier := onboardingSelectionVerifier{resolve: func(ctx context.Context) (string, error) {
		return discovery.ResolveScenarioURLDefault(ctx, "vrooli-onboarding")
	}}
	closureShipments.AuthorizeSelection = selectionVerifier.Authorize
	closureShipments.TargetPolicy = func(ctx context.Context, shipment internalartifacts.ClosureShipment) error {
		return validateClosureTarget(ctx, shipment, nodeReaderAdapter{svc: registrySvc}, machineSvc)
	}
	var closurePusher internalartifacts.ClosureShipmentFramePusher
	if p, ok := placementPusher.(ClosureShipmentPusher); ok {
		closurePusher = p
	}
	closureCoordinator := internalartifacts.NewClosureShipmentCoordinator(closureShipments, closurePusher, func(ctx context.Context, source string) (io.ReadCloser, error) {
		return internalartifacts.OpenClosureSource(ctx, source, http.DefaultClient)
	})
	path, handler := artifactsconnect.NewArtifactsServiceHandler(NewConnectHandler(Deps{
		Service: svc, ClosureShipments: closureCoordinator, Cases: cases,
		Verifier: verifier, Logger: logger, Folders: folderService,
	}))
	return module.Module{
		Name: "artifacts",
		Mount: func(r *mux.Router) {
			connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: handler})
			r.PathPrefix(FolderRoute).Handler(folderContents(folderService, verifier))
		},
		Endpoints: Endpoints,
	}, svc, svc, closureShipments
}

type runReaderAdapter struct {
	svc   internalruns.Service
	cases *runaccess.Access
}

var _ internalartifacts.RunReader = runReaderAdapter{}

func (a runReaderAdapter) GetRunTarget(ctx context.Context, id string) (internalartifacts.RunTarget, error) {
	run, err := a.svc.Lookup(ctx, id)
	if err != nil {
		return internalartifacts.RunTarget{}, err
	}
	target := internalartifacts.RunTarget{ID: run.ID, NodeID: run.NodeID}
	if run.HasCaseFingerprint() {
		// Deny undeclared, late and post-cancellation uploads. Even the
		// authenticated node cannot replace a completed case's evidence.
		target.Limit = &internalartifacts.RunOutputLimit{}
		review, reviewErr := a.cases.Review(ctx, run, false)
		_, outputs, manifestErr := dispatch.BuildManifest()
		output, ok := dispatch.CaseOutput(run.Verb, outputs[run.Verb])
		if reviewErr == nil && manifestErr == nil && ok && (run.Verb == jobcase.Validate || run.Verb == jobcase.QualifyWindows || run.Verb == jobcase.LifecycleQualify) &&
			run.Status == internalruns.StatusRunning && !run.PushedAt.IsZero() && run.CancelRequestedAt.IsZero() {
			target.Limit = &internalartifacts.RunOutputLimit{Name: output.Name, MediaType: output.MediaType, MaxBytes: output.MaxBytes, Until: review.Until}
		}
	}
	return target, nil
}

// Schema re-exports the artifacts domain's SQL contribution so the modules
// registry collects endpoint descriptors and schema from one handler package.
func Schema() string { return internalartifacts.Schema() }
