package models

import (
	"context"
	"fmt"
	"os"

	"github.com/vrooli/vrooli/resources/ollama/cli/internal/variantjobs"
)

// ownerVariantRunner wires the managed worker lazily. It checks for the real
// LM7 owner interface before opening the ledger or capacity broker, so the
// absent default authority produces no writes, claims, or subprocesses.
type ownerVariantRunner struct {
	getEnv func(string) string
	stage  variantjobs.StageAuthority
}

func (r ownerVariantRunner) Run(ctx context.Context, jobID string) (variantjobs.Record, error) {
	stage := r.stage
	if stage == nil {
		stage = variantjobs.UnsupportedStageAuthority{}
	}
	if err := stage.Present(ctx); err != nil {
		return variantjobs.Record{}, variantjobs.ErrLM7StageAuthorityUnavailable
	}
	store, err := OpenVariantJobStore()
	if err != nil {
		return variantjobs.Record{}, err
	}
	admitter, closeBroker, err := variantjobs.NewSharedWorkerAdmitter(ctx, nil)
	if err != nil {
		return variantjobs.Record{}, fmt.Errorf("open managed variant capacity admission: %w", err)
	}
	defer closeBroker()
	getEnv := r.getEnv
	if getEnv == nil {
		getEnv = os.Getenv
	}
	return (variantjobs.QuantizeRunner{Deps: variantjobs.WorkerDeps{Store: store, Stage: stage, Admitter: admitter, Processes: variantjobs.ExecSupervisor{}, ResourceDataDir: getEnv("RESOURCE_DATA_DIR")}}).Run(ctx, jobID)
}

var _ interface {
	Run(context.Context, string) (variantjobs.Record, error)
} = ownerVariantRunner{}
