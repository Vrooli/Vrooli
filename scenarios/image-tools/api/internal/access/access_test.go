package access

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	testdb "github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
)

func accessDB(t *testing.T) *sql.DB {
	t.Helper()
	db := testdb.NewSQLite(t)
	if _, err := db.ExecContext(t.Context(), Schema()); err != nil {
		t.Fatal(err)
	}
	return db
}

func principal(ctx context.Context, name string, scopes ...string) context.Context {
	return identity.WithPrincipal(ctx, identity.Principal{Subject: name, Verified: true, Kind: identity.ActorHuman, Source: identity.SourceScenarioAuthenticator, Issuer: "fixture", Scopes: scopes})
}

func downstream(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	actor := Caller(ctx)
	body := map[string]any{"owner": Owner(ctx), "guest": Guest(ctx), "kind": actor.Kind, "app": actor.App}
	_ = json.NewEncoder(w).Encode(body)
}

func request(t *testing.T, ctx context.Context, handler http.Handler, method, path, body string, status int, headers ...string) map[string]any {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for i := 0; i < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	handler.ServeHTTP(rec, req)
	if rec.Code != status {
		t.Fatalf("%s %s got %d, want %d: %s", method, path, rec.Code, status, rec.Body.String())
	}
	if status != 200 {
		var failure struct{ Code, Message string }
		if err := json.Unmarshal(rec.Body.Bytes(), &failure); err != nil || failure.Code == "" || failure.Message == "" {
			t.Fatalf("invalid error response: %s", rec.Body.String())
		}
		return nil
	}
	var result map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("invalid response: %v", err)
	}
	return result
}

func TestHomeAlwaysOneOwnerButKeepsAgentAndAppAttribution(t *testing.T) {
	if mode, err := Mode(""); mode != Home || err != nil {
		t.Fatal(mode, err)
	}
	if mode, err := Mode("shared_typo"); err == nil || mode == Home {
		t.Fatal("unknown mode silently opened home")
	}
	h := New(accessDB(t), Home).Handler(http.HandlerFunc(downstream))
	for _, ctx := range []context.Context{t.Context(), principal(t.Context(), "phone", Read)} {
		got := request(t, ctx, h, "GET", "/api/v1/library/libraries", "", 200)
		if got["owner"] != LocalOwner || got["kind"] != "owner" {
			t.Fatalf("home owner: %#v", got)
		}
	}
	agent := provenance.NewContext(t.Context(), provenance.Provenance{Actor: provenance.ActorAgent})
	if got := request(t, agent, h, "POST", "/api/v1/ops/adjust", "", 200); got["kind"] != "agent" {
		t.Fatal(got)
	}
	app := request(t, t.Context(), h, "POST", "/api/v1/ops/adjust", "", 200, "X-Image-Tools-App", "brand-manager")
	if app["owner"] != LocalOwner || app["kind"] != "app" || app["app"] != "brand-manager" {
		t.Fatal(app)
	}
	request(t, agent, h, "POST", accessPath+"/guest", lock, 403)
	request(t, t.Context(), h, "POST", accessPath+"/guest", lock, 403, "X-Image-Tools-App", "brand-manager")
	request(t, t.Context(), h, "GET", "/api/v1/blobs/input/a", "", 403, "Sec-Fetch-Site", "cross-site")
}

func TestSharedModesRequireVerifiedPrincipalAndCapability(t *testing.T) {
	for _, value := range []string{MultiUser, Remote} {
		mode, err := Mode(value)
		if err != nil {
			t.Fatal(err)
		}
		h := New(accessDB(t), mode).Handler(http.HandlerFunc(downstream))
		request(t, t.Context(), h, "GET", "/health", "", 200)
		for _, p := range []string{"/api/v1/library/libraries", "/api/v1/blobs/out/a", "/api/v1/safety/quarantine/a", "/vrooli.image_tools.v1.jobs.JobsService/ListJobs", accessPath} {
			request(t, t.Context(), h, "GET", p, "", 401, "X-Image-Tools-App", "brand-manager", "X-Forwarded-Host", "owner.example", "X-Vrooli-Owner", "owner")
		}
		fake := identity.WithPrincipal(t.Context(), identity.Principal{Verified: true, Kind: identity.ActorHuman, Subject: "synthetic", Source: identity.SourceUIFailOpen, Issuer: "fixture", Scopes: []string{"*"}})
		request(t, fake, h, "GET", accessPath, "", 401)
		first := principal(t.Context(), "first", Read)
		second := principal(t.Context(), "second", "*")
		rpc := "/vrooli.image_tools.v1.jobs.JobsService/"
		a := request(t, first, h, "POST", rpc+"ListJobs", "", 200)
		b := request(t, second, h, "POST", rpc+"ListJobs", "", 200)
		if a["owner"] == b["owner"] || a["owner"] == LocalOwner || b["owner"] == LocalOwner {
			t.Fatal(a, b)
		}
		request(t, first, h, "POST", rpc+"CancelJob", "", 403)
		request(t, second, h, "POST", rpc+"CancelJob", "", 200)
		request(t, first, h, "POST", accessPath+"/guest", lock, 403)
		request(t, principal(t.Context(), "stranger"), h, "GET", "/api/v1/blobs/out/a", "", 403)
	}
}

type token struct{ identity.Principal }

func (v token) Verify(context.Context, string) (identity.Principal, error) { return v.Principal, nil }

func TestSharedServiceRequiresRoleAndIsolatedWork(t *testing.T) {
	g := New(accessDB(t), MultiUser)
	h := g.Handler(http.HandlerFunc(downstream))
	p := identity.Principal{Kind: identity.ActorService, Verified: true, Subject: AppRole.Principal("source"), Audience: AppRole.Audience, Scopes: []string{AppRole.Scope}}
	g.verifier = token{p}
	headers := []string{"Authorization", "Bearer fixture", "X-Image-Tools-App", "wrong"}
	got := request(t, t.Context(), h, "POST", "/api/v1/ai/create", "", 200, headers...)
	if got["kind"] != "app" || got["app"] != "source" || got["owner"] == LocalOwner {
		t.Fatal(got)
	}
	request(t, t.Context(), h, "GET", "/api/v1/library/libraries", "", 403, headers...)
	request(t, t.Context(), h, "POST", accessPath+"/guest", lock, 403, headers...)
	for _, route := range []string{
		"/vrooli.image_tools.v1.models.ModelsService/ExplainResolution",
		"/vrooli.image_tools.v1.jobs.JobsService/WaitJob",
		"/vrooli.image_tools.v1.ai.AIService/SubmitStoredAI",
		"/vrooli.image_tools.v1.preparation.PreparationService/GetPhotograph",
		"/vrooli.image_tools.v1.catalog.ToolService/RunTool",
		"/vrooli.image_tools.v1.catalog.ToolService/GetToolRun",
		"/vrooli.image_tools.v1.analysis.AnalysisService/ListAnalysisOperations",
		"/vrooli.image_tools.v1.ops.OpsService/ListOperations",
		"/vrooli.image_tools.v1.diff.DiffService/ListDiffModes",
		"/api/v1/tools",
	} {
		request(t, t.Context(), h, "POST", route, "", 200, headers...)
	}
	for _, route := range []string{
		"/vrooli.image_tools.v1.models.ModelsService/ImportModel",
		"/vrooli.image_tools.v1.jobs.JobsService/ListJobRatings",
		"/vrooli.image_tools.v1.safety.SafetyService/ListQuarantinedOutputs",
		"/vrooli.image_tools.v1.future.Service/GetPrivate",
		"/api/v1/safety/settings",
	} {
		request(t, t.Context(), h, "POST", route, "", 403, headers...)
	}
	p.Scopes = []string{"*"}
	g.verifier = token{p}
	request(t, t.Context(), h, "POST", "/api/v1/ai/create", "", 401, headers...)
}

const lock = `{"guest":true,"code":"102938"}`
const unlock = `{"guest":false,"code":"102938"}`
const wrong = `{"guest":false,"code":"999999"}`

func TestGuestViewSurvivesRefreshAndCannotBeResetOrBypassed(t *testing.T) {
	db := accessDB(t)
	h := New(db, Home).Handler(http.HandlerFunc(downstream))
	ctx := t.Context()
	for _, body := range []string{`{"guest":true,"code":"11111"}`, `{"guest":true,"code":"123a56"}`, `{"code":"102938"}`, lock + "{}"} {
		request(t, ctx, h, "POST", accessPath+"/guest", body, 400)
	}
	if got := request(t, ctx, h, "POST", accessPath+"/guest", lock, 200); got["guest"] != true || got["mode"] != Home {
		t.Fatal(got)
	}
	h = New(db, Home).Handler(http.HandlerFunc(downstream))
	if got := request(t, ctx, h, "GET", accessPath, "", 200); got["guest"] != true {
		t.Fatal(got)
	}
	request(t, ctx, h, "POST", accessPath+"/guest", lock, 409)
	request(t, ctx, h, "POST", accessPath+"/guest", wrong, 403)
	request(t, ctx, h, "POST", "/api/v1/library/libraries", "", 403)
	for _, path := range []string{"/api/v1/blobs/out/a", "/api/v1/steps", "/api/v1/safety/quarantine/a", "/api/v1/safety/settings", "/vrooli.image_tools.v1.jobs.JobsService/ListJobs"} {
		request(t, ctx, h, "GET", path, "", 403)
	}
	if got := request(t, ctx, h, "GET", "/api/v1/library/libraries", "", 200); got["guest"] != true {
		t.Fatal(got)
	}
	if got := request(t, ctx, h, "POST", accessPath+"/guest", unlock, 200); got["guest"] != false {
		t.Fatal(got)
	}
	request(t, ctx, h, "GET", "/api/v1/safety/settings", "", 200)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	request(t, ctx, h, "GET", "/api/v1/blobs/out/a", "", 503)
	request(t, ctx, h, "POST", accessPath+"/guest", lock, 503)
}

func TestGuestThrottleIsPersistentAndPerOwner(t *testing.T) {
	db := accessDB(t)
	first, second := principal(t.Context(), "a", "*"), principal(t.Context(), "b", "*")
	h := New(db, Remote).Handler(http.HandlerFunc(downstream))
	request(t, first, h, "POST", accessPath+"/guest", lock, 200)
	for range 5 {
		request(t, first, h, "POST", accessPath+"/guest", wrong, 403)
	}
	h = New(db, Remote).Handler(http.HandlerFunc(downstream))
	request(t, first, h, "POST", accessPath+"/guest", unlock, 429)
	request(t, second, h, "GET", "/api/v1/blobs/out/a", "", 200)
	request(t, first, h, "GET", "/api/v1/blobs/out/a", "", 403)
}
