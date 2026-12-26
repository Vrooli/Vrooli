package library

import (
	"context"

	internallibrary "image-tools/internal/library"

	aiv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/ai"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/shared"
)

type storedAISubmitter func(context.Context, *aiv1.SubmitStoredAIRequest) (*sharedv1.SubmitAIResponse, error)

type storedAIJobSubmitter struct {
	submit storedAISubmitter
}

func NewStoredAIJobSubmitter(submit storedAISubmitter) internallibrary.StoredAIJobSubmitter {
	if submit == nil {
		return nil
	}
	return storedAIJobSubmitter{submit: submit}
}

func (s storedAIJobSubmitter) SubmitStoredAIJob(ctx context.Context, inputBlobRef, operationID, operation, modelID string) (internallibrary.StoredAIJob, error) {
	noAutoAcquire := false
	response, err := s.submit(ctx, &aiv1.SubmitStoredAIRequest{
		Operation:   operation,
		InputRef:    inputBlobRef,
		OperationId: operationID,
		Params: &sharedv1.AIParams{
			ModelOverride:  modelID,
			FallbackPolicy: "local_only",
			AllowByok:      false,
			AutoAcquire:    &noAutoAcquire,
		},
	})
	if err != nil {
		return internallibrary.StoredAIJob{}, err
	}
	if response == nil || response.GetJobId() == "" || response.GetModelId() == "" {
		return internallibrary.StoredAIJob{}, internallibrary.ErrInvalid
	}
	return internallibrary.StoredAIJob{
		JobID: response.GetJobId(), ModelID: response.GetModelId(), Tier: response.GetTier(), EstimatedSeconds: response.GetEstimatedSeconds(),
	}, nil
}
