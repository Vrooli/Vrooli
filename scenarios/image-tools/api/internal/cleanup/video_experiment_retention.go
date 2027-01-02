package cleanup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/api-core/retention"
	corestorage "github.com/vrooli/api-core/storage"
	"github.com/vrooli/vrooli/packages/scheduler"
)

const VideoExperimentBudgetName = "video_experiments"

type videoExperimentReceipt struct {
	State string `json:"state"`
	Keep  bool   `json:"keep"`
}

// VideoExperimentRetention applies the bounded cache policy to experiment
// directories produced by record-video-experiment.py. A receipt is required
// and only terminal, unpinned runs are eligible; corrupt, unknown and running
// runs fail closed and remain for inspection.
type VideoExperimentRetention struct {
	Root string
}

func (r VideoExperimentRetention) Prune(ctx context.Context, budget retention.Budget) (retention.Result, error) {
	root := filepath.Clean(strings.TrimSpace(r.Root))
	if root == "." || !filepath.IsAbs(root) {
		return retention.Result{Budget: budget.Name, Incomplete: true}, errors.New("video experiment retention: absolute cache path is required")
	}
	if info, err := os.Lstat(root); err == nil && (info.Mode()&os.ModeSymlink != 0 || !info.IsDir()) {
		return retention.Result{Budget: budget.Name, Incomplete: true}, fmt.Errorf("video experiment retention: refusing non-directory or symlink root %s", root)
	} else if err != nil && !os.IsNotExist(err) {
		return retention.Result{Budget: budget.Name, Incomplete: true}, fmt.Errorf("video experiment retention: inspect root %s: %w", root, err)
	}
	pruner, err := retention.NewDirectoryPruner(retention.DirectoryConfig{
		Path:                   root,
		EntryDepth:             1,
		KeepLatest:             1,
		MaxItems:               8,
		MaxDeleteFraction:      0.25,
		DirectoryMtimeReliable: boolPtr(false),
		Eligible: func(_ context.Context, path string) (bool, error) {
			if !strings.HasPrefix(filepath.Base(path), "video-experiment-") {
				return false, nil
			}
			info, err := os.Lstat(path)
			if err != nil {
				if os.IsNotExist(err) {
					return false, nil
				}
				return false, err
			}
			if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				return false, nil
			}
			file, err := os.Open(filepath.Join(path, "receipt.json"))
			if err != nil {
				if os.IsNotExist(err) {
					return false, nil
				}
				return false, err
			}
			defer file.Close()
			var receipt videoExperimentReceipt
			if err := json.NewDecoder(file).Decode(&receipt); err != nil {
				return false, nil
			}
			if receipt.Keep {
				return false, nil
			}
			return receipt.State == "complete" || receipt.State == "failed", nil
		},
	})
	if err != nil {
		return retention.Result{Budget: budget.Name, Incomplete: true}, err
	}
	return pruner.Prune(ctx, budget)
}

func boolPtr(value bool) *bool { return &value }

func VideoExperimentBudget(manifestPath string) (retention.Budget, error) {
	specs, err := retention.LoadSpecs(retention.ScenarioConfig{ManifestPath: manifestPath})
	if err != nil {
		return retention.Budget{}, err
	}
	for _, spec := range specs {
		if spec.Budget.Name != VideoExperimentBudgetName {
			continue
		}
		budget, err := retention.ConfigureBudget(spec.Budget, "", "")
		if err != nil {
			return retention.Budget{}, err
		}
		if !budget.HasAgeBound() || !budget.HasByteBound() {
			return retention.Budget{}, fmt.Errorf("%s requires age and byte bounds", VideoExperimentBudgetName)
		}
		return budget, nil
	}
	return retention.Budget{}, fmt.Errorf("%s retention declaration is required", VideoExperimentBudgetName)
}

// StartVideoExperimentRetention starts the owner loop for the recorder's cache.
// Research-worthy runs are marked --keep and promoted to their research home.
func StartVideoExperimentRetention(ctx context.Context, manifestPath, root string, interval, startupDelay time.Duration, logger *slog.Logger) error {
	if strings.TrimSpace(root) == "" {
		return errors.New("video experiment retention: cache root is required")
	}
	if logger == nil {
		logger = slog.Default()
	}
	budget, err := VideoExperimentBudget(manifestPath)
	if err != nil {
		return err
	}
	if interval <= 0 {
		interval = 30 * time.Minute
	}
	if startupDelay <= 0 {
		startupDelay = 2 * time.Minute
	}
	namespace, err := corestorage.ScenarioNamespace("image-tools")
	if err != nil {
		return err
	}
	owner := VideoExperimentRetention{Root: root}
	cycle := func(ctx context.Context) error {
		cycleCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		result, cycleErr := owner.Prune(cycleCtx, budget)
		logger.Info("image-tools video experiment retention cycle", "used_bytes", result.After.Bytes,
			"max_bytes", budget.MaxBytes, "max_age", budget.MaxAge, "freed_bytes", result.FreedBytes,
			"deleted", result.Deleted, "incomplete", result.Incomplete, "refused", result.Refused,
			"refused_reason", result.RefusedReason, "error", cycleErr)
		if receiptErr := retention.RecordEnforcementReceipt(namespace+"/video-experiments", time.Now().UTC(), cycleErr); receiptErr != nil {
			return errors.Join(cycleErr, receiptErr)
		}
		return cycleErr
	}
	runner := scheduler.New(interval, cycle)
	runner.Start(ctx)
	go func() {
		timer := time.NewTimer(startupDelay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
		case <-timer.C:
			_ = runner.RunOnce(ctx)
		}
	}()
	logger.Info("image-tools video experiment retention configured", "root", root, "max_bytes", budget.MaxBytes,
		"max_age", budget.MaxAge, "interval", interval)
	return nil
}
