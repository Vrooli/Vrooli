// Package recordingjobs owns durable, local-only transcription operations.
package recordingjobs

import (
	"context"
	"errors"
	"time"
)

var (
	ErrNotFound          = errors.New("recording job not found")
	ErrConflict          = errors.New("recording job request key was used for different input")
	ErrCapacity          = errors.New("recording job queue is full")
	ErrLeaseLost         = errors.New("recording job attempt is no longer active")
	ErrUploadUnavailable = errors.New("recording upload is no longer available for this job")
	ErrModel             = errors.New("the selected local transcription model is not configured")
)

type Status string

const (
	Queued    Status = "queued"
	Running   Status = "running"
	Completed Status = "completed"
	Failed    Status = "failed"
	Canceled  Status = "canceled"
)

type Job struct {
	ID          string
	ModelID     string
	Result      []byte
	Status      Status
	FailureCode string
	Attempt     int64
	CreatedAt   time.Time
	UpdatedAt   time.Time
	Checkpoint  *Checkpoint
}

type Checkpoint struct {
	Samples int64
	Result  []byte
}

type Submission struct {
	ID         string
	Owner      string
	RequestKey string
	ModelID    string
	// RequestedModelID remains empty when the user chose automatic routing.
	// A repeat of that request returns the original resolved model.
	RequestedModelID string
	Checkpointed     bool
	UploadID         string
	// Request is the canonical binary transcription request. It contains no
	// credentials and is removed when the job succeeds or is canceled.
	Request []byte
}

type Work struct {
	Job
	Owner    string
	UploadID string
	Request  []byte
}

type Repository interface {
	OwnerScope(string) string
	Submit(context.Context, Submission, time.Time) (Job, error)
	Get(context.Context, string, string) (Job, error)
	List(context.Context, string) ([]Job, error)
	Claim(context.Context, time.Time, time.Duration) (Work, error)
	Renew(context.Context, Work, time.Time, time.Duration) error
	SaveCheckpoint(context.Context, Work, Checkpoint, time.Time) error
	Finish(context.Context, Work, []byte, string, time.Time) error
	Release(context.Context, Work, time.Time) error
	Cancel(context.Context, string, string, time.Time) (Job, error)
	Retry(context.Context, string, string, time.Time) (Job, error)
}
