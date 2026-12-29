package runtimeapp

import (
	"context"
	"time"

	"github.com/vrooli/vrooli/packages/capacity/schedule"
)

// OpenTask describes a job that could run during a root transition.
type OpenTask = schedule.OpenTask

// OpenTasks inspects a home's queue without creating or migrating it.
func OpenTasks(ctx context.Context, home string, until time.Time) ([]OpenTask, error) {
	return schedule.OpenTasks(ctx, schedule.Config{HomeDir: home}, until)
}
