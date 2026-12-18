package instance

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"compute-manager/handlers/intent"
	"compute-manager/internal/instance"
	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance/instance_v1connect"
	iv "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/intent"
	irpc "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/intent/intent_v1connect"
)

type fixtureLifecycle struct{ lifecycleTestAuth }

func (p fixtureLifecycle) VerifyRequest(_ context.Context, r *http.Request) (identity.Principal, error) {
	if r.Header.Get("Authorization") != "Bearer lifecycle" {
		return identity.Principal{}, identity.NewFailure(identity.FailureInvalid, p.Source())
	}
	a, _ := identity.PrincipalFromContext(managedContext())
	a.Source = p.Source()
	return a, nil
}

func TestOwnerReadsThroughMountedRoutes(t *testing.T) {
	s, _, db, _ := managedFixture(t, false)
	const key = "dm-acquire:release-op-1"
	acquired, err := s.AcquireInstance(managedContext(), connect.NewRequest(&v1.AcquireInstanceRequest{IdempotencyKey: key, ProfileId: "web-console/staging", Region: "nbg1", LifetimeSeconds: 3600}))
	if err != nil {
		t.Fatal(err)
	}
	for _, owner := range []string{"alice", "bob"} {
		if err := s.repo.Save(context.Background(), instance.Record{ID: owner, Provider: "fake", ProviderInstanceID: owner, State: "running", Tenant: owner, CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec("INSERT INTO instance_intents(id,idempotency_key,requested_by,provider,created_at) VALUES(?,?,?,'fake','2026-01-01T00:00:00Z')", owner, owner+"-key", owner); err != nil {
			t.Fatal(err)
		}
	}
	module, err := NewModuleWithRuntimeProvidersAndLifecycleAuth(s.providers, time.Now, s.repo, s.provisioner, nil, nil, nil, nil, fixtureLifecycle{})
	if err != nil {
		t.Fatal(err)
	}
	intents, err := intent.NewModule(db)
	if err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	module.Mount(router)
	intents.Mount(router)
	// The server verifies personal sessions outside the individual modules.
	handler := authn.Middleware(authn.Config{})(router)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Vrooli-Local-Session") == "alice" {
			router.ServeHTTP(w, r.WithContext(directOwnerContext("alice")))
			return
		}
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	client := rpc.NewInstanceServiceClient(server.Client(), server.URL)
	ic := irpc.NewIntentServiceClient(server.Client(), server.URL)
	ctx := context.Background()
	list := connect.NewRequest(&v1.ListInstancesRequest{})
	if _, err := client.ListInstances(ctx, list); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("anonymous inventory: %v", err)
	}
	list.Header().Set("X-Vrooli-Local-Session", "alice")
	rows, err := client.ListInstances(ctx, list)
	if err != nil || len(rows.Msg.Instances) != 1 || rows.Msg.Instances[0].Id != "alice" {
		t.Fatalf("inventory %v %v", rows, err)
	}
	li := connect.NewRequest(&iv.ListIntentsRequest{Provider: "fake"})
	li.Header().Set("X-Vrooli-Local-Session", "alice")
	result, err := ic.ListIntents(ctx, li)
	if err != nil || len(result.Msg.Intents) != 1 || result.Msg.Intents[0].Id != "alice" {
		t.Fatalf("intents %v %v", result, err)
	}
	for _, id := range []string{"bob", "bob-key", key} {
		req := connect.NewRequest(&iv.GetIntentRequest{IdOrKey: id})
		req.Header().Set("X-Vrooli-Local-Session", "alice")
		if _, err := ic.GetIntent(ctx, req); connect.CodeOf(err) != connect.CodeNotFound {
			t.Fatalf("foreign intent %s: %v", id, err)
		}
	}
	for _, tc := range []struct {
		session, token, id string
		want, spend        connect.Code
	}{
		{"alice", "", "alice", 0, connect.CodeNotFound},
		{"alice", "", "bob", connect.CodeNotFound, connect.CodeNotFound},
		{"", "Bearer lifecycle", acquired.Msg.Instance.Id, 0, 0},
		{"", "Bearer lifecycle", "alice", connect.CodeNotFound, 0},
		{"", "Bearer other", "alice", connect.CodePermissionDenied, connect.CodePermissionDenied},
		{"", "", "alice", connect.CodePermissionDenied, connect.CodePermissionDenied},
	} {
		get := connect.NewRequest(&v1.GetInstanceRequest{Id: tc.id})
		receipt := connect.NewRequest(&v1.GetSpendReceiptRequest{IdempotencyKey: key})
		for _, h := range []http.Header{get.Header(), receipt.Header()} {
			if tc.session != "" {
				h.Set("X-Vrooli-Local-Session", tc.session)
			}
			if tc.token != "" {
				h.Set("Authorization", tc.token)
			}
		}
		_, err := client.GetInstance(ctx, get)
		if (err != nil || tc.want != 0) && connect.CodeOf(err) != tc.want {
			t.Errorf("%+v instance: %v", tc, err)
		}
		_, err = client.GetSpendReceipt(ctx, receipt)
		if (err != nil || tc.spend != 0) && connect.CodeOf(err) != tc.spend {
			t.Errorf("%+v receipt: %v", tc, err)
		}
	}
}

func TestNativeInstanceAccessSeparatesReadAndMutation(t *testing.T) {
	s, _, _, _ := managedFixture(t, false)
	if err := s.repo.Save(context.Background(), instance.Record{ID: "one", Provider: "fake", ProviderInstanceID: "one", State: "running", Tenant: "alice", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	native := func(scope ...string) context.Context {
		return identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorHuman, Verified: true, Source: identity.SourceScenarioAuthenticator, Subject: "alice", Realm: "shared", Scopes: scope})
	}
	read, write := native("compute-manager:read"), native("compute-manager:write")
	get := connect.NewRequest(&v1.GetInstanceRequest{Id: "one"})
	if detail, err := s.GetInstance(read, get); err != nil || detail.Msg.ReleaseReview != "" {
		t.Fatalf("read-only review %v %v", detail, err)
	}
	owner := native("compute-manager:read", "compute-manager:write")
	if detail, err := s.GetInstance(owner, get); err != nil || detail.Msg.ReleaseReview == "" {
		t.Fatalf("owner review %v %v", detail, err)
	}
	claim := instance.Release{Key: "expiry-one-receipt", Action: "expire", InstanceID: "one", Provider: "fake", ProviderInstanceID: "one", Owner: "alice", CreatedAt: time.Now()}
	if _, created, err := s.repo.BeginRelease(owner, claim, ""); err != nil || !created {
		t.Fatalf("begin %v %v", created, err)
	}
	if detail, err := s.GetInstance(owner, get); err != nil || detail.Msg.ReleaseReview != "" || detail.Msg.ReleaseReceipt.GetAction() != "expire" {
		t.Fatalf("expiry review %v %v", detail, err)
	}
	if detail, err := s.GetInstance(read, get); err != nil || detail.Msg.ReleaseReview != "" || detail.Msg.ReleaseReceipt.GetIdempotencyKey() != claim.Key {
		t.Fatalf("read-only receipt %v %v", detail, err)
	}
	if _, err := s.ListFleetRentals(read, connect.NewRequest(&v1.ListFleetRentalsRequest{})); err != nil {
		t.Fatal(err)
	}
	forbidden := func(err error) {
		t.Helper()
		if connect.CodeOf(err) != connect.CodePermissionDenied {
			t.Fatalf("want permission denied, got %v", err)
		}
	}
	_, err := s.ListFleetRentals(write, connect.NewRequest(&v1.ListFleetRentalsRequest{}))
	forbidden(err)
	_, err = s.ListInstances(write, connect.NewRequest(&v1.ListInstancesRequest{}))
	forbidden(err)
	_, err = s.RequestInstance(read, connect.NewRequest(&v1.RequestInstanceRequest{}))
	forbidden(err)
	_, err = s.AdoptInstance(read, connect.NewRequest(&v1.AdoptInstanceRequest{}))
	forbidden(err)
	_, err = s.DestroyInstance(read, connect.NewRequest(&v1.DestroyInstanceRequest{Id: "one", IdempotencyKey: "release-native-instance"}))
	forbidden(err)
	_, err = s.SnapshotInstance(read, connect.NewRequest(&v1.SnapshotInstanceRequest{Id: "one"}))
	forbidden(err)
	_, err = s.ResetInstance(read, connect.NewRequest(&v1.ResetInstanceRequest{Id: "one"}))
	forbidden(err)
	if item, err := s.findInstance(write, "one"); err != nil || item.GetId() != "one" {
		t.Fatalf("writer lookup: %v %v", item, err)
	}
}
