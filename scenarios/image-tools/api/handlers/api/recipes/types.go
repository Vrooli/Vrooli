package recipes

import (
	"encoding/json"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/shared"
	"image-tools/internal/steps"
)

type Attempt = steps.Attempt

type CreateRequest struct {
	OperationID string             `json:"operation_id"`
	PresetID    string             `json:"preset_id"`
	Params      *sharedv1.AIParams `json:"params,omitempty"`
	WidthIn     float64            `json:"width_in"`
	HeightIn    float64            `json:"height_in"`
}

type Recipe struct {
	Revision           string          `json:"revision"`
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
