package library

import (
	"context"
	"time"
)

type ThumbnailRetentionStatus struct {
	Available           bool       `json:"available"`
	Entry               string     `json:"entry"`
	BudgetMaxBytes      int64      `json:"budget_max_bytes"`
	BudgetMaxAgeSeconds int64      `json:"budget_max_age_seconds"`
	MeasuredAt          *time.Time `json:"measured_at,omitempty"`
	UsedBytes           int64      `json:"used_bytes,omitempty"`
	EntryCount          int64      `json:"entry_count,omitempty"`
	FreedBytes          int64      `json:"freed_bytes,omitempty"`
	Deleted             int64      `json:"deleted,omitempty"`
	OverBudget          bool       `json:"over_budget"`
	Incomplete          bool       `json:"incomplete"`
	Refused             bool       `json:"refused"`
	HasIssue            bool       `json:"has_issue"`
}

type ThumbnailRetentionStatusProvider interface {
	ThumbnailRetentionStatus(context.Context) (ThumbnailRetentionStatus, error)
}
