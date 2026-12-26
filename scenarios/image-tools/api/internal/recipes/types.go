package recipes

import (
	"context"
	"database/sql"
	"encoding/json"

	aiv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/ai"
	opsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/ops"
	internaljobs "image-tools/internal/jobs"
)

type SubmitStoredAI func(context.Context, *aiv1.SubmitStoredAIRequest) (*aiv1.SubmitAIResponse, error)
type SubmitPrintPrep func(context.Context, string, string, *opsv1.OpParams) (internaljobs.Job, error)
type ExpandPresetRequest func(string, *aiv1.AIParams, string, string) (string, *aiv1.AIParams)

type RecipeDatabase interface {
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type JobManager interface {
	GetByClientOperation(context.Context, string) (internaljobs.Job, error)
	Get(context.Context, string) (internaljobs.Job, error)
	Subscribe(string) (<-chan internaljobs.ProgressEvent, func(), error)
}

type CreateRequest struct {
	OperationID string         `json:"operation_id"`
	PresetID    string         `json:"preset_id"`
	Params      *aiv1.AIParams `json:"params,omitempty"`
	WidthIn     float64        `json:"width_in"`
	HeightIn    float64        `json:"height_in"`
}

type Recipe struct {
	ID                 string          `json:"id"`
	OperationID        string          `json:"operation_id"`
	RequestFingerprint string          `json:"request_fingerprint"`
	PresetID           string          `json:"preset_id"`
	Snapshot           json.RawMessage `json:"snapshot"`
	Status             string          `json:"status"`
	CurrentStage       int             `json:"current_stage"`
	FinalResultRef     string          `json:"final_result_ref,omitempty"`
	Error              string          `json:"error,omitempty"`
	Stages             []Stage         `json:"stages"`
}

type Stage struct {
	Index       int               `json:"index"`
	Operation   string            `json:"operation"`
	Params      json.RawMessage   `json:"params"`
	InputRef    string            `json:"input_ref,omitempty"`
	Attempt     int               `json:"attempt"`
	OperationID string            `json:"operation_id"`
	JobID       string            `json:"job_id,omitempty"`
	State       string            `json:"state"`
	Progress    int               `json:"progress"`
	OutputRef   string            `json:"output_ref,omitempty"`
	ResultMeta  map[string]string `json:"result_meta,omitempty"`
	Error       string            `json:"error,omitempty"`
	Attempts    []Attempt         `json:"attempts"`
}

type Attempt struct {
	Number      int               `json:"number"`
	OperationID string            `json:"operation_id"`
	JobID       string            `json:"job_id,omitempty"`
	State       string            `json:"state"`
	Progress    int               `json:"progress"`
	InputRef    string            `json:"input_ref,omitempty"`
	OutputRef   string            `json:"output_ref,omitempty"`
	ResultMeta  map[string]string `json:"result_meta,omitempty"`
	Error       string            `json:"error,omitempty"`
}
