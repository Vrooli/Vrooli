package workflow

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/replay"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/retention"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/storage"
)

// ExportToFolder exports execution timeline and all related artifacts to a
// structured folder. It fetches the timeline, builds a pure ExportPlan via
// BuildExportPlan, and materializes it via WriteExportPlan — keeping
// content generation (pure) cleanly separated from I/O.
func (s *WorkflowService) ExportToFolder(ctx context.Context, executionID uuid.UUID, outputDir string, storageClient storage.StorageInterface) error {
	release := retention.BeginEvidenceActivity("execution:" + executionID.String())
	defer release()
	execution, err := s.repo.GetExecution(ctx, executionID)
	if err != nil {
		return fmt.Errorf("failed to get execution: %w", err)
	}

	workflow, err := s.repo.GetWorkflow(ctx, execution.WorkflowID)
	if err != nil {
		return fmt.Errorf("failed to get workflow: %w", err)
	}

	timeline, err := replay.NewTimelineLoader(s.repo).LoadTimeline(ctx, executionID)
	if err != nil {
		return fmt.Errorf("failed to get timeline: %w", err)
	}

	plan, err := BuildExportPlan(timeline, workflow.Name, execution.ErrorMessage)
	if err != nil {
		return err
	}

	storageClient, err = storage.ExecutionObjects(ctx, storageClient, s.recordings)
	if err != nil {
		return err
	}
	if err := WriteExportPlan(ctx, plan, outputDir, storageClient); err != nil {
		return err
	}

	// This operation materializes a folder. Only evidence writers and
	// capture publication own storage receipts or create object copies.
	if err := s.exportPerformanceArtifacts(ctx, executionID, outputDir); err != nil {
		return fmt.Errorf("export performance artifacts: %w", err)
	}

	// The accessibility-tree snapshot is likewise driver-written into the
	// artifact root. Copy it flat into the export folder as accessibility.json
	// so the capture handler's accessibility fileProducer (and inline read)
	// can surface it.
	if err := s.exportAccessibilityArtifacts(ctx, executionID, outputDir); err != nil {
		return fmt.Errorf("export accessibility artifacts: %w", err)
	}

	// Finalized browser recordings live beside other driver artifacts. Export
	// them into the same folder consumed by capture producers.
	if err := s.exportVideoArtifacts(ctx, executionID, outputDir); err != nil {
		return fmt.Errorf("export video artifacts: %w", err)
	}

	return nil
}

// exportVideoArtifacts copies finalized Playwright recordings from the
// execution artifact root into outputDir/videos. A missing source directory is expected when the
// run did not request video or recording degraded gracefully.
func (s *WorkflowService) exportVideoArtifacts(ctx context.Context, executionID uuid.UUID, outputDir string) error {
	if s.recordings == nil {
		return nil
	}
	root, err := s.executionRoot(ctx)
	if err != nil {
		return err
	}
	srcDir := filepath.Join(root, executionID.String(), "artifacts", "videos")
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read videos dir: %w", err)
	}

	var destDir string
	for _, entry := range entries {
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".webm") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return fmt.Errorf("stat video %q: %w", entry.Name(), err)
		}
		if !info.Mode().IsRegular() {
			continue
		}
		if destDir == "" {
			destDir = filepath.Join(outputDir, "videos")
			if err := os.MkdirAll(destDir, 0o755); err != nil {
				return fmt.Errorf("create videos dir: %w", err)
			}
		}
		srcPath := filepath.Join(srcDir, entry.Name())
		if err := storage.CopyArtifactFile(srcPath, filepath.Join(destDir, entry.Name())); err != nil {
			return fmt.Errorf("copy video %q: %w", entry.Name(), err)
		}
	}
	return nil
}

// accessibilitySnapshotFile is the canonical filename the driver emits into
// the execution's artifacts/accessibility directory, and the flat name the
// capture handler reads back from the export folder.
const accessibilitySnapshotFile = "accessibility.json"

// exportAccessibilityArtifacts copies the driver-written AX-tree snapshot from
// the execution artifact root into outputDir/accessibility.json . The driver
// creates the source only for runs that requested an AX snapshot.
func (s *WorkflowService) exportAccessibilityArtifacts(ctx context.Context, executionID uuid.UUID, outputDir string) error {
	if s.recordings == nil {
		return nil
	}
	root, err := s.executionRoot(ctx)
	if err != nil {
		return err
	}
	srcPath := filepath.Join(root, executionID.String(), "artifacts", "accessibility", accessibilitySnapshotFile)
	if _, err := os.Stat(srcPath); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("stat accessibility snapshot: %w", err)
	}

	if err := storage.CopyArtifactFile(srcPath, filepath.Join(outputDir, accessibilitySnapshotFile)); err != nil {
		return fmt.Errorf("copy accessibility snapshot: %w", err)
	}
	return nil
}

// performanceArtifactFiles are the canonical filenames the driver emits into
// the execution's artifacts/performance directory.
var performanceArtifactFiles = []string{"performance.json", "performance.web-vitals.json", processTreeFile}

// exportPerformanceArtifacts publishes trace, Web Vitals and bounded process
// evidence from the execution artifact root into outputDir/performance.
// The driver creates the source directory for performance captures.
func (s *WorkflowService) exportPerformanceArtifacts(ctx context.Context, executionID uuid.UUID, outputDir string) error {
	if s.recordings == nil {
		return nil
	}
	root, err := s.executionRoot(ctx)
	if err != nil {
		return err
	}
	srcDir := filepath.Join(root, executionID.String(), "artifacts", "performance")
	if _, err := os.Stat(srcDir); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("stat performance dir: %w", err)
	}

	destDir := filepath.Join(outputDir, "performance")
	for _, name := range performanceArtifactFiles {
		srcPath := filepath.Join(srcDir, name)
		info, err := os.Lstat(srcPath)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("invalid performance artifact %s", name)
		}
		if err := os.MkdirAll(destDir, 0o755); err != nil {
			return fmt.Errorf("create performance dir: %w", err)
		}
		destPath := filepath.Join(destDir, name)
		if name == processTreeFile {
			err = exportProcessTree(executionID, srcPath, destPath)
		} else {
			err = storage.CopyArtifactFile(srcPath, destPath)
		}
		if err != nil {
			return fmt.Errorf("export %s: %w", name, err)
		}
	}
	return nil
}

// WriteExportPlan is the I/O half of ExportToFolder: it validates and
// prepares the output directory and writes the plan. Historical objects may
// be missing. Storage outages or invalid receipts must fail the export.
func WriteExportPlan(ctx context.Context, plan *ExportPlan, outputDir string, storageClient storage.StorageInterface) error {
	if err := validateAndPrepareOutputDir(outputDir); err != nil {
		return fmt.Errorf("invalid output directory: %w", err)
	}

	for _, f := range plan.Files {
		full := filepath.Join(outputDir, f.RelPath)
		if dir := filepath.Dir(full); dir != outputDir {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return fmt.Errorf("failed to create directory for %s: %w", f.RelPath, err)
			}
		}
		if err := os.WriteFile(full, f.Content, 0o644); err != nil {
			return fmt.Errorf("failed to write %s: %w", f.RelPath, err)
		}
	}

	if len(plan.Screenshots) == 0 || storageClient == nil {
		return nil
	}

	screenshotsDir := filepath.Join(outputDir, "screenshots")
	if err := os.MkdirAll(screenshotsDir, 0o755); err != nil {
		return fmt.Errorf("failed to create screenshots directory: %w", err)
	}

	for _, shot := range plan.Screenshots {
		reader, info, err := storageClient.GetScreenshot(ctx, shot.ObjectName)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("read exported screenshot from the selected evidence store: %w", err)
		}

		ext := shot.FallbackExt
		if info != nil && strings.Contains(info.ContentType, "jpeg") {
			ext = "jpg"
		}
		destPath := filepath.Join(outputDir, shot.RelPathNoExt+"."+ext)

		copyErr := storage.CopyArtifactReader(reader, destPath)
		if err := errors.Join(copyErr, reader.Close()); err != nil {
			return fmt.Errorf("write exported screenshot %s: %w", destPath, err)
		}
	}

	return nil
}

// validateAndPrepareOutputDir validates the output directory path and prepares it for writing.
func validateAndPrepareOutputDir(outputDir string) error {
	if outputDir == "" {
		return fmt.Errorf("output directory cannot be empty")
	}

	// Convert to absolute path
	absPath, err := filepath.Abs(outputDir)
	if err != nil {
		return fmt.Errorf("failed to resolve absolute path: %w", err)
	}

	// Security check: prevent directory traversal attacks
	cleanPath := filepath.Clean(absPath)
	if strings.Contains(cleanPath, "..") {
		return fmt.Errorf("directory traversal not allowed")
	}

	// Check for dangerous system paths
	dangerousPaths := []string{
		"/",
		"/bin",
		"/boot",
		"/dev",
		"/etc",
		"/lib",
		"/proc",
		"/root",
		"/sbin",
		"/sys",
		"/usr",
		"/var",
		filepath.Join(os.Getenv("HOME"), ".ssh"),
	}

	for _, dangerous := range dangerousPaths {
		if cleanPath == dangerous || strings.HasPrefix(cleanPath, dangerous+string(filepath.Separator)) {
			return fmt.Errorf("cannot write to system directory: %s", dangerous)
		}
	}

	// Create directory if it doesn't exist (including parents)
	if err := os.MkdirAll(cleanPath, 0o755); err != nil {
		return fmt.Errorf("failed to create directory: %w", err)
	}

	// Clear existing files in the directory (but not subdirectories for safety)
	entries, err := os.ReadDir(cleanPath)
	if err != nil {
		return fmt.Errorf("failed to read directory: %w", err)
	}

	for _, entry := range entries {
		if entry.IsDir() {
			// Skip subdirectories for safety
			continue
		}

		entryPath := filepath.Join(cleanPath, entry.Name())
		if err := os.Remove(entryPath); err != nil {
			return fmt.Errorf("failed to remove existing file %s: %w", entry.Name(), err)
		}
	}

	return nil
}

// ResultSummary provides a quick pass/fail summary for programmatic access.
type ResultSummary struct {
	Status         string `json:"status"`
	Success        bool   `json:"success"`
	ExecutionID    string `json:"execution_id"`
	DurationMs     int64  `json:"duration_ms"`
	StepsTotal     int    `json:"steps_total"`
	StepsCompleted int    `json:"steps_completed"`
	StepsFailed    int    `json:"steps_failed"`
	Error          string `json:"error,omitempty"`
}

// buildResultSummary creates a simple summary from the execution timeline. An
// execution can fail before creating a timeline frame, so the persisted
// execution error is the authoritative fallback for a zero-step failure.
func buildResultSummary(timeline *replay.ExecutionTimeline, executionError string) *ResultSummary {
	result := &ResultSummary{
		Status:      timeline.Status,
		ExecutionID: timeline.ExecutionID.String(),
		StepsTotal:  len(timeline.Frames),
	}

	// Determine success from status
	normalizedStatus := strings.ToLower(strings.TrimPrefix(timeline.Status, "EXECUTION_STATUS_"))
	result.Success = normalizedStatus == "completed"

	// Calculate duration
	if timeline.CompletedAt != nil && !timeline.StartedAt.IsZero() {
		result.DurationMs = timeline.CompletedAt.Sub(timeline.StartedAt).Milliseconds()
	}

	// Count completed and failed steps, capture first error
	for _, frame := range timeline.Frames {
		normalizedFrameStatus := strings.ToLower(strings.TrimPrefix(frame.Status, "STEP_STATUS_"))
		if normalizedFrameStatus == "completed" {
			result.StepsCompleted++
		} else if normalizedFrameStatus == "failed" {
			result.StepsFailed++
			if result.Error == "" && frame.Error != "" {
				result.Error = frame.Error
			}
		}
	}
	if result.Error == "" {
		result.Error = strings.TrimSpace(executionError)
	}

	return result
}
