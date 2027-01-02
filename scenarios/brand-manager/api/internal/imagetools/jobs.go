package imagetools

import (
	"context"
	"errors"
	"log"

	"brand-manager/internal/generation"
	"brand-manager/internal/workspace"

	"connectrpc.com/connect"

	jobsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs"
	jobsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs/jobs_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/shared"
)

// Apply a per-image ceiling even for explicit model selections.
func configureDrawing(params *sharedv1.AIParams) bool {
	if params.AllowByok && params.FallbackPolicy != "local_only" {
		cap := float64(workspace.DrawingCents) / 100
		params.MaxCostUsd = &cap
		if params.ModelOverride == "" {
			params.ModelOverride = "openrouter-image"
		}
	} else {
		params.AllowByok = false
		params.FallbackPolicy = "local_only"
		params.OpenrouterRole = ""
		zero := 0.0
		params.MaxCostUsd = &zero
	}
	return params.AllowByok
}

// submitAndWait posts the multipart AI op, blocks once on the durable job, and
// downloads the result blob. file may be nil (text_to_image needs no input).
func (c *Client) submitAndWait(ctx context.Context, operation string, file []byte, params *sharedv1.AIParams) (generation.ImageOutput, error) {
	baseURL, err := c.resolve(ctx)
	if err != nil {
		return generation.ImageOutput{}, generation.ErrImageBackendUnavailable{Detail: err.Error()}
	}

	var hold *workspace.DrawingHold
	if configureDrawing(params) {
		hold, err = workspace.HoldDrawing(operation)
		if err != nil {
			return generation.ImageOutput{}, err
		}
	}
	record := func(job, cost string) {
		if err := hold.Record(job, cost); err != nil {
			log.Printf("drawing budget: %v", err)
		}
	}
	submit, err := c.submitAI(ctx, baseURL, operation, file, params)
	if err != nil {
		var refused generation.ErrImageBackendNotReady
		if errors.As(err, &refused) || errors.Is(err, generation.ErrImageRateLimited) {
			record("", "0")
		}
		return generation.ImageOutput{}, err
	}
	record(submit.GetJobId(), "")
	job, err := c.waitJob(ctx, baseURL, submit.GetJobId())
	if err != nil {
		return generation.ImageOutput{}, err
	}
	record(submit.GetJobId(), job.GetResultMeta()["cost_usd"])
	// Record the upstream model that actually rendered the image (for example
	// "bytedance-seed/seedream-4.5") rather than image-tools' gateway model id
	// ("openrouter-image"), so a candidate says which model drew it.
	modelID := submit.GetModelId()
	if upstream := job.GetResultMeta()["model"]; upstream != "" {
		modelID = upstream
	}
	return c.downloadResult(ctx, baseURL, operation, modelID, submit, job)
}

func (c *Client) waitJob(ctx context.Context, baseURL, id string) (*jobsv1.Job, error) {
	jobsClient := jobsconnect.NewJobsServiceClient(c.httpClient, baseURL)
	waitResp, err := jobsClient.WaitJob(ctx, connect.NewRequest(&jobsv1.WaitJobRequest{Id: id}))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, generation.ErrImageJobFailed{Operation: "wait", Detail: "job status unconfirmed: " + err.Error()}
	}
	job := waitResp.Msg.GetJob()
	if job.GetId() != id {
		return nil, generation.ErrImageJobFailed{Operation: "wait", Detail: "unexpected job identity"}
	}
	return job, nil
}

func (c *Client) downloadResult(ctx context.Context, baseURL, operation, modelID string, submit *sharedv1.SubmitAIResponse, job *jobsv1.Job) (generation.ImageOutput, error) {
	if job.GetOperation() != operation {
		return generation.ImageOutput{}, generation.ErrImageJobFailed{Operation: operation, Detail: "unexpected job operation"}
	}
	if job.GetState() != jobsv1.JobState_JOB_STATE_SUCCEEDED {
		detail := job.GetError()
		if detail == "" {
			detail = "job ended in state " + job.GetState().String()
		}
		return generation.ImageOutput{}, generation.ErrImageJobFailed{Operation: operation, Detail: detail}
	}
	ref := job.GetResultRef()
	if ref == "" {
		return generation.ImageOutput{}, generation.ErrImageJobFailed{Operation: operation, Detail: "job produced no result"}
	}
	data, mime, err := c.downloadBlob(ctx, baseURL, ref)
	if err != nil {
		return generation.ImageOutput{}, generation.ErrImageJobFailed{Operation: operation, Detail: "download result: " + err.Error()}
	}
	return generation.ImageOutput{
		Data:     data,
		MimeType: mime,
		ModelID:  modelID,
		Tier:     submit.GetTier(),
		Warnings: append([]string(nil), submit.GetWarnings()...),
	}, nil
}
