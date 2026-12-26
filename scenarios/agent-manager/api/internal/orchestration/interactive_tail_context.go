// Responsibility: resolve persisted per-run metadata into a scoped interactive-tail context.
package orchestration

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"agent-manager/internal/domain"
	"agent-manager/internal/orchestration/interactive"
	"agent-manager/internal/runstate"

	"github.com/google/uuid"
)

// loadInteractiveTailContext reuses the durable run-state owner for transcript
// rediscovery. Even if the metadata file is unavailable, the canonical run
// directory remains safe to use for Codex's run-scoped rollout search.
func loadInteractiveTailContext(ctx context.Context, runID uuid.UUID, resolveRoot func(context.Context) (string, error)) (interactive.TailContext, error) {
	root, err := resolveRoot(ctx)
	if err != nil {
		return interactive.TailContext{}, err
	}
	if strings.TrimSpace(root) == "" {
		return interactive.TailContext{}, fmt.Errorf("run state root resolver returned an empty path")
	}
	runDir, err := runstate.RunDir(root, runID)
	if err != nil {
		return interactive.TailContext{}, err
	}
	tailContext := interactive.TailContext{RunDir: runDir}
	snapshot, err := runstate.Load(runID, root)
	if err != nil {
		return tailContext, fmt.Errorf("load interactive run-state metadata: %w", err)
	}
	if snapshot.Meta.RunID != runID.String() {
		return tailContext, fmt.Errorf("interactive run-state metadata belongs to %q, want %q", snapshot.Meta.RunID, runID)
	}
	tailContext.WorkingDir = snapshot.Meta.WorkingDir
	tailContext.LaunchedAt = snapshot.Meta.StartedAt
	return tailContext, nil
}

func loadInteractiveTailContextForRun(ctx context.Context, run *domain.Run, resolveRoot func(context.Context) (string, error)) (interactive.TailContext, error) {
	if run == nil {
		return interactive.TailContext{}, fmt.Errorf("interactive run is required")
	}
	tailContext, err := loadInteractiveTailContext(ctx, run.ID, resolveRoot)
	if run.ResolvedConfig != nil && run.ResolvedConfig.RunnerType == domain.RunnerTypeCodex && strings.TrimSpace(tailContext.RunDir) == "" {
		if err != nil {
			return tailContext, fmt.Errorf("Codex interactive run requires its run-scoped transcript directory: %w", err)
		}
		return tailContext, fmt.Errorf("Codex interactive run requires its run-scoped transcript directory")
	}
	// App-server launches can retain only the run-scoped Codex directory.
	// Recover discovery inputs from the durable row only for a bound native
	// session. Discovery and replay still have to prove the exact thread.
	if errors.Is(err, os.ErrNotExist) && run.ResolvedConfig != nil && run.ResolvedConfig.RunnerType == domain.RunnerTypeCodex &&
		run.GoalDelivery == interactive.GoalDeliveryNativeVerified && run.SessionID != "" && run.WebConsoleSessionID != "" &&
		run.StartedAt != nil && filepath.IsAbs(tailContext.RunDir) {
		root := filepath.Join(tailContext.RunDir, "codex", "sessions")
		relative, relErr := filepath.Rel(root, run.TranscriptPath)
		if relErr == nil && filepath.IsLocal(relative) && relative != "." {
			tailContext.LaunchedAt = *run.StartedAt
			return tailContext, nil
		}
	}
	return tailContext, err
}
