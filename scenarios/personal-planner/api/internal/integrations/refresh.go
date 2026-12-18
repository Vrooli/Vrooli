package integrations

import (
	"context"
	"errors"
	"fmt"
	"time"
)

const googleConnectionID = "google-calendar"

// CalendarProvider exposes the reads the planner needs. An owned binding
// supplies its authorization outside Planner's database and API payloads.
type CalendarProvider interface {
	ListCalendars(context.Context) ([]ProviderCalendar, error)
	ListEvents(context.Context, string, string, CalendarWindow) (CalendarBatch, error)
}

type ProviderConfig struct {
	Enabled  func(context.Context) bool
	Open     func(context.Context) (CalendarProvider, error)
	Location func(context.Context) (*time.Location, error)
	Now      func() time.Time
	// CalendarID defaults to the account's primary calendar.
	CalendarID string
}

type refreshBatch struct {
	calendarID, scope, cursor string
	full                      bool
	location                  *time.Location
	window                    CalendarWindow
	events                    []ImportedEvent
}

func configuredGoogleConnection() Connection {
	return Connection{
		ID: googleConnectionID, Provider: "Google Calendar", DisplayName: "Google Calendar",
		SourceKind: "provider", Status: "ready", ReadOnly: true, Revision: 1,
		HealthMessage: "Configured for your workspace. Calendar refresh will check read-only access and import commitments.",
	}
}

func (s *service) syncProvider(ctx context.Context, in SyncInput, row Connection, lease refreshLease) (Connection, error) {
	location, err := s.provider.Location(ctx)
	if err != nil {
		return Connection{}, err
	}
	readContext, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	batch, providerErr := s.fetchProviderBatch(readContext, in.ID, row.Status == "disconnected" || row.Status == "reauth_required", location)
	if providerErr == nil {
		return s.repo.commitProviderSync(ctx, in, lease, batch)
	}
	if ctx.Err() != nil {
		return Connection{}, ctx.Err()
	}
	status, message := "stale", "Google Calendar could not refresh. Last-known busy time is still reserved."
	if errors.Is(providerErr, ErrProviderReauth) {
		status, message = "reauth_required", "Google authorization needs attention. Reconnect through the credential owner, then sync again. Last-known busy time is still reserved."
	}
	if errors.Is(providerErr, errCalendarUnavailable) {
		message = "The selected Google calendar is unavailable. Last-known busy time is still reserved."
	}
	if row.Status == "disconnected" {
		status = "disconnected"
		message = "The Google Calendar connection is still disconnected. Check access with the credential owner and retry."
	}
	var retry *providerRetryAfter
	if errors.As(providerErr, &retry) {
		lease.retryAfter = retry.delay
	}
	return s.repo.recordProviderFailure(ctx, in, lease, status, message)
}

func (s *service) fetchProviderBatch(ctx context.Context, connectionID string, reconnect bool, location *time.Location) (refreshBatch, error) {
	adapter, err := s.provider.Open(ctx)
	if err != nil {
		return refreshBatch{}, err
	}
	calendars, err := adapter.ListCalendars(ctx)
	if err != nil {
		return refreshBatch{}, err
	}
	calendarID := s.provider.CalendarID
	if calendarID == "" {
		calendarID = "primary"
	}
	var selected ProviderCalendar
	for _, candidate := range calendars {
		if candidate.ID == calendarID || calendarID == "primary" && candidate.Primary {
			selected = candidate
			break
		}
	}
	if selected.ID == "" {
		return refreshBatch{}, errCalendarUnavailable
	}
	// The projection is expressed in the workspace's civil day coordinates.
	// A zone change requires a complete replacement in the new coordinates.
	now := s.provider.Now().In(location)
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, location)
	window := CalendarWindow{Start: monthStart.AddDate(0, -1, 0), End: monthStart.AddDate(1, 1, 0)}
	scope := "expanded-v2:" + location.String() + ":" + monthStart.Format(time.DateOnly)
	cursor, err := s.repo.calendarCursor(ctx, connectionID, selected.ID, scope)
	if err != nil {
		return refreshBatch{}, fmt.Errorf("load calendar cursor: %w", err)
	}
	if reconnect {
		cursor = ""
	}
	page, err := adapter.ListEvents(ctx, selected.ID, cursor, window)
	if cursor != "" && errors.Is(err, ErrGoogleSyncResetRequired) {
		cursor = ""
		page, err = adapter.ListEvents(ctx, selected.ID, "", window)
	}
	if err != nil {
		return refreshBatch{}, err
	}
	return refreshBatch{selected.ID, scope, page.NextSyncToken, cursor == "", location, window, page.Events}, nil
}
