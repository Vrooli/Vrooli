package wiring

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"agent-manager/internal/config"
	"agent-manager/internal/handlers"
	"agent-manager/internal/orchestration"

	"github.com/google/uuid"
	repocontract "github.com/vrooli/repo-contract-go"
)

type managedResearchDispatcher struct {
	owner    *orchestration.Orchestrator
	config   orchestration.ResearchDispatchConfig
	callback *handlers.ResearchDispatchCallback
}

// Dispatch remains unavailable until the deployment explicitly supplies the
// reviewed, Desk-owned profile and its reverse service credential is issued.
func newManagedResearchDispatcher(owner *orchestration.Orchestrator) handlers.ManagedResearchDispatcher {
	if owner == nil {
		return nil
	}
	profile, err := uuid.Parse(strings.TrimSpace(os.Getenv("VROOLI_RESEARCH_DISPATCH_PROFILE_ID")))
	if err != nil || profile == uuid.Nil {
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
		ResearchHome: filepath.Join(root, "research"), ProjectRoot: project, ProfileID: profile,
	}}
}

func (d managedResearchDispatcher) Ready(ctx context.Context) error {
	if err := d.owner.ResearchDispatchEffectReady(ctx, d.config); err != nil {
		return err
	}
	return d.callback.Ready(ctx)
}

func (d managedResearchDispatcher) Dispatch(ctx context.Context, request orchestration.ResearchDispatchRequest, callbackID uuid.UUID) (handlers.ManagedResearchDispatchReceipt, error) {
	return d.owner.DispatchResearchCommission(ctx, d.config, request, d.callback.Approver(callbackID))
}
