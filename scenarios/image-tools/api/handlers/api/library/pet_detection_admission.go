package library

import (
	"context"
	"encoding/json"

	internalai "image-tools/internal/ai"
	internaljobs "image-tools/internal/jobs"
	internallibrary "image-tools/internal/library"
)

// NewPetDetectionAdmission fences library pet jobs before object-detection
// model admission. Generic object-detection jobs have no library reservation
// and pass through unchanged.
func NewPetDetectionAdmission(repository *internallibrary.SQLRepository) internaljobs.Admitter {
	return func(ctx context.Context, job internaljobs.Job) (internaljobs.Admission, error) {
		if repository == nil || job.ClientOperationID == "" {
			return internaljobs.Admission{Context: ctx}, nil
		}
		var payload internalai.Payload
		if err := json.Unmarshal(job.Payload, &payload); err != nil {
			reserved, claimErr := repository.ClaimPetDetectionJob(ctx, job.ClientOperationID, job.ID, "")
			admission := petJobCleanupAdmission(ctx, repository, job, reserved)
			if claimErr != nil {
				return admission, claimErr
			}
			if reserved {
				return admission, internallibrary.ErrInvalid
			}
			return admission, nil
		}
		reserved, err := repository.ClaimPetDetectionJob(ctx, job.ClientOperationID, job.ID, payload.InputKey)
		return petJobCleanupAdmission(ctx, repository, job, reserved), err
	}
}

func petJobCleanupAdmission(ctx context.Context, repository *internallibrary.SQLRepository, job internaljobs.Job, reserved bool) internaljobs.Admission {
	admission := internaljobs.Admission{Context: ctx}
	if reserved {
		admission.Release = func(cleanup context.Context) error {
			return repository.CompletePetDetectionJob(cleanup, job.ClientOperationID, job.ID)
		}
		admission.ReleaseRetryable = true
	}
	return admission
}
