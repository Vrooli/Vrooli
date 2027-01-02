package library

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"image-tools/cli/internal/jobstate"

	"connectrpc.com/connect"
)

type submittedJob struct {
	JobID    string `json:"job_id"`
	ModelID  string `json:"model_id"`
	Revision int64  `json:"revision"`
}

// Only the server resolves a photo to its original. A wait for a different job
// must never authorize applying a result to this photo.
func runLibraryJob(ctx context.Context, client connect.HTTPClient, baseURL, path, operationID string, requireRevision bool) (submittedJob, error) {
	if operationID == "" {
		generated, err := newOperationID()
		if err != nil {
			return submittedJob{}, err
		}
		operationID = generated
	}
	s, err := folderImportRequest[submittedJob](ctx, client, baseURL, http.MethodPost, path+"/jobs", map[string]string{"operation_id": operationID})
	if err != nil {
		return s, err
	}
	if s.JobID == "" || s.ModelID == "" || requireRevision && s.Revision <= 0 {
		return s, fmt.Errorf("invalid photo analysis receipt")
	}
	job, err := jobstate.WaitSuccessWithClient(ctx, client, baseURL, s.JobID)
	if err != nil {
		return s, err
	}
	if job.ResultRef == "" {
		return s, fmt.Errorf("photo analysis job %s returned no result", s.JobID)
	}
	return s, nil
}

func suggestCategories(ctx context.Context, client connect.HTTPClient, baseURL, libraryID, assetID, operationID string) error {
	basePath := "/api/v1/library/libraries/" + url.PathEscape(libraryID) + "/assets/" + url.PathEscape(assetID) + "/categories/suggestions"
	submitted, err := runLibraryJob(ctx, client, baseURL, basePath, operationID, false)
	if err != nil {
		return err
	}
	_, err = folderImportRequest[struct{}](ctx, client, baseURL, http.MethodPost, basePath,
		map[string]string{"model_id": submitted.ModelID, "source_job_id": submitted.JobID})
	return err
}

func runFolderImportCategoryTask(ctx context.Context, client connect.HTTPClient, baseURL, libraryID, runBase, leaseToken, relativePath, assetID string) error {
	if err := updateFolderImportCategoryTasks(ctx, client, baseURL, runBase, leaseToken,
		[]map[string]string{{"relative_path": relativePath, "state": "running"}}); err != nil {
		return fmt.Errorf("mark category suggestion running: %w", err)
	}
	if err := suggestCategories(ctx, client, baseURL, libraryID, assetID, ""); err != nil {
		return err
	}
	if err := updateFolderImportCategoryTasks(ctx, client, baseURL, runBase, leaseToken,
		[]map[string]string{{"relative_path": relativePath, "state": "completed"}}); err != nil {
		return fmt.Errorf("mark category suggestion completed: %w", err)
	}
	return nil
}

func updateFolderImportCategoryTasks(ctx context.Context, client connect.HTTPClient, baseURL, runBase, leaseToken string, tasks []map[string]string) error {
	_, err := folderImportRequest[struct{}](ctx, client, baseURL, http.MethodPatch, runBase+"/category-tasks",
		map[string]any{"lease_token": leaseToken, "tasks": tasks})
	return err
}

func checkpointFolderImportCategoryFailure(ctx context.Context, client connect.HTTPClient, baseURL, runBase, leaseToken, relativePath string, cause error) {
	checkpointCtx := ctx
	if ctx.Err() != nil {
		var cancel context.CancelFunc
		checkpointCtx, cancel = context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
	}
	_ = updateFolderImportCategoryTasks(checkpointCtx, client, baseURL, runBase, leaseToken,
		[]map[string]string{{"relative_path": relativePath, "state": "failed", "error": cause.Error()}})
}
