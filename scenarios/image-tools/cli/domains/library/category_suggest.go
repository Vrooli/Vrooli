package library

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	jobsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs"
	jobsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs/jobs_v1connect"
)

// suggestCategories runs the existing owner-scoped, local category job flow.
// The asset ID is the only asset identity sent by the CLI; bytes and owner IDs
// remain behind the library API.
func suggestCategories(ctx context.Context, client connect.HTTPClient, baseURL, libraryID, assetID, operationID string) error {
	if operationID == "" {
		generated, err := newOperationID()
		if err != nil {
			return fmt.Errorf("generate category job operation ID: %w", err)
		}
		operationID = generated
	}
	basePath := "/api/v1/library/libraries/" + url.PathEscape(libraryID) + "/assets/" + url.PathEscape(assetID) + "/categories/suggestions"
	submitted, err := folderImportRequest[struct {
		JobID   string `json:"job_id"`
		ModelID string `json:"model_id"`
	}](ctx, client, baseURL, http.MethodPost, basePath+"/jobs", map[string]string{"operation_id": operationID})
	if err != nil {
		return err
	}
	if submitted.JobID == "" || submitted.ModelID == "" {
		return fmt.Errorf("category suggestion endpoint returned an invalid job")
	}
	jobClient := jobsconnect.NewJobsServiceClient(client, baseURL)
	terminal, err := jobClient.WaitJob(ctx, connect.NewRequest(&jobsv1.WaitJobRequest{Id: submitted.JobID}))
	if err != nil {
		return cliapp.WrapAPIError("wait for category suggestion", err, nil)
	}
	job := terminal.Msg.GetJob()
	if job == nil || job.GetState() != jobsv1.JobState_JOB_STATE_SUCCEEDED || job.GetResultRef() == "" {
		if job == nil {
			return fmt.Errorf("category suggestion job %s returned no job record", submitted.JobID)
		}
		return fmt.Errorf("category suggestion job %s %s: %s", submitted.JobID, job.GetState().String(), job.GetError())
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
