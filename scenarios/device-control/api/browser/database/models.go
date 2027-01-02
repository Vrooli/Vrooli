// Package database provides database index types and repository operations.
//
// IMPORTANT: This package contains INDEX types, not domain types.
// Domain types are defined as Protocol Buffers in packages/proto.
//
// The database stores minimal index data for queryable operations:
// - projects: id, name, folder_path
// - workflows: id, project_id, name, folder_path, file_path, version
// - executions: id, workflow_id, status, started_at, completed_at, error_message, result_path
// - settings: key, value
//
// Rich domain data lives on disk as protojson and is assembled by higher layers.
package database

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// Common errors
var (
	ErrNotFound               = errors.New("not found")
	ErrResumeAlreadyActive    = errors.New("resume already active")
	ErrRequestClaimed         = errors.New("workflow execution request already claimed")
	ErrReconciliationRequired = errors.New("inspect the original workflow execution before another action")
)

// ============================================================================
// INDEX TYPES - Stored in database for queryable lookups
// ============================================================================

// ProjectIndex is the database index for a project.
// Use basprojects.Project for domain operations.
type ProjectIndex struct {
	ID         uuid.UUID `json:"id" db:"id"`
	Name       string    `json:"name" db:"name"`
	FolderPath string    `json:"folder_path" db:"folder_path"`
	CreatedAt  time.Time `json:"created_at" db:"created_at"`
	UpdatedAt  time.Time `json:"updated_at" db:"updated_at"`
}

// ProjectStats captures computed project metrics (not persisted as domain state).
// These are derived from the index tables and used for UI summaries.
type ProjectStats struct {
	ProjectID      uuid.UUID  `json:"project_id" db:"project_id"`
	WorkflowCount  int        `json:"workflow_count" db:"workflow_count"`
	ExecutionCount int        `json:"execution_count" db:"execution_count"`
	LastExecution  *time.Time `json:"last_execution,omitempty" db:"last_execution"`
}

// WorkflowIndex is the database index for a workflow.
// Use basworkflows.WorkflowDefinitionV2 for workflow definitions.
type WorkflowIndex struct {
	ID         uuid.UUID  `json:"id" db:"id"`
	ProjectID  *uuid.UUID `json:"project_id,omitempty" db:"project_id"`
	Name       string     `json:"name" db:"name"`
	FolderPath string     `json:"folder_path" db:"folder_path"`
	FilePath   string     `json:"file_path,omitempty" db:"file_path"`
	Version    int        `json:"version" db:"version"`
	CreatedAt  time.Time  `json:"created_at" db:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at" db:"updated_at"`
}

// ExecutionQuery selects execution index rows. A zero Limit means unbounded
// for internal maintenance; the public API enforces its own bounded contract.
type ExecutionQuery struct {
	WorkflowID  *uuid.UUID
	ProjectID   *uuid.UUID
	Status      string
	Limit       int
	Offset      int
	OldestFirst bool
}

// ExecutionIndex is the database index for an execution.
// Use basexecution.Execution for full execution details.
type ExecutionIndex struct {
	// Request binds a private operation at admission. The binding outlives
	// the index. Never expose it on normal execution reads or snapshots.
	Request *ExecutionRequest `json:"-" db:"-"`
	// AdhocProjectID records the reviewed project of a draft execution. Its
	// shared ad hoc workflow index deliberately has no owning project.
	AdhocProjectID *uuid.UUID `json:"adhoc_project_id,omitempty" db:"adhoc_project_id"`
	ID             uuid.UUID  `json:"id" db:"id"`
	WorkflowID     uuid.UUID  `json:"workflow_id" db:"workflow_id"`
	Status         string     `json:"status" db:"status"`
	TriggerType    string     `json:"trigger_type,omitempty" db:"trigger_type"`
	StartedAt      time.Time  `json:"started_at" db:"started_at"`
	CompletedAt    *time.Time `json:"completed_at,omitempty" db:"completed_at"`
	ErrorMessage   string     `json:"error_message,omitempty" db:"error_message"`
	ResultPath     string     `json:"result_path,omitempty" db:"result_path"`
	ResumedFromID  *uuid.UUID `json:"resumed_from_id,omitempty" db:"resumed_from_id"` // Links to parent execution if this is a resume
	CreatedAt      time.Time  `json:"created_at" db:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at" db:"updated_at"`
}

// Execution status constants
const (
	ExecutionStatusPending   = "pending"
	ExecutionStatusRunning   = "running"
	ExecutionStatusCompleted = "completed"
	ExecutionStatusFailed    = "failed"
	ExecutionStatusCancelled = "cancelled"
)

// validStatusTransitions defines the allowed status transitions for executions.
// The map key is the current status, and the value is a set of valid next statuses.
var validStatusTransitions = map[string]map[string]bool{
	ExecutionStatusPending: {
		ExecutionStatusRunning:   true,
		ExecutionStatusFailed:    true, // Can fail during setup/compilation
		ExecutionStatusCancelled: true,
	},
	ExecutionStatusRunning: {
		ExecutionStatusCompleted: true,
		ExecutionStatusFailed:    true,
		ExecutionStatusCancelled: true,
	},
	// Terminal states - no transitions allowed
	ExecutionStatusCompleted: {},
	ExecutionStatusFailed:    {},
	ExecutionStatusCancelled: {},
}

// ErrInvalidStatusTransition is returned when an invalid status transition is attempted.
var ErrInvalidStatusTransition = errors.New("invalid execution status transition")

// ValidateStatusTransition checks if a status transition is valid.
// Returns nil if the transition is allowed, or ErrInvalidStatusTransition if not.
func ValidateStatusTransition(currentStatus, newStatus string) error {
	// Same status is always allowed (idempotent updates)
	if currentStatus == newStatus {
		return nil
	}

	allowedTransitions, exists := validStatusTransitions[currentStatus]
	if !exists {
		return fmt.Errorf("%w: unknown current status %q", ErrInvalidStatusTransition, currentStatus)
	}

	if !allowedTransitions[newStatus] {
		return fmt.Errorf("%w: cannot transition from %q to %q", ErrInvalidStatusTransition, currentStatus, newStatus)
	}

	return nil
}

// IsTerminalStatus returns true if the status is a terminal state (no further transitions allowed).
func IsTerminalStatus(status string) bool {
	return status == ExecutionStatusCompleted || status == ExecutionStatusFailed || status == ExecutionStatusCancelled
}

// Setting is a key-value pair for user preferences.
type Setting struct {
	Key       string    `json:"key" db:"key"`
	Value     string    `json:"value" db:"value"`
	UpdatedAt time.Time `json:"updated_at" db:"updated_at"`
}

// AssetIndex is the database index for a project asset (non-workflow file).
// The file content lives on disk; this table is just for lookups.
type AssetIndex struct {
	ID        uuid.UUID `json:"id" db:"id"`
	ProjectID uuid.UUID `json:"project_id" db:"project_id"`
	FilePath  string    `json:"file_path" db:"file_path"` // Relative path from project root
	FileName  string    `json:"file_name" db:"file_name"`
	FileSize  int64     `json:"file_size" db:"file_size"`
	MimeType  string    `json:"mime_type" db:"mime_type"`
	CreatedAt time.Time `json:"created_at" db:"created_at"`
	UpdatedAt time.Time `json:"updated_at" db:"updated_at"`
}

// ============================================================================
// HELPER TYPES
// ============================================================================

// JSONMap represents a JSON object for marshaling/unmarshaling
type JSONMap map[string]any

func (j JSONMap) Value() (driver.Value, error) {
	if j == nil {
		return nil, nil
	}
	return json.Marshal(j)
}

func (j *JSONMap) Scan(value any) error {
	if value == nil {
		*j = nil
		return nil
	}

	switch v := value.(type) {
	case []byte:
		return json.Unmarshal(v, j)
	case string:
		return json.Unmarshal([]byte(v), j)
	case json.RawMessage:
		return json.Unmarshal(v, j)
	default:
		return fmt.Errorf("jsonmap: unsupported scan type %T", value)
	}
}

// NullableString represents a nullable string in the database
type NullableString struct {
	String string
	Valid  bool
}

func (ns NullableString) MarshalJSON() ([]byte, error) {
	if ns.Valid {
		return json.Marshal(ns.String)
	}
	return json.Marshal(nil)
}

func (ns *NullableString) UnmarshalJSON(data []byte) error {
	var s *string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	if s != nil {
		ns.Valid = true
		ns.String = *s
	} else {
		ns.Valid = false
	}
	return nil
}
