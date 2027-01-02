package services

import (
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/config"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository/memory"
)

// alertTestWorld is the shared deterministic base for tests that exercise the
// persisted alert lifecycle. Service-specific fakes and settings stay with
// each suite's harness.
type alertTestWorld struct {
	settings *SettingsManager
	repo     *memory.MemoryRepository
	clock    *StubClock
	alerts   *AlertService
}

func newAlertTestWorld(t *testing.T, now time.Time) *alertTestWorld {
	t.Helper()
	settings := NewSettingsManager(
		WithSettingsConfigStore(NewMemoryConfigStore()),
		WithSettingsClock(NewStubClock(time.Unix(0, 0))),
	)
	repo := memory.NewRepository()
	clock := NewStubClock(now)
	alerts := NewAlertService(&config.Config{}, repo, WithAlertClock(clock))
	return &alertTestWorld{settings: settings, repo: repo, clock: clock, alerts: alerts}
}
