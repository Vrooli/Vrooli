package main

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/hubsender"
	"github.com/vrooli/api-core/schedule"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"

	"personal-planner/internal/apps"
	"personal-planner/internal/focus"
	"personal-planner/internal/review"
	"personal-planner/internal/sourceintake"
	"personal-planner/internal/workspaceaccess"
)

func plannerNoticeSender(base string, logger *log.Logger) *review.HubSender {
	base = strings.TrimSpace(base)
	if base == "" {
		return nil
	}
	sender, err := review.NewHubSender(base, credentialauthority.ServiceCredential(hubsender.CredentialIdentity(workspaceaccess.Resource), hubsender.CredentialField))
	if err != nil {
		logger.Print("notification delivery is disabled: PERSONAL_PLANNER_NOTIFICATION_URL is invalid")
		return nil
	}
	return sender
}

// Check without exposing the sender credential or contacting a delivery provider.
func plannerNoticeSetup(open func() (*credentialauthority.Authority, error)) func() review.DeliverySetup {
	id := credentialauthority.Identity(hubsender.CredentialIdentity(workspaceaccess.Resource))
	return func() review.DeliverySetup {
		authority, err := open()
		if err != nil {
			return review.DeliveryAuthorityUnavailable
		}
		status := authority.Status(id, hubsender.CredentialField)
		if status.ProviderState != "available" {
			return review.DeliveryAuthorityUnavailable
		}
		if !status.Configured {
			return review.DeliverySetupRequired
		}
		return review.DeliveryReady
	}
}

// plannerReminderSources are the readers reminders need from domains the
// review package cannot import. setup is nil when the sender is off.
func plannerReminderSources(setup func() review.DeliverySetup) review.Sources {
	return review.Sources{Setup: setup, ReadFocus: plannerFocusPhase, FinishedActivities: plannerFinishedActivities, Apps: plannerApps}
}

// plannerApps are the registered apps that ask for the owner's time.
// Portfolio is read, not asking, and has its own reminder categories.
func plannerApps() []review.App {
	var out []review.App
	for _, app := range apps.All() {
		if app.AcceptsRequests() {
			out = append(out, review.App{ID: app.ID, Name: app.DisplayName})
		}
	}
	return out
}

func startPlannerReminders(parent context.Context, workspaces *workspaceaccess.Store, clock schedule.Clock, sender *review.HubSender, sources review.Sources, logger *log.Logger) func() {
	if sender == nil {
		return func() {}
	}
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	dispatcher := review.Dispatcher{Clock: clock, Hub: sender, Sources: sources}
	go func() {
		defer close(done)
		ticker := time.NewTicker(20 * time.Second)
		defer ticker.Stop()
		for {
			keys, err := workspaces.ExistingKeys()
			if err != nil {
				logger.Print("planner reminders: workspace discovery is unavailable")
			}
			for _, key := range keys {
				if ctx.Err() != nil {
					return
				}
				err := workspaces.WithBackgroundWorkspace(ctx, key, func(db *database.RoutedDB) error {
					return dispatcher.Dispatch(ctx, db, key)
				})
				if err != nil && !errors.Is(err, workspaceaccess.ErrWorkspaceMissing) && ctx.Err() == nil {
					logger.Print("planner reminders: a private workspace pass will retry")
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

// plannerFinishedActivities feeds Source Intake's watched, recently ended
// machine activity to the activity_finished notice.
func plannerFinishedActivities(ctx context.Context, db database.SQLExecutor, now time.Time) ([]review.FinishedActivity, error) {
	finished, err := sourceintake.FinishedActivities(ctx, db, now)
	if err != nil {
		return nil, err
	}
	out := make([]review.FinishedActivity, 0, len(finished))
	for _, activity := range finished {
		out = append(out, review.FinishedActivity{ID: activity.ID, Title: activity.Title, State: string(activity.State), EndedAt: activity.EndedAt})
	}
	return out, nil
}

func plannerFocusPhase(ctx context.Context, db database.SQLExecutor) (review.FocusPhase, error) {
	running, boundary, err := focus.CurrentBoundary(ctx, db)
	phase := review.FocusPhase{
		ID: running.ID, Phase: running.Phase, Cycle: running.CycleIndex, BoundaryAt: boundary,
		Working: running.Phase == focus.PhaseWork,
	}
	if running.PhaseStartedAt != nil {
		phase.StartedAt = *running.PhaseStartedAt
	}
	return phase, err
}
