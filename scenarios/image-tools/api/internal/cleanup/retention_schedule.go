package cleanup

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"image-tools/internal/storage"

	"github.com/vrooli/api-core/retention"
	corestorage "github.com/vrooli/api-core/storage"
	"github.com/vrooli/vrooli/packages/scheduler"
)

// RetentionConfig wires the periodic owner loop.
type RetentionConfig struct {
	ManifestPath string
	Jobs         outputIndex
	Store        *storage.Store
	CacheRoot    string
	Logger       *slog.Logger
	// Interval between cycles (IMAGE_TOOLS_OUTPUT_RETENTION_INTERVAL).
	Interval time.Duration
	// StartupDelay runs the first cycle shortly after boot rather than a full
	// interval later; zero disables the early cycle.
	StartupDelay time.Duration
}

// StartOutputRetention starts the owner retention loop for managed job
// outputs. Storage-manager treats the entry's "custom" pruner as owner-enforced
// and reads the receipt this loop writes.
func StartOutputRetention(ctx context.Context, cfg RetentionConfig) error {
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	budget, err := OutputBudget(cfg.ManifestPath,
		os.Getenv("IMAGE_TOOLS_OUTPUT_RETENTION_MAX_AGE"),
		os.Getenv("IMAGE_TOOLS_OUTPUT_RETENTION_MAX_BYTES"))
	if err != nil {
		return err
	}
	thumbnailBudget, err := ThumbnailBudget(cfg.ManifestPath)
	if err != nil {
		return err
	}
	interval := cfg.Interval
	if raw := strings.TrimSpace(os.Getenv("IMAGE_TOOLS_OUTPUT_RETENTION_INTERVAL")); raw != "" {
		interval, err = time.ParseDuration(raw)
		if err != nil || interval <= 0 {
			return fmt.Errorf("invalid output retention interval %q", raw)
		}
	}
	if interval <= 0 {
		interval = 30 * time.Minute
	}
	namespace, err := corestorage.ScenarioNamespace("image-tools")
	if err != nil {
		return err
	}
	owner := OutputRetention{Jobs: cfg.Jobs, Store: cfg.Store}
	thumbnailOwner := ThumbnailRetention{Store: cfg.Store}
	cycle := func(ctx context.Context) error {
		cycleCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
		defer cancel()
		result, outputErr := owner.Prune(cycleCtx, budget)
		logger.Info("image-tools output retention cycle", "used_bytes", result.AfterBytes,
			"max_bytes", budget.MaxBytes, "max_age", budget.MaxAge, "freed_bytes", result.FreedBytes,
			"deleted", result.Deleted, "incomplete", result.Incomplete, "protected", result.ProtectedTotal(),
			"protected_reasons", result.ProtectedSummary(), "error", outputErr)
		thumbnailResult, thumbnailErr := thumbnailOwner.Prune(cycleCtx, thumbnailBudget)
		logger.Info("image-tools thumbnail retention cycle", "used_bytes", thumbnailResult.After.Bytes,
			"max_bytes", thumbnailBudget.MaxBytes, "max_age", thumbnailBudget.MaxAge,
			"freed_bytes", thumbnailResult.FreedBytes, "deleted", thumbnailResult.Deleted,
			"incomplete", thumbnailResult.Incomplete, "refused", thumbnailResult.Refused,
			"refused_reason", thumbnailResult.RefusedReason, "error", thumbnailErr)

		at := time.Now().UTC()
		var receiptErrors []error
		if receiptErr := RecordOutputReceipt(namespace, at, budget, result, outputErr); receiptErr != nil {
			receiptErrors = append(receiptErrors, receiptErr)
		}
		thumbnailReceiptErr := thumbnailErr
		if thumbnailReceiptErr == nil && thumbnailResult.OverBudget(thumbnailBudget) {
			thumbnailReceiptErr = fmt.Errorf("photo thumbnails over budget after cycle: used %d of %d bytes", thumbnailResult.After.Bytes, thumbnailBudget.MaxBytes)
		}
		if thumbnailReceiptErr == nil && thumbnailResult.Incomplete {
			thumbnailReceiptErr = errors.New("photo thumbnail retention incomplete; backlog remains")
		}
		if thumbnailReceiptErr == nil && thumbnailResult.Refused {
			thumbnailReceiptErr = fmt.Errorf("photo thumbnail retention refused: %s", thumbnailResult.RefusedReason)
		}
		if receiptErr := recordThumbnailReceipt(namespace, at, thumbnailBudget, thumbnailResult, thumbnailReceiptErr); receiptErr != nil {
			receiptErrors = append(receiptErrors, receiptErr)
		}
		cycleErr := errors.Join(OutputReceiptError(result, budget, outputErr), thumbnailReceiptErr)
		if receiptErr := retention.RecordEnforcementReceipt(namespace, at, cycleErr); receiptErr != nil {
			receiptErrors = append(receiptErrors, receiptErr)
		}
		receiptErrors = append(receiptErrors, cycleErr)
		return errors.Join(receiptErrors...)
	}
	runner := scheduler.New(interval, cycle)
	runner.Start(ctx)
	if cfg.StartupDelay > 0 {
		go func() {
			timer := time.NewTimer(cfg.StartupDelay)
			defer timer.Stop()
			select {
			case <-ctx.Done():
			case <-timer.C:
				_ = runner.RunOnce(ctx)
			}
		}()
	}
	logger.Info("image-tools output retention configured", "max_bytes", budget.MaxBytes,
		"max_age", budget.MaxAge, "thumbnail_max_bytes", thumbnailBudget.MaxBytes,
		"thumbnail_max_age", thumbnailBudget.MaxAge, "interval", interval, "namespace", namespace)
	if strings.TrimSpace(cfg.CacheRoot) != "" {
		if err := StartVideoExperimentRetention(ctx, cfg.ManifestPath,
			filepath.Join(cfg.CacheRoot, "video-experiments"), interval, cfg.StartupDelay, logger); err != nil {
			logger.Warn("image-tools video experiment retention disabled", "error", err)
		}
	}
	return nil
}
