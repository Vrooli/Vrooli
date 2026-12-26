package library

import (
	"context"

	internalcleanup "image-tools/internal/cleanup"
	internallibrary "image-tools/internal/library"
)

type thumbnailRetentionStatusProvider struct{}

func NewThumbnailRetentionStatusProvider() internallibrary.ThumbnailRetentionStatusProvider {
	return thumbnailRetentionStatusProvider{}
}

func (thumbnailRetentionStatusProvider) ThumbnailRetentionStatus(context.Context) (internallibrary.ThumbnailRetentionStatus, error) {
	status, err := internalcleanup.ReadThumbnailCycleStatus()
	if err != nil {
		return internallibrary.ThumbnailRetentionStatus{}, err
	}
	return internallibrary.ThumbnailRetentionStatus{
		Available: status.Available, Entry: status.Entry, BudgetMaxBytes: status.BudgetMaxBytes,
		BudgetMaxAgeSeconds: status.BudgetMaxAgeSeconds, MeasuredAt: status.MeasuredAt,
		UsedBytes: status.UsedBytes, EntryCount: status.EntryCount, FreedBytes: status.FreedBytes,
		Deleted: status.Deleted, OverBudget: status.OverBudget, Incomplete: status.Incomplete,
		Refused: status.Refused, HasIssue: status.Error != "" || status.Refused || status.OverBudget || status.Incomplete,
	}, nil
}
