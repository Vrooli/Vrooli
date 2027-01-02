package wiring

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"agent-manager/internal/config"
	"agent-manager/internal/handlers"
	"agent-manager/internal/orchestration"

	"github.com/google/uuid"
	repocontract "github.com/vrooli/repo-contract-go"
)

const researchDispatchProfileKey = "research-desk/commission-manager"

type managedResearchDispatcher struct {
	owner    *orchestration.Orchestrator
	config   orchestration.ResearchDispatchConfig
	callback *handlers.ResearchDispatchCallback
}

// Dispatch remains unavailable until the declared Desk-owned profile is
// reconciled and its reverse service credential is issued.
func newManagedResearchDispatcher(owner *orchestration.Orchestrator) handlers.ManagedResearchDispatcher {
	if owner == nil {
		return nil
	}
	project, err := config.RepoRoot()
	if err != nil {
		return nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	root, err := repocontract.VrooliUserRoot(home)
	if err != nil {
		return nil
	}
	return managedResearchDispatcher{owner: owner, callback: handlers.NewResearchDispatchCallback(), config: orchestration.ResearchDispatchConfig{
		ResearchHome: filepath.Join(root, "research"), ProjectRoot: project, ProfileKey: researchDispatchProfileKey,
	}}
}

func (d managedResearchDispatcher) ReadyFor(ctx context.Context, runner, handoff string) error {
	cfg := d.route(runner)
	cfg.HandoffContract = handoff
	runtimeErr := d.owner.ResearchDispatchEffectReady(ctx, cfg)
	if err := d.callback.Ready(ctx); err != nil {
		return errors.Join(runtimeErr, &orchestration.DispatchReadinessError{Reason: "callback_unavailable", Err: err})
	}
	return runtimeErr
}

func (d managedResearchDispatcher) Dispatch(ctx context.Context, request orchestration.ResearchDispatchRequest, callbackID uuid.UUID) (handlers.ManagedResearchDispatchReceipt, error) {
	if err := d.callback.Ready(ctx); err != nil {
		return handlers.ManagedResearchDispatchReceipt{}, err
	}
	return d.owner.DispatchResearchCommission(ctx, d.route(request.Runner), request, d.callback.Approver(callbackID))
}

func (d managedResearchDispatcher) route(runner string) orchestration.ResearchDispatchConfig {
	cfg := d.config
	cfg.Runner = runner
	if runner == "opencode" {
		cfg.ProfileKey += "-opencode"
	}
	return cfg
}
