package cleanup

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/vrooli/api-core/retention"
	corestorage "github.com/vrooli/api-core/storage"
)

// ThumbnailCycleStatus projects the cleanup owner's latest durable measurement
// without scanning storage or exposing its filesystem paths.
type ThumbnailCycleStatus struct {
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
	RefusedReason       string     `json:"refused_reason,omitempty"`
	Error               string     `json:"error,omitempty"`
}

// ReadThumbnailCycleStatus returns the last cycle's durable usage measurement
// and the current manifest budget. It deliberately does not walk the cache on
// each UI request; the timestamp makes measurement freshness explicit.
func ReadThumbnailCycleStatus() (ThumbnailCycleStatus, error) {
	budget, err := ThumbnailBudget("")
	if err != nil {
		return ThumbnailCycleStatus{}, err
	}
	namespace, err := corestorage.ScenarioNamespace("image-tools")
	if err != nil {
		return ThumbnailCycleStatus{}, err
	}
	status := ThumbnailCycleStatus{
		Entry: ThumbnailBudgetName, BudgetMaxBytes: budget.MaxBytes,
		BudgetMaxAgeSeconds: int64(budget.MaxAge / time.Second),
	}
	sharedPath, err := retention.EnforcementReceiptPath(namespace)
	if err != nil {
		return status, err
	}
	data, err := os.ReadFile(filepath.Join(filepath.Dir(sharedPath), thumbnailCycleReceiptName))
	if errors.Is(err, os.ErrNotExist) {
		return status, nil
	}
	if err != nil {
		return status, fmt.Errorf("read thumbnail retention receipt: %w", err)
	}
	var receipt thumbnailCycleReceipt
	if err := json.Unmarshal(data, &receipt); err != nil {
		return status, fmt.Errorf("decode thumbnail retention receipt: %w", err)
	}
	if receipt.Owner != namespace || receipt.Entry != ThumbnailBudgetName || receipt.CycleTime.IsZero() {
		return status, errors.New("thumbnail retention receipt owner, entry, or cycle time is invalid")
	}
	cycleBudget := retention.Budget{Name: receipt.Entry, MaxBytes: receipt.MaxBytes, MaxAge: time.Duration(receipt.MaxAgeSeconds) * time.Second}
	status.Available = true
	status.MeasuredAt = &receipt.CycleTime
	status.UsedBytes = receipt.Result.After.Bytes
	status.EntryCount = receipt.Result.After.Items
	status.FreedBytes = receipt.Result.FreedBytes
	status.Deleted = receipt.Result.Deleted
	status.OverBudget = receipt.Result.OverBudget(cycleBudget) || status.UsedBytes > budget.MaxBytes
	status.Incomplete = receipt.Result.Incomplete
	status.Refused = receipt.Result.Refused
	status.RefusedReason = receipt.Result.RefusedReason
	status.Error = receipt.Error
	return status, nil
}
