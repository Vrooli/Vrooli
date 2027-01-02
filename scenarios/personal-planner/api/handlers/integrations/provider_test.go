package integrations

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	_ "modernc.org/sqlite"

	"personal-planner/internal/calendar"
	d "personal-planner/internal/integrations"
	"personal-planner/internal/workspaceaccess"
)

func TestConfiguredCalendarOnlyAppearsForBoundVerifiedOwner(t *testing.T) {
	ctx := func(subject string) context.Context {
		return identity.WithPrincipal(context.Background(), identity.Principal{
			Kind: identity.ActorHuman, Source: identity.SourceScenarioAuthenticator,
			Subject: subject, Issuer: "https://identity.example", Verified: true,
		})
	}
	owner := ctx("calendar-owner")
	key, err := workspaceaccess.OwnerKey(owner)
	if err != nil {
		t.Fatal(err)
	}
	google := fixtureGoogleCalendar(key)
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	service := google.connections(database.NewFromPrimary(db), schedule.System())
	items, err := service.List(owner)
	if err != nil || len(items) != 1 || !items[0].ReadOnly || items[0].Status != "ready" {
		t.Fatalf("configured owner sees %+v, err=%v", items, err)
	}
	for _, other := range []context.Context{context.Background(), ctx("different-owner")} {
		items, err := service.List(other)
		if err != nil || len(items) != 0 {
			t.Fatalf("foreign identity sees %+v, err=%v", items, err)
		}
	}
}

func TestScheduledGoogleRefreshRejectsUnconfiguredForeignAndTestWorkspaces(t *testing.T) {
	key := workspaceaccess.PartitionKey("bound", "", "fixture")
	clock := schedule.System()
	var unconfigured GoogleCalendar
	// A nil DB makes each guard prove it returned before storage or credential access.
	for _, probe := range []struct {
		ctx context.Context
		key string
	}{
		{t.Context(), key},
		{database.WithTestMode(t.Context()), key},
	} {
		if err := unconfigured.Refresh(probe.ctx, nil, clock, probe.key); err != nil {
			t.Fatal(err)
		}
	}
	google := fixtureGoogleCalendar(key)
	if err := google.Refresh(t.Context(), nil, clock, workspaceaccess.PartitionKey("bound", "", "other")); err != nil {
		t.Fatal(err)
	}
	if err := google.Refresh(database.WithTestMode(t.Context()), nil, clock, key); err != nil {
		t.Fatal(err)
	}
}

func fixtureGoogleCalendar(ownerKey string) GoogleCalendar {
	values := map[string]string{
		"PERSONAL_PLANNER_GOOGLE_CLIENT_ID": " disposable-client ",
		"PERSONAL_PLANNER_GOOGLE_OWNER_KEY": ownerKey,
	}
	return LoadGoogleCalendar(func(key string) string { return values[key] })
}

type providerTransport func(*http.Request) (*http.Response, error)

func (transport providerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return transport(req)
}

func TestConfiguredGoogleCalendarRequiresReadOnlyGrantBeforeCalendarRead(t *testing.T) {
	ctx := t.Context()
	clock := schedule.NewFake(time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC))
	key := workspaceaccess.PartitionKey("bound", "", "credential-owner")
	google := fixtureGoogleCalendar(key)
	authority, err := credentialauthority.OpenEncryptedFile(filepath.Join(t.TempDir(), "credentials"), "disposable fixture passphrase")
	require.NoError(t, err)
	google.openAuthority = func() (*credentialauthority.Authority, error) { return authority, nil }
	ref, err := credentialauthority.ParseIdentity("vrooli/personal-planner/google-calendar/" + key)
	require.NoError(t, err)
	require.NoError(t, authority.Put(ref, "refresh-token", "disposable-refresh"))
	require.NoError(t, authority.Put(ref, "client-secret", "disposable-secret"))

	scope := "https://www.googleapis.com/auth/calendar"
	var tokenRequests, calendarRequests int
	client := google.client.(*http.Client)
	client.Transport = providerTransport(func(req *http.Request) (*http.Response, error) {
		out := httptest.NewRecorder()
		switch req.URL.Host {
		case "oauth2.googleapis.com":
			tokenRequests++
			require.Equal(t, http.MethodPost, req.Method)
			require.Equal(t, "/token", req.URL.Path)
			require.NoError(t, req.ParseForm())
			require.Equal(t, "disposable-client", req.Form.Get("client_id"))
			require.Equal(t, "disposable-secret", req.Form.Get("client_secret"))
			require.Equal(t, "disposable-refresh", req.Form.Get("refresh_token"))
			fmt.Fprintf(out, `{"access_token":"disposable-access","token_type":"Bearer","scope":%q}`, scope)
		case "www.googleapis.com":
			calendarRequests++
			require.Equal(t, http.MethodGet, req.Method)
			require.Equal(t, "Bearer disposable-access", req.Header.Get("Authorization"))
			switch req.URL.Path {
			case "/calendar/v3/users/me/calendarList":
				fmt.Fprint(out, `{"items":[{"id":"fixture","primary":true,"accessRole":"reader"}]}`)
			case "/calendar/v3/calendars/fixture/events":
				fmt.Fprint(out, `{"items":[{"id":"busy-1","status":"confirmed","start":{"dateTime":"2026-12-02T11:00:00Z"},"end":{"dateTime":"2026-12-02T11:30:00Z"}}],"nextSyncToken":"fixture-cursor"}`)
			default:
				t.Fatalf("unexpected Calendar operation %s", req.URL.Path)
			}
		default:
			t.Fatalf("unexpected request host %s", req.URL.Host)
		}
		return out.Result(), nil
	})
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	_, err = db.Exec(Schema() + calendar.Schema())
	require.NoError(t, err)
	service := google.service(database.NewFromPrimary(db), clock,
		func(context.Context) bool { return true },
		func(context.Context) (*time.Location, error) { return time.UTC, nil })
	items, err := service.List(ctx)
	require.NoError(t, err)
	require.Len(t, items, 1)
	initial := items[0]
	broad, err := service.Sync(ctx, d.SyncInput{ID: initial.ID, ExpectedRevision: initial.Revision})
	require.NoError(t, err)
	require.Equal(t, "reauth_required", broad.Status)
	require.Equal(t, 1, tokenRequests)
	require.Zero(t, calendarRequests)

	scope = d.GoogleReadOnlyScope
	accepted, err := service.Sync(ctx, d.SyncInput{ID: broad.ID, ExpectedRevision: broad.Revision})
	require.NoError(t, err)
	require.Equal(t, "synced", accepted.Status)
	require.Equal(t, 2, tokenRequests)
	require.Equal(t, 2, calendarRequests)
	var count int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM imported_events`).Scan(&count))
	require.Equal(t, 1, count)
}
