package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/storage"
	inboxv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/inbox"
	inboxconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/inbox/inbox_v1connect"

	accessH "personal-planner/handlers/access"
	portfolioReadH "personal-planner/handlers/portfolioread"
	sourceintakeH "personal-planner/handlers/sourceintake"
	"personal-planner/internal/portfolioread"
	"personal-planner/internal/portfoliosync"
	"personal-planner/internal/sourceintake"
	"personal-planner/internal/workspaceaccess"
)

// contentDeskPortfolio stands in for Portfolio's schedule reader: Content
// Desk work reaches Planner only as owner work in that schedule, the way
// Portfolio relays Content Desk's work intents (a tombstone as "withdrawn").
type contentDeskPortfolio struct {
	mu       sync.Mutex
	revision int
	items    []sourceintake.ContentDeskWorkIntent
	// events are the schedule's operator events (Portfolio actions).
	events []map[string]any
}

func (p *contentDeskPortfolio) Read(context.Context, string) ([]byte, error) {
	return nil, errors.New("only the schedule is published here")
}

func (p *contentDeskPortfolio) ReadSchedule(context.Context) ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	items := make([]map[string]any, 0, len(p.items))
	for _, item := range p.items {
		items = append(items, ownerWorkItem(item))
	}
	ownerWork, err := json.Marshal(map[string]any{
		"contract": portfolioread.OwnerWorkContract, "version": portfolioread.OwnerWorkVersion,
		"availability": "available", "completeness": "complete",
		"sourceStates": []map[string]any{{"sourceId": portfolioread.ContentDeskSourceID, "availability": "available", "completeness": "complete", "freshness": "fresh"}},
		"items":        items,
	})
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	revision := fmt.Sprintf("r%d", p.revision)
	return json.Marshal(map[string]any{
		"contract": "portfolio.schedule", "version": 2, "producer": "portfolio", "revision": revision,
		"availability": "available", "completeness": "complete", "timezone": "UTC",
		"observedAt": now, "freshUntil": now.Add(24 * time.Hour),
		"sources": []map[string]any{{"id": "portfolio.operator-schedule", "revision": revision, "availability": "available", "completeness": "complete", "observedAt": now}},
		"roadmap": []any{}, "events": append([]map[string]any{}, p.events...), "ownerWork": json.RawMessage(ownerWork),
	})
}

// ownerWorkItem is Portfolio's owner-work projection of one Content Desk work
// intent (steward owner_aggregation._item).
func ownerWorkItem(item sourceintake.ContentDeskWorkIntent) map[string]any {
	status := item.Status
	if item.Tombstone {
		status = "withdrawn"
	}
	eventTime := map[string]any{"value": nil, "meaning": "unspecified", "precision": "unspecified", "timeZone": item.TimeZone}
	if item.WantedByDate != "" {
		eventTime = map[string]any{"value": item.WantedByDate, "meaning": "wanted-by", "precision": "date", "timeZone": item.TimeZone}
	}
	return map[string]any{
		"id": portfolioread.ContentDeskSourceID + ":" + item.ID, "sourceId": portfolioread.ContentDeskSourceID,
		"sourceItemId": item.ID, "revision": item.Revision, "sourceRevisionId": item.SourceRevisionID,
		"sourceFreshness": "fresh", "sourceCompleteness": "complete", "ownerLifecycle": status,
		"workIntent": map[string]any{"semanticType": item.SemanticType, "status": status},
		"eventTime":  eventTime, "ownerRoute": "", "ownerRouteState": "unavailable",
		"ownerMetadata": map[string]any{"completionMeaning": item.CompletionMeaning, "observedAt": item.ObservedAt.Format(time.RFC3339Nano),
			"privacyClass": portfolioread.ApprovedOwnerPrivacyClass},
		"effort": map[string]any{"state": "unknown"},
	}
}

// publish makes items Portfolio's current owner work and has the owner
// refresh the schedule.
func (p *contentDeskPortfolio) publish(t *testing.T, server *httptest.Server, token string, items ...sourceintake.ContentDeskWorkIntent) {
	t.Helper()
	p.mu.Lock()
	p.revision++
	p.items = items
	p.mu.Unlock()
	sourceCall(t, server, http.MethodPost, portfolioReadH.ScheduleRefreshRoot, token, nil, http.StatusOK, nil)
}

// takeIn is the owner's Inbox decision on Content Desk owner work: giving
// its estimate delivers it through source intake.
func takeInContentDesk(t *testing.T, server *httptest.Server, token, workID string, minutes int32) sourceintake.Entry {
	t.Helper()
	inbox := inboxconnect.NewInboxServiceClient(server.Client(), server.URL)
	_, err := inbox.TriageInboxItem(t.Context(), workspaceRequest(&inboxv1.TriageInboxItemRequest{
		Ref:    &inboxv1.InboxItemRef{Kind: inboxv1.InboxItemKind_INBOX_ITEM_KIND_OWNER_WORK, Id: workID},
		Action: inboxv1.TriageAction_TRIAGE_ACTION_ESTIMATE, EstimateMinutes: &minutes, IdempotencyKey: "take-in-" + workID,
	}, token))
	require.NoError(t, err)
	return contentDeskEntry(t, server, token, workID)
}

// contentDeskEntry is Planner's source request for one Content Desk work id.
func contentDeskEntry(t *testing.T, server *httptest.Server, token, workID string) sourceintake.Entry {
	t.Helper()
	var entries []sourceintake.Entry
	sourceCall(t, server, http.MethodGet, sourceintakeH.Root+"/intents?source="+sourceintake.ContentDeskSource, token, nil, http.StatusOK, &entries)
	for _, entry := range entries {
		if entry.Intent.Source.ObjectID == workID {
			return entry
		}
	}
	t.Fatalf("no source request for Content Desk work %s in %+v", workID, entries)
	return sourceintake.Entry{}
}

// ownedPortfolio is a Portfolio that belongs to the scenario-authenticator
// subject's workspace, as the installation owner's would.
func ownedPortfolio(reader portfoliosync.Reader, subject string) plannerPortfolio {
	return plannerPortfolio{Reader: reader, OwnerKey: workspaceaccess.PartitionKey("scenario_authenticator", "scenario-authenticator", subject)}
}

func openWorkspaceRuntimeWithPortfolio(t *testing.T, root string, config authn.Config, portfolio plannerPortfolio) (*httptest.Server, func()) {
	t.Helper()
	resolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileDesktop})
	require.NoError(t, err)
	paths, err := resolver.Resolve(storage.Options{ScenarioID: workspaceaccess.Resource, RootOverride: root})
	require.NoError(t, err)
	handler, cleanup, err := plannerRuntimeWithPortfolio(t.Context(), filepath.Join(root, "workspaces"), paths, log.New(io.Discard, "", 0),
		portfolio, accessH.Module(workspaceaccess.OwnerKey))
	require.NoError(t, err)
	server := httptest.NewServer(authn.Middleware(config)(handler))
	return server, func() {
		server.Close()
		require.NoError(t, cleanup())
	}
}
