package providers

import (
	"time"

	"storage-manager/internal/cleanup"
)

// NewRuntimeHomeProvider is the general provider for a regenerable runtime-home
// entry declared by repo-contract, registered only where no provider of its own
// covers the folder (see ownedElsewhere). Nobody speaks for what is inside, so
// it never takes anything a process holds or anything younger than the
// contract's age, under disk pressure or not.
func NewRuntimeHomeProvider(files cleanup.FileSystem, clock cleanup.Clock, cfg FileProviderConfig) *FileProvider {
	provider := newFileProvider(files, clock, cfg, cleanup.SafetyTierRegenerable, cleanup.ProviderModeDisabled, cleanup.ApprovalModeNone, "runtime-home-remove", desktopPlatforms)
	provider.ageFloor = cfg.RetentionMaxAge
	return provider
}

// RuntimeHomeRetentionConfig carries the contract's parsed limits without
// exposing contract parsing to the generic file provider.
type RuntimeHomeRetentionConfig struct {
	MaxAge   time.Duration
	MaxBytes int64
}
