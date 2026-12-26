package main

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/storage"
	calconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar/calendar_v1connect"
	inboxconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/inbox/inbox_v1connect"

	accessH "personal-planner/handlers/access"
	portfolioReadH "personal-planner/handlers/portfolioread"
	"personal-planner/internal/portfolioread"
	"personal-planner/internal/workspaceaccess"
)

// portfolioCLIFixture is a Portfolio install under a synthetic home: a
// steward.py that prints a fresh schedule with one owner action, or fails
// while the "offline" file exists beside it.
const portfolioCLIFixture = `import datetime, json, os, sys
if os.path.exists(os.path.join(os.path.dirname(__file__), "offline")):
    sys.exit("Portfolio is offline")
now = datetime.datetime.now(datetime.timezone.utc)
stamp = lambda t: t.isoformat().replace("+00:00", "Z")
source = {"id": "portfolio.operator-schedule", "revision": "r1", "availability": "available", "completeness": "complete", "observedAt": stamp(now)}
event = {"id": "sync-action", "title": "Read the branding page", "status": "planned", "at": stamp(now + datetime.timedelta(hours=2)),
         "operator_action": "Open the admin page and read the base URL.", "timeMeaning": "unspecified", "source": {"id": source["id"]}}
print(json.dumps({"contract": "portfolio.schedule", "version": 2, "producer": "portfolio", "revision": "r1", "availability": "available",
                  "completeness": "complete", "timezone": "UTC", "observedAt": stamp(now), "freshUntil": stamp(now + datetime.timedelta(days=1)),
                  "sources": [source], "roadmap": [], "events": [event]}))
`

// In the default remote_vrooli mode Planner finds the owner's Portfolio the
// same way personal_local does and keeps it current by itself: the Inbox and
// the calendar feed show Portfolio's rows without any page asking for a
// refresh, only the installation owner's workspace ever reads Portfolio, and
// a failed read keeps the last rows and says they are stale.
func TestPortfolioSyncInDefaultRemoteMode(t *testing.T) {
	home := t.TempDir()
	install := filepath.Join(home, ".vrooli", "portfolio", "steward", "bin")
	require.NoError(t, os.MkdirAll(install, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(install, "steward.py"), []byte(portfolioCLIFixture), 0o644))
	reader, err := plannerPortfolioReaderAtHome(home, home)
	require.NoError(t, err)
	require.NotNil(t, reader, "discovery finds the install")

	signing, config := workspaceJWTConfiguration(t)
	root := t.TempDir()
	resolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileDesktop})
	require.NoError(t, err)
	paths, err := resolver.Resolve(storage.Options{ScenarioID: workspaceaccess.Resource, RootOverride: root})
	require.NoError(t, err)
	portfolio := plannerPortfolio{Reader: reader, OwnerKey: workspaceaccess.InstallationOwnerKey(config.OwnerBindings)}
	handler, cleanup, err := plannerRuntimeWithOptions(t.Context(), filepath.Join(root, "workspaces"), paths, log.New(io.Discard, "", 0),
		runtimeOptions{Portfolio: portfolio, Placement: true, PlacementTick: 50 * time.Millisecond}, accessH.ModuleForMode(workspaceaccess.OwnerKey, remoteVrooliMode))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, cleanup()) })
	server := plannerServerConfiguration(remoteVrooliMode, config, handler)
	running := httptest.NewServer(authn.Middleware(*server.Authentication)(server.Handler))
	t.Cleanup(running.Close)

	post := func(path, body string, headers map[string]string) string {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, running.URL+path, strings.NewReader(body))
		require.NoError(t, err)
		req.Host = "localhost:20003"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Connect-Protocol-Version", "1")
		for name, value := range headers {
			req.Header.Set(name, value)
		}
		response, err := running.Client().Do(req)
		require.NoError(t, err)
		defer response.Body.Close()
		payload, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, response.StatusCode, string(payload))
		return string(payload)
	}
	type sync struct {
		State      string    `json:"state"`
		ObservedAt time.Time `json:"observedAt"`
	}
	type inboxList struct {
		Items []struct {
			SourceID         string `json:"sourceId"`
			CalendarSourceID string `json:"calendarSourceId"`
			Title            string `json:"title"`
		} `json:"items"`
		Portfolio *sync `json:"portfolio"`
	}
	inbox := func(headers map[string]string) inboxList {
		t.Helper()
		var list inboxList
		require.NoError(t, json.Unmarshal([]byte(post(inboxconnect.InboxServiceListInboxProcedure, `{}`, headers)), &list))
		return list
	}
	owner := map[string]string{"Sec-Fetch-Site": "same-origin"}

	// The owner opens the Inbox; nothing asked for a refresh. Portfolio's
	// action needs no decision there: the planner places it.
	list := inbox(owner)
	require.Empty(t, list.Items)
	require.NotNil(t, list.Portfolio)
	require.Equal(t, "PORTFOLIO_SYNC_STATE_CURRENT", list.Portfolio.State)
	read := list.Portfolio.ObservedAt
	require.WithinDuration(t, time.Now(), read, time.Minute)

	// The calendar feed shows it as Portfolio's block, with the same status.
	today := time.Now().UTC().Format(time.DateOnly)
	end := time.Now().UTC().Add(7 * 24 * time.Hour).Format(time.DateOnly)
	type feedItem struct {
		SourceID string `json:"sourceId"`
		Title    string `json:"title"`
		Flexible bool   `json:"flexible"`
	}
	var feed struct {
		Items     []feedItem `json:"items"`
		Portfolio *sync      `json:"portfolio"`
	}
	readFeed := func() {
		t.Helper()
		require.NoError(t, json.Unmarshal([]byte(post(calconnect.CalendarServiceListCalendarFeedProcedure,
			`{"startLocalDate":"`+today+`","endLocalDate":"`+end+`"}`, owner)), &feed))
	}
	branding := feedItem{"app:portfolio", "Read the branding page", true}
	require.Eventually(t, func() bool { readFeed(); return slices.Contains(feed.Items, branding) }, 10*time.Second, 50*time.Millisecond)
	require.Equal(t, "PORTFOLIO_SYNC_STATE_CURRENT", feed.Portfolio.State)

	// Another signed-in person has no Portfolio: no rows, no status, and an
	// explicit refresh never reads the owner's Portfolio for them.
	someone := map[string]string{"Authorization": "Bearer " + workspaceJWT(t, signing, "someone-signed-in", testAudience, time.Now().Add(time.Hour))}
	theirs := inbox(someone)
	require.Empty(t, theirs.Items)
	require.Nil(t, theirs.Portfolio)
	refreshed := post(portfolioReadH.ScheduleRefreshRoot, ``, someone)
	require.NotContains(t, refreshed, "branding")
	require.Empty(t, inbox(someone).Items)

	// Portfolio goes offline: an explicit refresh records the failed read;
	// the owner keeps the last rows, marked stale with when they were read.
	require.NoError(t, os.WriteFile(filepath.Join(install, "offline"), nil, 0o644))
	var view portfolioread.ScheduleView
	require.NoError(t, json.Unmarshal([]byte(post(portfolioReadH.ScheduleRefreshRoot, ``, owner)), &view))
	require.Equal(t, "unavailable", view.Observation.State)
	list = inbox(owner)
	require.Equal(t, "PORTFOLIO_SYNC_STATE_STALE", list.Portfolio.State)
	require.True(t, read.Equal(list.Portfolio.ObservedAt))
	readFeed()
	require.Contains(t, feed.Items, branding, "a failed read withdraws nothing")
}
