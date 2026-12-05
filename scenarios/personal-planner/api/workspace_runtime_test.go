package main

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"log"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/browsersession"
	"github.com/vrooli/api-core/cloudflareaccess"
	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/api-core/storage"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/dev-routing/v1/routing"
	routingconnect "github.com/vrooli/vrooli/packages/proto/gen/go/dev-routing/v1/routing/routing_v1connect"
	calv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar"
	calconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar/calendar_v1connect"
	workv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work"
	workconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work/work_v1connect"

	accessH "personal-planner/handlers/access"
	"personal-planner/internal/workspaceaccess"
)

const testAudience = "scenario-authenticator:personal-planner"

// [REQ:PLAN-P0-001]
func TestPrivateWorkspaceReusesExistingUpstreamAccess(t *testing.T) {
	key, keysURL := workspaceSigningFixture(t)
	const issuer = "https://fixture-team.cloudflareaccess.com"
	const audience = "fixture-planner-access"
	const subject = "fixture-access-owner"
	const browserHost = "personal-planner.example.test"
	verifier, err := cloudflareaccess.NewVerifier(cloudflareaccess.Config{TeamDomain: issuer, Audience: audience, JWKSURL: keysURL})
	require.NoError(t, err)
	config := authn.Config{Providers: []authn.Provider{verifier}}
	server, stop := openWorkspaceRuntime(t, t.TempDir(), config)
	t.Cleanup(stop)
	assertion := workspaceSignedClaims(t, key, map[string]any{
		"iss": issuer, "sub": subject, "aud": []string{audience}, "type": "app", "email": "fixture@example.test",
		"exp": time.Now().Add(time.Hour).Unix(),
	})
	post := func(path, body, host, origin string) (int, string) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+path, strings.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Connect-Protocol-Version", "1")
		req.Header.Set("Cf-Access-Jwt-Assertion", assertion)
		req.Header.Set("X-Forwarded-Host", host)
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		response, err := server.Client().Do(req)
		require.NoError(t, err)
		defer response.Body.Close()
		require.Empty(t, response.Cookies())
		data, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		return response.StatusCode, string(data)
	}
	status, body := post(accessH.StatusPath, `{}`, browserHost, "https://"+browserHost)
	require.Equal(t, http.StatusOK, status, body)
	partition := workspaceaccess.PartitionKey("cloudflare_access", issuer, subject)
	require.JSONEq(t, `{"session":{"workspace":"`+partition+`","email":"fixture@example.test","canSignOut":false}}`, body)
	status, body = post(workconnect.WorkServiceCreateWorkItemProcedure, `{"title":"Existing Access workspace"}`, browserHost, "https://"+browserHost)
	require.Equal(t, http.StatusOK, status, body)
	require.Contains(t, body, "Existing Access workspace")
	status, body = post(accessH.StatusPath, `{}`, "portal.example.test", "")
	require.Equal(t, http.StatusOK, status)
	require.JSONEq(t, `{"session":null}`, body)
	status, body = post(workconnect.WorkServiceListWorkItemsProcedure, `{}`, "portal.example.test", "")
	require.Equal(t, http.StatusUnauthorized, status, body)
}

// [REQ:PLAN-P0-001]
func TestPrivateWorkspaceUsesKernelVerifiedLocalBrowser(t *testing.T) {
	if !localhttp.Supported {
		t.Skip("private owner socket is unsupported on this platform")
	}
	root := t.TempDir()
	key, config := workspaceJWTConfiguration(t)
	paths, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileDesktop})
	require.NoError(t, err)
	resolved, err := paths.Resolve(storage.Options{ScenarioID: workspaceaccess.Resource, RootOverride: root})
	require.NoError(t, err)
	handler, cleanup, err := plannerRuntime(t.Context(), filepath.Join(root, "workspaces"), resolved, log.New(io.Discard, "", 0),
		accessH.Module(workspaceaccess.OwnerKey))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, cleanup()) })
	handler = workspaceaccess.LocalWorkspace(config.OwnerBindings, handler)
	public := httptest.NewServer(authn.Middleware(config)(handler))
	t.Cleanup(public.Close)

	namespace := "personal-planner-fixture-" + uuid.NewString()
	listener, err := localhttp.Listen(namespace)
	require.NoError(t, err)
	private := &http.Server{Handler: handler, ReadHeaderTimeout: 2 * time.Second}
	stopped := make(chan error, 1)
	go func() { stopped <- localhttp.Serve(private, listener) }()
	t.Cleanup(func() {
		require.NoError(t, private.Close())
		_ = listener.Close()
		require.ErrorIs(t, <-stopped, http.ErrServerClosed)
		if socketPath := listener.Addr().String(); filepath.IsAbs(socketPath) {
			_ = os.Remove(socketPath + ".lock")
		}
	})
	localBrowser := &http.Client{Transport: localhttp.NewScenarioBrowserTransport(namespace), Timeout: 3 * time.Second}
	t.Cleanup(localBrowser.CloseIdleConnections)
	checkStatus := func(client *http.Client, base, expected string) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, base+accessH.StatusPath, nil)
		require.NoError(t, err)
		req.Header.Set("X-Vrooli-Local-HTTP-Role", "personal-browser")
		if base == localhttp.BaseURL {
			req.Header.Set("Origin", "http://isolated-tests.localhost:29300")
		}
		resp, err := client.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, resp.StatusCode)
		require.JSONEq(t, expected, string(body))
		require.Empty(t, resp.Cookies())
	}
	wantOwner := workspaceaccess.PartitionKey("personal_local", "", workspaceaccess.LocalOwnerSubject)
	checkStatus(localBrowser, localhttp.BaseURL, `{"session":{"workspace":"`+wantOwner+`","canSignOut":false}}`)
	checkStatus(public.Client(), public.URL, `{"session":null}`)
	localWork := workconnect.NewWorkServiceClient(localBrowser, localhttp.BaseURL)
	created, err := localWork.CreateWorkItem(t.Context(), connect.NewRequest(&workv1.CreateWorkItemRequest{Title: "OS owner's local planning item"}))
	require.NoError(t, err)
	publicWork := workconnect.NewWorkServiceClient(public.Client(), public.URL)
	_, err = publicWork.GetWorkItem(t.Context(), connect.NewRequest(&workv1.GetWorkItemRequest{Id: created.Msg.GetWorkItem().GetId()}))
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err), "%v", err)
	native := workspaceJWT(t, key, "native-fixture", testAudience, time.Now().Add(time.Hour))
	other, err := publicWork.ListWorkItems(t.Context(), workspaceRequest(&workv1.ListWorkItemsRequest{}, native))
	require.NoError(t, err)
	require.Empty(t, other.Msg.GetWorkItems())
}

// [REQ:PLAN-P0-001]
func TestPrivateWorkspaceProductionRoutesAcrossRestart(t *testing.T) {
	root := t.TempDir()
	key, config := workspaceJWTConfiguration(t)
	alice := workspaceJWT(t, key, "synthetic-alice", testAudience, time.Now().Add(time.Hour))
	bob := workspaceJWT(t, key, "synthetic-bob", testAudience, time.Now().Add(time.Hour))
	legacy := filepath.Join(root, "personal-planner.db")
	require.NoError(t, os.WriteFile(legacy, []byte("quarantined legacy bytes"), 0600))

	first, stop := openWorkspaceRuntime(t, root, config)
	t.Cleanup(stop)
	work := workconnect.NewWorkServiceClient(first.Client(), first.URL)
	calendar := calconnect.NewCalendarServiceClient(first.Client(), first.URL)
	ctx := t.Context()

	_, err := work.ListWorkItems(ctx, workspaceRequest(&workv1.ListWorkItemsRequest{}, ""))
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err), "%v", err)
	for _, invalid := range []string{
		"invalid-token",
		workspaceJWT(t, key, "synthetic-alice", "scenario-authenticator:other-app", time.Now().Add(time.Hour)),
		workspaceJWT(t, key, "synthetic-alice", testAudience, time.Now().Add(-time.Hour)),
	} {
		_, err := work.ListWorkItems(ctx, workspaceRequest(&workv1.ListWorkItemsRequest{}, invalid))
		require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err), "%v", err)
	}
	crossSite := workspaceRequest(&workv1.CreateWorkItemRequest{Title: "cross-site write"}, alice)
	crossSite.Header().Set("Sec-Fetch-Site", "cross-site")
	_, err = work.CreateWorkItem(ctx, crossSite)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err), "%v", err)

	const commandKey = "shared-work-command"
	createAlice := &workv1.CreateWorkItemRequest{Title: "Alice private report", RemainingMinutes: 35, IdempotencyKey: commandKey}
	id := assertConcurrentWorkRetry(t, work, alice, createAlice)
	require.NotEmpty(t, id)
	_, err = work.GetWorkItem(ctx, workspaceRequest(&workv1.GetWorkItemRequest{Id: id}, bob))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err), "%v", err)
	bobCreated, err := work.CreateWorkItem(ctx, workspaceRequest(&workv1.CreateWorkItemRequest{Title: "Bob private errand", RemainingMinutes: 15, IdempotencyKey: commandKey}, bob))
	require.NoError(t, err)
	require.NotEqual(t, id, bobCreated.Msg.GetWorkItem().GetId())

	pin := workspaceRequest(&workv1.CreateWorkItemRequest{Title: "stale Alice tab"}, bob)
	pin.Header().Set(workspaceaccess.WorkspaceHeader, workspaceaccess.PartitionKey("scenario_authenticator", "scenario-authenticator", "synthetic-alice"))
	_, err = work.CreateWorkItem(ctx, pin)
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err), "%v", err)

	calendarRequest := &calv1.CreateEventRequest{IdempotencyKey: "shared/client-key", Event: &calv1.CalendarEvent{
		Title: "Alice private meeting", Availability: "busy", AllDay: true, Timezone: "America/New_York",
		StartDate: "2026-12-02", EndDateExclusive: "2026-12-03",
	}}
	aEvent, err := calendar.CreateEvent(ctx, workspaceRequest(calendarRequest, alice))
	require.NoError(t, err)
	aEventRetry, err := calendar.CreateEvent(ctx, workspaceRequest(calendarRequest, alice))
	require.NoError(t, err)
	require.Equal(t, aEvent.Msg.GetEvent().GetId(), aEventRetry.Msg.GetEvent().GetId())
	_, err = calendar.GetEvent(ctx, workspaceRequest(&calv1.GetEventRequest{EventId: aEvent.Msg.GetEvent().GetId()}, bob))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err), "%v", err)
	calendarRequest.Event.Title = "Bob private appointment"
	bEvent, err := calendar.CreateEvent(ctx, workspaceRequest(calendarRequest, bob))
	require.NoError(t, err)
	require.NotEqual(t, aEvent.Msg.GetEvent().GetId(), bEvent.Msg.GetEvent().GetId())
	edit := &calv1.CalendarEvent{
		Id: aEvent.Msg.GetEvent().GetId(), Title: "Alice revised meeting", Availability: "busy", AllDay: true,
		Timezone: "America/New_York", StartDate: "2026-12-02", EndDateExclusive: "2026-12-03",
	}
	updated, err := calendar.UpdateEvent(ctx, workspaceRequest(&calv1.UpdateEventRequest{ExpectedRevision: 1, Event: edit}, alice))
	require.NoError(t, err)
	require.EqualValues(t, 2, updated.Msg.GetEvent().GetRevision())
	_, err = calendar.UpdateEvent(ctx, workspaceRequest(&calv1.UpdateEventRequest{ExpectedRevision: 1, Event: edit}, alice))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err), "%v", err)

	assertWorkAndToday(t, first, work, alice, "Alice private report")
	assertWorkAndToday(t, first, work, bob, "Bob private errand")
	stop()
	second, stopAfterReopen := openWorkspaceRuntime(t, root, config)
	t.Cleanup(stopAfterReopen)
	work = workconnect.NewWorkServiceClient(second.Client(), second.URL)
	replay, err := work.CreateWorkItem(ctx, workspaceRequest(createAlice, alice))
	require.NoError(t, err)
	require.Equal(t, id, replay.Msg.GetWorkItem().GetId())
	assertWorkAndToday(t, second, work, alice, "Alice private report")
	assertWorkAndToday(t, second, work, bob, "Bob private errand")
	calendar = calconnect.NewCalendarServiceClient(second.Client(), second.URL)
	status := &calv1.GetEventCommandStatusRequest{IdempotencyKey: calendarRequest.IdempotencyKey}
	_, err = calendar.GetEventCommandStatus(ctx, workspaceRequest(status, ""))
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err), "%v", err)
	aStatus, err := calendar.GetEventCommandStatus(ctx, workspaceRequest(status, alice))
	require.NoError(t, err)
	require.Equal(t, aEvent.Msg.GetEvent().GetId(), aStatus.Msg.GetEvent().GetId())
	require.EqualValues(t, 2, aStatus.Msg.GetEvent().GetRevision())
	bStatus, err := calendar.GetEventCommandStatus(ctx, workspaceRequest(status, bob))
	require.NoError(t, err)
	require.Equal(t, bEvent.Msg.GetEvent().GetId(), bStatus.Msg.GetEvent().GetId())
	require.EqualValues(t, 1, bStatus.Msg.GetEvent().GetRevision())
	if cli := os.Getenv("PLANNER_PRIVATE_TEST_CLI"); cli != "" {
		assertWorkspaceCLI(t, second.URL, cli, alice, bob, id, status.IdempotencyKey)
	}
	t.Log("After restart, both signed owners recovered their own Calendar event and current revision using the same slash-bearing key. Anonymous recovery was denied.")
	legacyBytes, err := os.ReadFile(legacy)
	require.NoError(t, err)
	require.Equal(t, "quarantined legacy bytes", string(legacyBytes))
}

func assertConcurrentWorkRetry(t *testing.T, work workconnect.WorkServiceClient, token string, input *workv1.CreateWorkItemRequest) string {
	t.Helper()
	const retries = 6
	results := make([]struct {
		response *connect.Response[workv1.CreateWorkItemResponse]
		err      error
	}, retries)
	var running sync.WaitGroup
	for i := range retries {
		running.Go(func() {
			results[i].response, results[i].err = work.CreateWorkItem(t.Context(), workspaceRequest(input, token))
		})
	}
	running.Wait()
	for _, item := range results {
		require.NoError(t, item.err)
	}
	id := results[0].response.Msg.GetWorkItem().GetId()
	for _, item := range results[1:] {
		require.Equal(t, id, item.response.Msg.GetWorkItem().GetId())
	}
	return id
}

func TestPrivateWorkspacePinnedLeaseNeverFallsThrough(t *testing.T) {
	t.Setenv(apihttp.TestModeForceEnableEnv, "1")
	root := t.TempDir()
	key, config := workspaceJWTConfiguration(t)
	alice := workspaceJWT(t, key, "synthetic-alice", testAudience, time.Now().Add(time.Hour))
	server, stop := openWorkspaceRuntime(t, root, config)
	t.Cleanup(stop)
	work := workconnect.NewWorkServiceClient(server.Client(), server.URL)
	routing := routingconnect.NewRoutingServiceClient(server.Client(), server.URL)
	dsn, err := storage.SQLiteDSNAt(filepath.Join(root, "fixture.db"), storage.SQLiteTuning{})
	require.NoError(t, err)
	const leaseID = "personal-planner-isolation-test-lease"
	install := &routingv1.InstallTestPoolRequest{Dsn: dsn, LeaseId: leaseID, EmptyConfig: true}
	forgedForwarded := connect.NewRequest(install)
	forgedForwarded.Header().Set("X-Forwarded-Host", "planner.example.test")
	_, err = routing.InstallTestPool(t.Context(), forgedForwarded)
	require.Error(t, err)
	_, err = routing.InstallTestPool(t.Context(), connect.NewRequest(install))
	require.NoError(t, err)

	req := workspaceRequest(&workv1.CreateWorkItemRequest{Title: "only in synthetic lease"}, "")
	req.Header().Set(apihttp.TestModeHeader, "1")
	req.Header().Set(workspaceaccess.TestLeaseHeader, leaseID)
	_, err = work.CreateWorkItem(t.Context(), req)
	require.NoError(t, err)
	invalid := workspaceRequest(&workv1.ListWorkItemsRequest{}, alice)
	invalid.Header().Set(apihttp.TestModeHeader, "1")
	invalid.Header().Set(workspaceaccess.TestLeaseHeader, leaseID)
	_, err = work.ListWorkItems(t.Context(), invalid)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err), "%v", err)
	privateItems, err := work.ListWorkItems(t.Context(), workspaceRequest(&workv1.ListWorkItemsRequest{}, alice))
	require.NoError(t, err)
	require.Empty(t, privateItems.Msg.GetWorkItems())

	_, err = routing.ClearTestPool(t.Context(), connect.NewRequest(&routingv1.ClearTestPoolRequest{LeaseId: leaseID}))
	require.NoError(t, err)
	_, err = work.CreateWorkItem(t.Context(), req)
	require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err), "%v", err)
}

func assertWorkAndToday(t *testing.T, server *httptest.Server, work workconnect.WorkServiceClient, token, title string) {
	t.Helper()
	listed, err := work.ListWorkItems(t.Context(), workspaceRequest(&workv1.ListWorkItemsRequest{}, token))
	require.NoError(t, err)
	require.Len(t, listed.Msg.GetWorkItems(), 1)
	require.Equal(t, title, listed.Msg.GetWorkItems()[0].GetTitle())
	today, err := work.GetTodayPlan(t.Context(), workspaceRequest(&workv1.GetTodayPlanRequest{}, token))
	require.NoError(t, err)
	require.Len(t, today.Msg.GetEntries(), 1)
	require.Equal(t, title, today.Msg.GetEntries()[0].GetTitle())

	browser, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+workconnect.WorkServiceListWorkItemsProcedure, strings.NewReader(`{}`))
	require.NoError(t, err)
	browser.Header.Set("Content-Type", "application/json")
	browser.Header.Set("Connect-Protocol-Version", "1")
	browser.Header.Set("Origin", server.URL)
	browser.AddCookie(&http.Cookie{Name: browsersession.ScopedAccessCookie(workspaceaccess.Resource), Value: token})
	response, err := server.Client().Do(browser)
	require.NoError(t, err)
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, response.StatusCode, "%s", body)
	require.Contains(t, string(body), title)
	require.Equal(t, "private, no-store", response.Header.Get("Cache-Control"))
}

func assertWorkspaceCLI(t *testing.T, apiURL, cli, alice, bob, aliceID, calendarKey string) {
	t.Helper()
	invoke := func(token string, args ...string) (string, error) {
		cmd := exec.CommandContext(t.Context(), cli, append([]string{"--api-base", apiURL}, args...)...)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "PERSONAL_PLANNER_CONFIG_DIR=" + t.TempDir(), "PERSONAL_PLANNER_API_TOKEN=" + token}
		body, err := cmd.CombinedOutput()
		return string(body), err
	}
	body, err := invoke(alice, "work", "list")
	require.NoError(t, err, "%s", body)
	require.Contains(t, body, "Alice private report")
	require.NotContains(t, body, "Bob private errand")
	body, err = invoke(bob, "work", "list")
	require.NoError(t, err, "%s", body)
	require.Contains(t, body, "Bob private errand")
	require.NotContains(t, body, "Alice private report")
	body, err = invoke(bob, "work", "get", aliceID)
	require.Error(t, err)
	require.NotContains(t, body, "Alice private report")
	body, err = invoke("", "work", "list")
	require.Error(t, err, "%s", body)
	body, err = invoke(alice, "calendar", "event-status", "--idempotency-key", calendarKey)
	require.NoError(t, err, "%s", body)
	require.Contains(t, body, "Alice revised meeting (revision 2)")
	require.NotContains(t, body, "Bob private appointment")
	body, err = invoke(bob, "calendar", "event-status", "--idempotency-key", calendarKey)
	require.NoError(t, err, "%s", body)
	require.Contains(t, body, "Bob private appointment (revision 1)")
	require.NotContains(t, body, "Alice revised meeting")
	body, err = invoke("", "calendar", "event-status", "--idempotency-key", calendarKey)
	require.Error(t, err, "%s", body)
	t.Log("Compiled CLI confirmed both signed readbacks and refused the anonymous recovery.")
}

func openWorkspaceRuntime(t *testing.T, root string, config authn.Config) (*httptest.Server, func()) {
	t.Helper()
	resolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileDesktop})
	require.NoError(t, err)
	paths, err := resolver.Resolve(storage.Options{ScenarioID: workspaceaccess.Resource, RootOverride: root})
	require.NoError(t, err)
	handler, cleanup, err := plannerRuntime(t.Context(), filepath.Join(root, "workspaces"), paths, log.New(io.Discard, "", 0),
		accessH.Module(workspaceaccess.OwnerKey))
	require.NoError(t, err)
	server := httptest.NewServer(authn.Middleware(config)(handler))
	return server, func() {
		server.Close()
		require.NoError(t, cleanup())
	}
}

func workspaceRequest[T any](message *T, token string) *connect.Request[T] {
	request := connect.NewRequest(message)
	if token != "" {
		request.Header().Set("Authorization", "Bearer "+token)
	}
	return request
}

func workspaceJWTConfiguration(t *testing.T) (*rsa.PrivateKey, authn.Config) {
	t.Helper()
	key, keysURL := workspaceSigningFixture(t)
	config, err := plannerAuthentication(func(k string) string {
		if k == "VROOLI_AUTH_SCENARIO_JWKS_URL" {
			return keysURL
		}
		return ""
	})
	require.NoError(t, err)
	return key, config
}

func workspaceSigningFixture(t *testing.T) (*rsa.PrivateKey, string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	encode := base64.RawURLEncoding.EncodeToString
	issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kty": "RSA", "kid": "fixture", "alg": "RS256", "use": "sig",
			"n": encode(key.N.Bytes()), "e": encode(big.NewInt(int64(key.E)).Bytes()),
		}}})
	}))
	t.Cleanup(issuer.Close)
	return key, issuer.URL
}

func workspaceJWT(t *testing.T, key *rsa.PrivateKey, subject, audience string, expires time.Time) string {
	t.Helper()
	return workspaceSignedClaims(t, key, map[string]any{
		"sub": subject, "iss": "scenario-authenticator", "aud": audience, "exp": expires.Unix(), "actor_kind": "human",
	})
}

func workspaceSignedClaims(t *testing.T, key *rsa.PrivateKey, fields map[string]any) string {
	t.Helper()
	claims, err := json.Marshal(fields)
	require.NoError(t, err)
	encode := base64.RawURLEncoding.EncodeToString
	unsigned := encode([]byte(`{"alg":"RS256","kid":"fixture","typ":"JWT"}`)) + "." + encode(claims)
	digest := sha256.Sum256([]byte(unsigned))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	require.NoError(t, err)
	return unsigned + "." + encode(signature)
}
