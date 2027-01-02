package main

import (
	"context"
	"crypto/rsa"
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
	"github.com/vrooli/api-core/timerequests"

	accessH "personal-planner/handlers/access"
	portfolioReadH "personal-planner/handlers/portfolioread"
	"personal-planner/internal/portfolioread"
	"personal-planner/internal/portfoliosync"
	"personal-planner/internal/workspaceaccess"
)

// fakePortfolio stands in for Portfolio's schedule reader: operator events
// (owner actions) and the Content Desk owner work Portfolio relays.
type fakePortfolio struct {
	mu       sync.Mutex
	revision int
	events   []map[string]any
	desk     []deskWork
}

// deskWork is one piece of Content Desk owner work in Portfolio's schedule.
type deskWork struct {
	ID, SemanticType, WantedBy, CompletionMeaning, Line, Milestone string
	Revision                                                       int64
}

func (p *fakePortfolio) Read(context.Context, string) ([]byte, error) {
	return nil, errors.New("only the schedule is published here")
}

func (p *fakePortfolio) ReadSchedule(context.Context) ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	items := make([]map[string]any, 0, len(p.desk))
	for _, item := range p.desk {
		eventTime := map[string]any{"value": nil, "meaning": "unspecified", "precision": "unspecified", "timeZone": "UTC"}
		if item.WantedBy != "" {
			eventTime = map[string]any{"value": item.WantedBy, "meaning": "wanted-by", "precision": "date", "timeZone": "UTC"}
		}
		row := map[string]any{
			"id": portfolioread.ContentDeskSourceID + ":" + item.ID, "sourceId": portfolioread.ContentDeskSourceID,
			"sourceItemId": item.ID, "revision": item.Revision, "sourceRevisionId": fmt.Sprintf("srv-%d", item.Revision),
			"sourceFreshness": "fresh", "sourceCompleteness": "complete", "ownerLifecycle": "open",
			"workIntent": map[string]any{"semanticType": item.SemanticType, "status": "open"},
			"eventTime":  eventTime, "ownerRoute": "", "ownerRouteState": "unavailable",
			"ownerMetadata": map[string]any{"completionMeaning": item.CompletionMeaning, "observedAt": time.Now().UTC().Format(time.RFC3339Nano),
				"privacyClass": portfolioread.ApprovedOwnerPrivacyClass},
			"effort": map[string]any{"state": "unknown"},
		}
		if item.Line != "" {
			row["portfolioRef"] = map[string]any{"line": item.Line, "milestone": item.Milestone}
		}
		items = append(items, row)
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
		"sources": []map[string]any{{"id": portfolioread.OperatorScheduleSource, "revision": revision, "availability": "available", "completeness": "complete", "observedAt": now}},
		"roadmap": []any{}, "events": append([]map[string]any{}, p.events...), "ownerWork": json.RawMessage(ownerWork),
	})
}

// publish replaces Portfolio's events and owner work and has the owner
// refresh the schedule.
func (p *fakePortfolio) publish(t *testing.T, server *httptest.Server, token string, events []map[string]any, desk ...deskWork) {
	t.Helper()
	p.mu.Lock()
	p.revision++
	p.events, p.desk = events, desk
	p.mu.Unlock()
	restCall(t, server, http.MethodPost, portfolioReadH.ScheduleRefreshRoot, token, nil, http.StatusOK, nil)
}

// operatorAction is one Portfolio schedule event that asks the owner to act.
func operatorAction(id, title string, at time.Time, meaning string) map[string]any {
	return map[string]any{
		"id": id, "title": title, "status": "planned", "at": at, "operator_action": "Do: " + title, "timeMeaning": meaning,
		"source": map[string]any{"id": portfolioread.OperatorScheduleSource},
	}
}

// ownedPortfolio is a Portfolio that belongs to the scenario-authenticator
// subject's workspace, as the installation owner's would.
func ownedPortfolio(reader portfoliosync.Reader, subject string) plannerPortfolio {
	return plannerPortfolio{Reader: reader, OwnerKey: workspaceaccess.PartitionKey("scenario_authenticator", "scenario-authenticator", subject)}
}

func openWorkspaceRuntimeWithPortfolio(t *testing.T, root string, config authn.Config, portfolio plannerPortfolio) (*httptest.Server, func()) {
	t.Helper()
	return openWorkspaceRuntimeWithOptions(t, root, config, runtimeOptions{Portfolio: portfolio})
}

func openWorkspaceRuntimeWithOptions(t *testing.T, root string, config authn.Config, options runtimeOptions) (*httptest.Server, func()) {
	t.Helper()
	resolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileDesktop})
	require.NoError(t, err)
	paths, err := resolver.Resolve(storage.Options{ScenarioID: workspaceaccess.Resource, RootOverride: root})
	require.NoError(t, err)
	handler, cleanup, err := plannerRuntimeWithOptions(t.Context(), filepath.Join(root, "workspaces"), paths, log.New(io.Discard, "", 0),
		options, accessH.Module(workspaceaccess.OwnerKey))
	require.NoError(t, err)
	server := httptest.NewServer(authn.Middleware(config)(handler))
	return server, func() {
		server.Close()
		require.NoError(t, cleanup())
	}
}

// restCall sends one JSON request and decodes the answer into target.
func restCall(t *testing.T, server *httptest.Server, method, path, token string, input any, wantStatus int, target any) []byte {
	t.Helper()
	var raw []byte
	if input != nil {
		var err error
		raw, err = json.Marshal(input)
		require.NoError(t, err)
	}
	resp, body := portabilityRequest(t, server, method, path, token, raw, "")
	require.Equal(t, wantStatus, resp.StatusCode, string(body))
	if target != nil {
		require.NoError(t, json.Unmarshal(body, target), string(body))
	}
	return body
}

// ownedRuntime is a production runtime whose installation owner is
// subject, so apps' time requests land in that owner's workspace. It returns
// the signing key and the owner's token; the owner has used Planner once.
func ownedRuntime(t *testing.T, subject string, reader portfoliosync.Reader, options runtimeOptions) (*httptest.Server, *rsa.PrivateKey, string) {
	t.Helper()
	key, keysURL := workspaceSigningFixture(t)
	// The time-request verifier reads the same keys as the owner's sign-in.
	t.Setenv("VROOLI_AUTH_SCENARIO_JWKS_URL", keysURL)
	config, err := plannerAuthentication(func(k string) string {
		if k == "VROOLI_AUTH_SCENARIO_JWKS_URL" {
			return keysURL
		}
		return ""
	})
	require.NoError(t, err)
	options.Portfolio = ownedPortfolio(reader, subject)
	server, stop := openWorkspaceRuntimeWithOptions(t, t.TempDir(), config, options)
	t.Cleanup(stop)
	owner := workspaceJWT(t, key, subject, testAudience, time.Now().Add(time.Hour))
	workEveryDay(t, server, owner)
	return server, key, owner
}

// appToken is the service token scenario-authenticator issues app's
// time-request principal.
func appToken(t *testing.T, key *rsa.PrivateKey, app string) string {
	t.Helper()
	return workspaceSignedClaims(t, key, map[string]any{
		"sub": timerequests.Principal(app), "iss": "scenario-authenticator", "aud": timerequests.Audience,
		"scope": []string{timerequests.Scope}, "actor_kind": "service", "exp": time.Now().Add(time.Hour).Unix(),
	})
}
