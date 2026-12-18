package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"seo-optimizer-api/internal/duework"
)

func TestDueWorkReadRouteProjectsOwnerSnapshot(t *testing.T) {
	previous := dueWorkStore
	dueWorkStore = duework.NewStore(t.TempDir())
	t.Cleanup(func() { dueWorkStore = previous })
	request := httptest.NewRequest("GET", "/api/v1/due-work", nil)
	response := httptest.NewRecorder()
	service := dueWorkPrincipal("seo-optimizer:read")
	route := dueWorkReadRoute(authn.Config{Providers: []authn.Provider{dueWorkTestProvider{principal: service}}})
	request.Header.Set("Authorization", "Bearer valid")
	route.ServeHTTP(response, request)
	if response.Code != 200 {
		t.Fatalf("GET due-work status = %d, body %s", response.Code, response.Body.String())
	}
	var snapshot duework.Snapshot
	if err := json.Unmarshal(response.Body.Bytes(), &snapshot); err != nil {
		t.Fatal(err)
	}
	if snapshot.Contract != duework.Contract || snapshot.SourceID != "seo-optimizer" || snapshot.Freshness != "stale" || len(snapshot.Items) != 1 {
		t.Fatalf("unexpected read-only projection: %#v", snapshot)
	}
	if _, err := time.Parse(time.RFC3339, snapshot.ObservedAt); err != nil {
		t.Fatalf("observed_at must be UTC RFC3339: %v", err)
	}
}

func TestDueWorkReadRouteRequiresVerifiedServiceAndCapability(t *testing.T) {
	previous := dueWorkStore
	dueWorkStore = duework.NewStore(t.TempDir())
	t.Cleanup(func() { dueWorkStore = previous })

	service := dueWorkPrincipal("seo-optimizer:read")
	otherCapability := dueWorkPrincipal("seo-optimizer:write")
	wrongSource := service
	wrongSource.Source = identity.SourceCloudflareAccess
	wrongActor := service
	wrongActor.Kind = identity.ActorHuman
	cases := []struct {
		name       string
		config     authn.Config
		authorize  string
		wantStatus int
	}{
		{name: "authentication unconfigured", config: authn.Config{}, wantStatus: http.StatusUnauthorized},
		{name: "anonymous", config: authn.Config{Providers: []authn.Provider{dueWorkTestProvider{principal: service}}}, wantStatus: http.StatusUnauthorized},
		{name: "invalid credential", config: authn.Config{Providers: []authn.Provider{dueWorkTestProvider{principal: service}}}, authorize: "Bearer invalid", wantStatus: http.StatusUnauthorized},
		{name: "insufficient scope", config: authn.Config{Providers: []authn.Provider{dueWorkTestProvider{principal: otherCapability}}}, authorize: "Bearer valid", wantStatus: http.StatusForbidden},
		{name: "wrong source", config: authn.Config{Providers: []authn.Provider{dueWorkTestProvider{principal: wrongSource}}}, authorize: "Bearer valid", wantStatus: http.StatusForbidden},
		{name: "wrong actor", config: authn.Config{Providers: []authn.Provider{dueWorkTestProvider{principal: wrongActor}}}, authorize: "Bearer valid", wantStatus: http.StatusUnauthorized},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/api/v1/due-work", nil)
			if tc.authorize != "" {
				request.Header.Set("Authorization", tc.authorize)
			}
			response := httptest.NewRecorder()
			dueWorkReadRoute(tc.config).ServeHTTP(response, request)
			if response.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d; body=%s", response.Code, tc.wantStatus, response.Body.String())
			}
		})
	}
}

type dueWorkTestProvider struct {
	principal identity.Principal
}

func (dueWorkTestProvider) Source() identity.AuthSource { return identity.SourceScenarioAuthenticator }

func (p dueWorkTestProvider) VerifyRequest(_ context.Context, r *http.Request) (identity.Principal, error) {
	switch r.Header.Get("Authorization") {
	case "":
		return identity.Principal{}, identity.NewFailure(identity.FailureMissing, identity.SourceScenarioAuthenticator)
	case "Bearer valid":
		return p.principal, nil
	default:
		return identity.Principal{}, identity.NewFailure(identity.FailureInvalid, identity.SourceScenarioAuthenticator)
	}
}

func dueWorkPrincipal(scopes ...string) identity.Principal {
	return identity.Principal{
		Kind: identity.ActorService, Subject: "synthetic-portfolio-reader", Verified: true,
		Source: identity.SourceScenarioAuthenticator, Audience: "scenario-authenticator:seo-optimizer", Scopes: scopes,
	}
}

func TestDueWorkWriteRequiresWriteScopeAndExactItemOperation(t *testing.T) {
	previous := dueWorkStore
	dueWorkStore = duework.NewStore(t.TempDir())
	t.Cleanup(func() { dueWorkStore = previous })
	unauthorized := dueWorkPrincipal("seo-optimizer:read")
	ctx := identity.WithPrincipal(context.Background(), unauthorized)
	target := "seo-optimizer:due-work/item/seo-canonical-live"
	wrongObject := authn.WithRequestOperationAuthority(ctx, dueWorkItemOperationAuthority{
		capability: "seo-optimizer:write", operation: "seo.due_work.upsert", target: "seo-optimizer:due-work/item/other-item",
	})
	if _, err := authn.RequireOperation(wrongObject, "seo-optimizer:write", "seo.due_work.upsert", target); !errors.Is(err, authn.ErrOperation) {
		t.Fatalf("operation authority must reject a different item target, got %v", err)
	}
	capable := dueWorkPrincipal("seo-optimizer:write")
	valid := identity.WithPrincipal(context.Background(), capable)
	valid = authn.WithRequestOperationAuthority(valid, dueWorkItemOperationAuthority{
		capability: "seo-optimizer:write", operation: "seo.due_work.upsert", target: target,
	})
	if _, err := authn.RequireOperation(valid, "seo-optimizer:write", "seo.due_work.upsert", target); err != nil {
		t.Fatalf("exact service operation should be authorized: %v", err)
	}
}
