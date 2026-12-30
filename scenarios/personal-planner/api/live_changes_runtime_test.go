package main

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/storage"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/dev-routing/v1/routing"
	routingconnect "github.com/vrooli/vrooli/packages/proto/gen/go/dev-routing/v1/routing/routing_v1connect"
	livechangev1 "github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1"
	livechangev1connect "github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1/livechangev1connect"
	workv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work"
	workconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work/work_v1connect"
	"google.golang.org/protobuf/proto"

	portabilityH "personal-planner/handlers/portability"
	"personal-planner/internal/workspaceaccess"
)

type liveCallResult struct {
	cursor  string
	header  http.Header
	err     error
	elapsed time.Duration
}

func liveWatch(ctx context.Context, client livechangev1connect.ChangeFeedServiceClient, token, after, workspace string) liveCallResult {
	return liveWatchHeaders(ctx, client, token, after, workspace, nil)
}

func liveWatchHeaders(ctx context.Context, client livechangev1connect.ChangeFeedServiceClient, token, after, workspace string, extra http.Header) liveCallResult {
	req := connect.NewRequest(&livechangev1.WatchChangesRequest{After: after})
	if token != "" {
		req.Header().Set("Authorization", "Bearer "+token)
	}
	if workspace != "" {
		req.Header().Set(workspaceaccess.WorkspaceHeader, workspace)
	}
	for name, values := range extra {
		for _, value := range values {
			req.Header().Add(name, value)
		}
	}
	start := time.Now()
	resp, err := client.WatchChanges(ctx, req)
	if err != nil {
		return liveCallResult{err: err, elapsed: time.Since(start)}
	}
	return liveCallResult{cursor: resp.Msg.GetCursor(), header: resp.Header().Clone(), elapsed: time.Since(start)}
}

func workspaceHeaderRequest[T any](message *T, headers http.Header) *connect.Request[T] {
	request := connect.NewRequest(message)
	for name, values := range headers {
		for _, value := range values {
			request.Header().Add(name, value)
		}
	}
	return request
}

func decodeLiveCursor(t *testing.T, result liveCallResult) string {
	t.Helper()
	require.NoError(t, result.err)
	require.NotEmpty(t, result.cursor)
	require.Contains(t, strings.ToLower(result.header.Get("Cache-Control")), "no-store")
	return result.cursor
}

func TestLiveChangesConcurrentClientsReconnectAndIsolation(t *testing.T) {
	root := t.TempDir()
	key, config := workspaceJWTConfiguration(t)
	expires := time.Now().Add(time.Hour)
	alice := workspaceJWT(t, key, "live-alice", testAudience, expires)
	bob := workspaceJWT(t, key, "live-bob", testAudience, expires)
	server, stop := openWorkspaceRuntime(t, root, config)
	t.Cleanup(stop)
	liveClient := livechangev1connect.NewChangeFeedServiceClient(server.Client(), server.URL)
	ctx := t.Context()
	work := workconnect.NewWorkServiceClient(server.Client(), server.URL)

	initial := decodeLiveCursor(t, liveWatch(ctx, liveClient, alice, "", ""))
	wait := func(token, after string) (context.CancelFunc, <-chan liveCallResult) {
		waitCtx, cancel := context.WithCancel(ctx)
		out := make(chan liveCallResult, 1)
		go func() { out <- liveWatch(waitCtx, liveClient, token, after, "") }()
		return cancel, out
	}
	await := func(ch <-chan liveCallResult) liveCallResult {
		t.Helper()
		select {
		case result := <-ch:
			return result
		case <-time.After(5 * time.Second):
			t.Fatal("live change wait did not return")
			return liveCallResult{}
		}
	}
	create := func(token, title, idempotencyKey string) {
		t.Helper()
		_, err := work.CreateWorkItem(ctx, workspaceRequest(&workv1.CreateWorkItemRequest{
			Title: title, RemainingMinutes: 15, IdempotencyKey: idempotencyKey,
		}, token))
		require.NoError(t, err)
	}

	// One client waits while a second client writes to the same workspace.
	cancelFirst, firstWait := wait(alice, initial)
	time.Sleep(150 * time.Millisecond)
	create(alice, "Concurrent live write", "live-write-1")
	first := await(firstWait)
	cancelFirst()
	cursorOne := decodeLiveCursor(t, first)
	require.NotEqual(t, initial, cursorOne)

	// Reconnecting with the cursor from the previous response observes the next write.
	cancelSecond, secondWait := wait(alice, cursorOne)
	time.Sleep(100 * time.Millisecond)
	create(alice, "Second concurrent live write", "live-write-2")
	second := await(secondWait)
	cancelSecond()
	cursorTwo := decodeLiveCursor(t, second)
	require.NotEqual(t, cursorOne, cursorTwo)

	// A canceled waiter reconnects with its last cursor after the write and catches up immediately.
	cancelAborted, abortedWait := wait(alice, cursorTwo)
	time.Sleep(100 * time.Millisecond)
	cancelAborted()
	select {
	case <-abortedWait:
	case <-time.After(2 * time.Second):
		t.Fatal("canceled live change wait did not stop")
	}
	create(alice, "Write while disconnected", "live-write-3")
	reconnected := decodeLiveCursor(t, liveWatch(ctx, liveClient, alice, cursorTwo, ""))
	require.NotEqual(t, cursorTwo, reconnected)

	// Another workspace never observes this workspace's writes and keeps holding.
	bobCursor := decodeLiveCursor(t, liveWatch(ctx, liveClient, bob, "", ""))
	cancelBob, bobWait := wait(bob, bobCursor)
	time.Sleep(100 * time.Millisecond)
	create(alice, "Workspace-scoped write", "live-write-4")
	select {
	case result := <-bobWait:
		t.Fatalf("another workspace's wait observed a write: cursor=%q err=%v", result.cursor, result.err)
	case <-time.After(900 * time.Millisecond):
	}
	cancelBob()
	select {
	case <-bobWait:
	case <-time.After(2 * time.Second):
		t.Fatal("canceled isolated live change wait did not stop")
	}
	require.Equal(t, bobCursor, decodeLiveCursor(t, liveWatch(ctx, liveClient, bob, "", "")))

	// Authentication and workspace-pin permissions still gate the route.
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(liveWatch(ctx, liveClient, "", "", "").err))
	aliceWorkspace := workspaceaccess.PartitionKey("scenario_authenticator", "scenario-authenticator", "live-alice")
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(liveWatch(ctx, liveClient, bob, "", aliceWorkspace).err))
	agent := workspaceSignedClaims(t, key, map[string]any{
		"sub": "live-agent", "iss": "scenario-authenticator", "aud": testAudience,
		"exp": expires.Unix(), "actor_kind": "agent",
	})
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(liveWatch(ctx, liveClient, agent, "", "").err))
}

// This proves two independent sessions of the same verified owner, plus the
// separately verified Cloudflare Access identity explicitly linked to that
// canonical owner, observe one workspace through the runtime auth path. It
// does not prove sharing between arbitrary people: operator-owned bindings are
// the only reason these identities share a partition, so it says nothing about
// unbound third parties, equal emails/subjects, account-linking consent,
// cross-device transport, or revocation beyond the rejected expired/invalid
// credentials exercised here.
func TestLiveChangesCanonicalOwnerSessionsShareUpdates(t *testing.T) {
	key, keysURL := workspaceSigningFixture(t)
	const (
		canonicalSubject   = "live-canonical-owner"
		scenarioSubject    = "live-canonical-scenario-subject"
		cloudflareSubject  = "live-canonical-cloudflare-subject"
		cloudflareIssuer   = "https://fixture-team.cloudflareaccess.com"
		cloudflareAudience = "fixture-live-planner-access"
	)
	bindings, err := json.Marshal([]authn.OwnerBinding{
		{Source: identity.SourceScenarioAuthenticator, Subject: scenarioSubject, CanonicalSubject: canonicalSubject, Resources: []string{workspaceaccess.Resource}},
		{Source: identity.SourceCloudflareAccess, Subject: cloudflareSubject, CanonicalSubject: canonicalSubject, Resources: []string{workspaceaccess.Resource}},
	})
	require.NoError(t, err)
	config, err := plannerAuthentication(func(name string) string {
		switch name {
		case "VROOLI_AUTH_PROVIDERS":
			return "scenario_authenticator,cloudflare_access"
		case "VROOLI_AUTH_SCENARIO_JWKS_URL":
			return keysURL
		case "VROOLI_CLOUDFLARE_ACCESS_TEAM_DOMAIN":
			return cloudflareIssuer
		case "VROOLI_CLOUDFLARE_ACCESS_AUDIENCE":
			return cloudflareAudience
		case "VROOLI_CLOUDFLARE_ACCESS_JWKS_URL":
			return keysURL
		case "VROOLI_AUTH_OWNER_BINDINGS":
			return string(bindings)
		case "VROOLI_SCENARIO":
			return workspaceaccess.Resource
		}
		return ""
	})
	require.NoError(t, err)

	expires := time.Now().Add(time.Hour)
	scenarioToken := func(sessionID string, expiration time.Time) string {
		return workspaceSignedClaims(t, key, map[string]any{
			"sub": scenarioSubject, "iss": "scenario-authenticator", "aud": testAudience,
			"exp": expiration.Unix(), "actor_kind": "human", "jti": sessionID,
		})
	}
	accessToken := func(sessionID string, expiration time.Time) string {
		return workspaceSignedClaims(t, key, map[string]any{
			"sub": cloudflareSubject, "iss": cloudflareIssuer, "aud": []string{cloudflareAudience},
			"exp": expiration.Unix(), "type": "app", "email": "owner@example.test", "jti": sessionID,
		})
	}
	sessionA := scenarioToken("live-owner-session-a", expires)
	sessionB := scenarioToken("live-owner-session-b", expires.Add(time.Minute))
	require.NotEqual(t, sessionA, sessionB)
	access := accessToken("live-owner-access-session", expires)
	other := workspaceJWT(t, key, "live-unbound-other", testAudience, expires)
	expiredScenario := scenarioToken("live-owner-expired-session", time.Now().Add(-time.Hour))
	expiredAccess := accessToken("live-owner-expired-access", time.Now().Add(-time.Hour))

	server, stop := openWorkspaceRuntime(t, t.TempDir(), config)
	t.Cleanup(stop)
	liveClient := livechangev1connect.NewChangeFeedServiceClient(server.Client(), server.URL)
	work := workconnect.NewWorkServiceClient(server.Client(), server.URL)
	ctx := t.Context()

	type authenticatedSession struct {
		name    string
		headers http.Header
	}
	bearer := func(token string) http.Header {
		return http.Header{"Authorization": []string{"Bearer " + token}}
	}
	ownerA := authenticatedSession{name: "scenario session A", headers: bearer(sessionA)}
	ownerB := authenticatedSession{name: "scenario session B", headers: bearer(sessionB)}
	ownerAccess := authenticatedSession{name: "Cloudflare Access session", headers: http.Header{
		"Cf-Access-Jwt-Assertion": []string{access},
	}}
	otherSession := authenticatedSession{name: "unbound other user", headers: bearer(other)}

	watch := func(session authenticatedSession, after string) liveCallResult {
		return liveWatchHeaders(ctx, liveClient, "", after, "", session.headers)
	}
	hold := func(session authenticatedSession, after string) (context.CancelFunc, <-chan liveCallResult) {
		waitCtx, cancel := context.WithCancel(ctx)
		out := make(chan liveCallResult, 1)
		go func() { out <- liveWatchHeaders(waitCtx, liveClient, "", after, "", session.headers) }()
		return cancel, out
	}
	await := func(ch <-chan liveCallResult) liveCallResult {
		t.Helper()
		select {
		case result := <-ch:
			return result
		case <-time.After(5 * time.Second):
			t.Fatal("live change wait did not return")
			return liveCallResult{}
		}
	}
	create := func(session authenticatedSession, title, idempotencyKey string) *workv1.WorkItem {
		t.Helper()
		resp, err := work.CreateWorkItem(ctx, workspaceHeaderRequest(&workv1.CreateWorkItemRequest{
			Title: title, RemainingMinutes: 15, IdempotencyKey: idempotencyKey,
		}, session.headers))
		require.NoError(t, err)
		return resp.Msg.GetWorkItem()
	}
	update := func(session authenticatedSession, id string, expectedRevision int64, title string) *workv1.WorkItem {
		t.Helper()
		resp, err := work.UpdateWorkItem(ctx, workspaceHeaderRequest(&workv1.UpdateWorkItemRequest{
			Id: id, ExpectedRevision: expectedRevision, Title: proto.String(title),
		}, session.headers))
		require.NoError(t, err)
		return resp.Msg.GetWorkItem()
	}
	get := func(session authenticatedSession, id string) *workv1.WorkItem {
		t.Helper()
		resp, err := work.GetWorkItem(ctx, workspaceHeaderRequest(&workv1.GetWorkItemRequest{Id: id}, session.headers))
		require.NoError(t, err)
		return resp.Msg.GetWorkItem()
	}

	item := create(ownerA, "Canonical owner work", "live-canonical-owner-seed")
	require.EqualValues(t, 1, item.GetRevision())
	seededCursor := decodeLiveCursor(t, watch(ownerB, ""))
	require.Equal(t, seededCursor, decodeLiveCursor(t, watch(ownerA, "")),
		"two tokens for the bound owner must observe one workspace cursor")
	require.Equal(t, seededCursor, decodeLiveCursor(t, watch(ownerAccess, "")),
		"the separately verified Access identity linked to the canonical owner must observe the same workspace")
	otherCursor := decodeLiveCursor(t, watch(otherSession, ""))
	require.NotEqual(t, seededCursor, otherCursor)

	// Session A writes while session B's Connect watch is already held.
	cancelB, heldB := hold(ownerB, seededCursor)
	time.Sleep(150 * time.Millisecond)
	updatedByA := update(ownerA, item.GetId(), item.GetRevision(), "Owner work updated by session A")
	forward := await(heldB)
	cancelB()
	cursorAfterA := decodeLiveCursor(t, forward)
	require.NotEqual(t, seededCursor, cursorAfterA)
	require.True(t, proto.Equal(updatedByA, get(ownerB, item.GetId())),
		"session B must read the exact record written by session A without reconnecting its watch")
	require.Equal(t, "Owner work updated by session A", get(ownerB, item.GetId()).GetTitle())

	// Reverse: session B writes while session A's watch is held.
	cancelA, heldA := hold(ownerA, cursorAfterA)
	time.Sleep(150 * time.Millisecond)
	updatedByB := update(ownerB, item.GetId(), updatedByA.GetRevision(), "Owner work updated by session B")
	reverse := await(heldA)
	cancelA()
	cursorAfterB := decodeLiveCursor(t, reverse)
	require.NotEqual(t, cursorAfterA, cursorAfterB)
	require.True(t, proto.Equal(updatedByB, get(ownerA, item.GetId())),
		"session A must read the exact record written by session B without reconnecting its watch")

	// The linked Cloudflare Access identity observes a scenario session's write.
	cancelAccess, heldAccess := hold(ownerAccess, cursorAfterB)
	time.Sleep(150 * time.Millisecond)
	updatedForAccess := update(ownerA, item.GetId(), updatedByB.GetRevision(), "Owner work updated for Access session")
	accessWake := await(heldAccess)
	cancelAccess()
	cursorForAccess := decodeLiveCursor(t, accessWake)
	require.NotEqual(t, cursorAfterB, cursorForAccess)
	require.True(t, proto.Equal(updatedForAccess, get(ownerAccess, item.GetId())),
		"the Access identity bound to the canonical owner must read the scenario session's exact update")

	// A canonical writer with another verified identity type wakes the scenario session.
	cancelOther, heldOther := hold(otherSession, otherCursor)
	cancelA, heldA = hold(ownerA, cursorForAccess)
	time.Sleep(150 * time.Millisecond)
	updatedByAccess := update(ownerAccess, item.GetId(), updatedForAccess.GetRevision(), "Owner work updated by Access session")
	accessWriterWake := await(heldA)
	cancelA()
	cursorAfterAccess := decodeLiveCursor(t, accessWriterWake)
	require.NotEqual(t, cursorForAccess, cursorAfterAccess)
	require.True(t, proto.Equal(updatedByAccess, get(ownerA, item.GetId())),
		"the scenario session must read the exact record written by the linked Access identity")
	select {
	case result := <-heldOther:
		t.Fatalf("an unrelated user's wait observed the canonical owner's write: cursor=%q err=%v", result.cursor, result.err)
	case <-time.After(900 * time.Millisecond):
	}
	cancelOther()
	select {
	case <-heldOther:
	case <-time.After(2 * time.Second):
		t.Fatal("canceled isolated live change wait did not stop")
	}
	require.Equal(t, otherCursor, decodeLiveCursor(t, watch(otherSession, "")),
		"the unrelated user's workspace cursor must not change")
	_, err = work.GetWorkItem(ctx, workspaceHeaderRequest(&workv1.GetWorkItemRequest{Id: item.GetId()}, otherSession.headers))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err), "%v", err)

	canonicalWorkspace := workspaceaccess.PartitionKey("bound", "", canonicalSubject)
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(liveWatchHeaders(ctx, liveClient, other, "", canonicalWorkspace, nil).err),
		"a verified caller without an owner binding cannot select the canonical workspace")
	wrongAudience := workspaceJWT(t, key, scenarioSubject, "scenario-authenticator:other-app", expires)
	for _, refused := range []struct {
		name, token string
		headers     http.Header
	}{
		{"missing credential", "", nil},
		{"invalid credential", "not-a-jwt", nil},
		{"wrong-audience owner session", wrongAudience, nil},
		{"expired owner session", expiredScenario, nil},
		{"expired Access assertion", "", http.Header{"Cf-Access-Jwt-Assertion": []string{expiredAccess}}},
	} {
		result := liveWatchHeaders(ctx, liveClient, refused.token, "", "", refused.headers)
		require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(result.err), refused.name)
		require.Empty(t, result.cursor, refused.name)
	}
}

func TestLiveChangesRestoreCommitsOnlyAppliedChanges(t *testing.T) {
	root := t.TempDir()
	key, config := workspaceJWTConfiguration(t)
	expires := time.Now().Add(time.Hour)
	source := workspaceJWT(t, key, "live-restore-source", testAudience, expires)
	target := workspaceJWT(t, key, "live-restore-target", testAudience, expires)
	server, stop := openWorkspaceRuntime(t, root, config)
	t.Cleanup(stop)
	liveClient := livechangev1connect.NewChangeFeedServiceClient(server.Client(), server.URL)
	ctx := t.Context()
	work := workconnect.NewWorkServiceClient(server.Client(), server.URL)

	_, err := work.CreateWorkItem(ctx, workspaceRequest(&workv1.CreateWorkItemRequest{
		Title: "Restorable live work", RemainingMinutes: 20, IdempotencyKey: "live-restore-work",
	}, source))
	require.NoError(t, err)
	resp, backup := portabilityRequest(t, server, http.MethodGet, portabilityH.ExportPath, source, nil, "")
	require.Equal(t, http.StatusOK, resp.StatusCode, string(backup))

	before := decodeLiveCursor(t, liveWatch(ctx, liveClient, target, "", ""))
	resp, previewBody := portabilityRequest(t, server, http.MethodPost, portabilityH.PreviewPath, target, backup, "")
	require.Equal(t, http.StatusOK, resp.StatusCode, string(previewBody))
	var preview struct {
		Digest     string `json:"digest"`
		CanRestore bool   `json:"can_restore"`
	}
	require.NoError(t, json.Unmarshal(previewBody, &preview))
	require.True(t, preview.CanRestore)
	require.Equal(t, before, decodeLiveCursor(t, liveWatch(ctx, liveClient, target, "", "")),
		"a rolled-back restore preview must not advance the workspace cursor")

	resp, body := portabilityRequest(t, server, http.MethodPost, portabilityH.RestorePath, target, backup, preview.Digest)
	require.Equal(t, http.StatusOK, resp.StatusCode, string(body))
	after := decodeLiveCursor(t, liveWatch(ctx, liveClient, target, "", ""))
	require.NotEqual(t, before, after)
	items, err := work.ListWorkItems(ctx, workspaceRequest(&workv1.ListWorkItemsRequest{}, target))
	require.NoError(t, err)
	require.Len(t, items.Msg.GetWorkItems(), 1)
	require.Equal(t, "Restorable live work", items.Msg.GetWorkItems()[0].GetTitle())
}

func TestLiveChangesTestLeaseNeverExposesWorkspaceCursor(t *testing.T) {
	t.Setenv(apihttp.TestModeForceEnableEnv, "1")
	root := t.TempDir()
	key, config := workspaceJWTConfiguration(t)
	owner := workspaceJWT(t, key, "live-lease-owner", testAudience, time.Now().Add(time.Hour))
	server, stop := openWorkspaceRuntime(t, root, config)
	t.Cleanup(stop)
	client := livechangev1connect.NewChangeFeedServiceClient(server.Client(), server.URL)
	ctx := t.Context()

	ownerCursor := decodeLiveCursor(t, liveWatch(ctx, client, owner, "", ""))
	dsn, err := storage.SQLiteDSNAt(filepath.Join(root, "fixture.db"), storage.SQLiteTuning{})
	require.NoError(t, err)
	const leaseID = "personal-planner-live-lease"
	routing := routingconnect.NewRoutingServiceClient(server.Client(), server.URL)
	_, err = routing.InstallTestPool(ctx, connect.NewRequest(&routingv1.InstallTestPoolRequest{Dsn: dsn, LeaseId: leaseID, EmptyConfig: true}))
	require.NoError(t, err)
	leaseHeaders := http.Header{apihttp.TestModeHeader: []string{"1"}, workspaceaccess.TestLeaseHeader: []string{leaseID}}
	leaseCursor := decodeLiveCursor(t, liveWatchHeaders(ctx, client, "", "", "", leaseHeaders))
	require.NotEqual(t, ownerCursor, leaseCursor)

	work := workconnect.NewWorkServiceClient(server.Client(), server.URL)
	leaseWork := connect.NewRequest(&workv1.CreateWorkItemRequest{Title: "lease only", RemainingMinutes: 10, IdempotencyKey: "live-lease-work"})
	leaseWork.Header().Set(apihttp.TestModeHeader, "1")
	leaseWork.Header().Set(workspaceaccess.TestLeaseHeader, leaseID)
	_, err = work.CreateWorkItem(ctx, leaseWork)
	require.NoError(t, err)
	leaseAfter := decodeLiveCursor(t, liveWatchHeaders(ctx, client, "", "", "", leaseHeaders))
	require.NotEqual(t, leaseCursor, leaseAfter)
	require.Equal(t, ownerCursor, decodeLiveCursor(t, liveWatch(ctx, client, owner, "", "")),
		"a leased write must not advance the production workspace cursor")

	_, err = work.CreateWorkItem(ctx, workspaceRequest(&workv1.CreateWorkItemRequest{
		Title: "production", RemainingMinutes: 10, IdempotencyKey: "live-production-work",
	}, owner))
	require.NoError(t, err)
	require.Equal(t, leaseAfter, decodeLiveCursor(t, liveWatchHeaders(ctx, client, "", "", "", leaseHeaders)),
		"a production write must not advance the leased cursor")

	_, err = routing.ClearTestPool(ctx, connect.NewRequest(&routingv1.ClearTestPoolRequest{LeaseId: leaseID}))
	require.NoError(t, err)
	cleared := liveWatchHeaders(ctx, client, "", "", "", leaseHeaders)
	require.Equal(t, connect.CodeUnavailable, connect.CodeOf(cleared.err))
	require.Empty(t, cleared.cursor, "a cleared lease must never fall through to production storage")
}
