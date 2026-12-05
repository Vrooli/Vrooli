package artwork

import (
	"context"
	"errors"
)

type State string

const (
	Quoted         State = "quoted"
	Queued         State = "queued"
	Submitting     State = "submitting"
	Running        State = "running"
	AwaitingReview State = "awaiting_review"
	Approved       State = "approved"
	Available      State = "available"
	Rejected       State = "rejected"
	Failed         State = "failed"
	Canceled       State = "canceled"
	CancelPending  State = "cancel_pending"
)

const RightsBasis = "Generated locally from a text-only visual summary"

const maxArtworkDimension = 4096

type Target struct {
	RecipeID   string
	Revision   int64
	Kind       string
	Appearance string
}

type Job struct {
	ID, WorkspaceID, RecipeName, Prompt, ModelID string
	PromptConfigVersion, PromptConfigSnapshot    string
	Target                                       Target
	State                                        State
	Expires                                      int64
	MaximumProviderChargeCents                   int32
	Detail, ProviderJobID, Tier                  string
	ContentHash, ContentType                     string
	Width, Height                                int
	revisionCreatedAt, providerURL               string
}

type Settings struct {
	Enabled, ModelReady          bool
	Capability, CapabilityDetail string
	Jobs                         []Job
}

type Image struct {
	Bytes       []byte
	ContentType string
	Hash        string
	Width       int
	Height      int
}

type Model struct {
	ID, URL string
}

type RemoteJob struct {
	ID, Tier string
	State    State
	Result   string
}

type Provider interface {
	ReadyModel(context.Context) (Model, error)
	Submit(context.Context, Job) (RemoteJob, error)
	Inspect(context.Context, Job) (RemoteJob, error)
	Cancel(context.Context, Job) (RemoteJob, error)
	Download(context.Context, Job, string) (Image, error)
}

var (
	ErrUnavailable = errors.New("Image Tools has no ready local text-to-image model")
	ErrOff         = errors.New("local generation permission is Off")
	ErrConflict    = errors.New("this action is unavailable for the job's current state or recipe revision")
	ErrNotFound    = errors.New("artwork job not found")
	ErrInvalid     = errors.New("choose a recipe revision, artwork type, appearance, and a visual summary of 1–500 characters")
	ErrExpired     = errors.New("this quote has expired; request a new quote")
	ErrRemote      = errors.New("Image Tools is unavailable; the job can be resumed safely")
	ErrBadOutput   = errors.New("Image Tools returned an invalid or unsupported artwork file")
)

func validateImageDimensions(width, height int) error {
	if width == 0 && height == 0 {
		return nil
	}
	if width < 1 || height < 1 || width > maxArtworkDimension || height > maxArtworkDimension {
		return errors.New("dimensions must be between 1 and the maximum artwork dimension")
	}
	return nil
}
