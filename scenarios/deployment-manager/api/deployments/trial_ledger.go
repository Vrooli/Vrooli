package deployments

import "context"

type trialLedger interface {
	BindTrial(ctx context.Context, key string, artifactID int64) error
	ConfirmTrial(ctx context.Context, app, profile, version string, revision, artifactID int64, state string) error
}

func (o *Orchestrator) WithTrialLedger(l trialLedger) { o.trialLedger = l }
