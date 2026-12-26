package integrations

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"

	d "personal-planner/internal/integrations"
	"personal-planner/internal/workspace"
	"personal-planner/internal/workspaceaccess"
)

type GoogleCalendar struct {
	ownerKey      string
	clientID      string
	calendarIDs   []string
	client        d.HTTPDoer
	openAuthority func() (*credentialauthority.Authority, error)
}

func LoadGoogleCalendar(getenv func(string) string) GoogleCalendar {
	clientID := strings.TrimSpace(getenv("PERSONAL_PLANNER_GOOGLE_CLIENT_ID"))
	ownerKey := strings.TrimSpace(getenv("PERSONAL_PLANNER_GOOGLE_OWNER_KEY"))
	if clientID == "" || ownerKey == "" {
		return GoogleCalendar{}
	}
	// A redirect could replay a refresh credential or access token.
	client := &http.Client{
		Timeout:       12 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return GoogleCalendar{
		ownerKey: ownerKey, clientID: clientID,
		calendarIDs: calendarIDList(getenv("PERSONAL_PLANNER_GOOGLE_CALENDAR_ID")),
		client:      client, openAuthority: credentialauthority.Default,
	}
}

func (g GoogleCalendar) OwnerKey() string { return g.ownerKey }

func (g GoogleCalendar) connections(db *database.RoutedDB, clock schedule.Clock) d.Service {
	return g.service(db, clock, func(ctx context.Context) bool {
		key, err := workspaceaccess.OwnerKey(ctx)
		return err == nil && key == g.ownerKey && !database.IsTestMode(ctx)
	}, func(ctx context.Context) (*time.Location, error) {
		return workspace.ReadCurrentTimezone(ctx, db)
	})
}

// Refresh is used from the existing-workspace writer callback,
// where workspace routing has already selected the configured private store.
func (g GoogleCalendar) Refresh(ctx context.Context, db *database.RoutedDB, clock schedule.Clock, workspaceKey string) error {
	if workspaceKey == "" || workspaceKey != g.ownerKey || database.IsTestMode(ctx) {
		return nil
	}
	service := g.service(db, clock, func(ctx context.Context) bool {
		return !database.IsTestMode(ctx)
	}, func(ctx context.Context) (*time.Location, error) {
		return workspace.ReadPartitionTimezone(ctx, db)
	})
	return service.RefreshIfDue(ctx)
}

func (g GoogleCalendar) service(db *database.RoutedDB, clock schedule.Clock, enabled func(context.Context) bool, timezone func(context.Context) (*time.Location, error)) d.Service {
	repo := d.NewSQLiteRepository(db, clock)
	if g.ownerKey == "" {
		return d.NewService(repo)
	}
	return d.NewProviderService(repo, d.ProviderConfig{
		CalendarIDs: g.calendarIDs,
		Now:         clock.Now,
		Enabled:     enabled,
		Open: func(ctx context.Context) (d.CalendarProvider, error) {
			authority, err := g.openAuthority()
			if err != nil {
				return nil, errors.New("credential authority is unavailable")
			}
			ref, err := credentialauthority.ParseIdentity("vrooli/personal-planner/google-calendar/" + g.ownerKey)
			if err != nil {
				return nil, errors.New("calendar credential address is invalid")
			}
			refresh, err := authority.Require(ref, "refresh-token")
			if errors.Is(err, credentialauthority.ErrUnconfigured) {
				return nil, d.ErrProviderReauth
			}
			if err != nil {
				return nil, errors.New("calendar credential is unavailable")
			}
			secret, err := authority.Require(ref, "client-secret")
			if err != nil && !errors.Is(err, credentialauthority.ErrUnconfigured) {
				return nil, errors.New("calendar client credential is unavailable")
			}
			token, err := d.GoogleAccessToken(ctx, g.client, g.clientID, secret, refresh)
			if err != nil {
				return nil, err
			}
			return d.NewGoogleAdapter(g.client, token), nil
		},
		Location: timezone,
	})
}

// calendarIDList reads the optional comma-separated calendar restriction.
// Unset syncs every calendar the account shows in its own list.
func calendarIDList(raw string) []string {
	var ids []string
	for _, id := range strings.Split(raw, ",") {
		if id = strings.TrimSpace(id); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}
