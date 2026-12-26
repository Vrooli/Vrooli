//nolint:gofumpt // golangci-lint's bundled formatter disagrees with the pinned formatter.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

// [REQ:SEC-JOB-001]
func TestJobAskListsPlacesAndYesCreatesOneGrantEach(t *testing.T) {
	manager := newPasswordManager(nil)
	ctx := context.Background()
	first := seedAskingItem(t, manager)
	second := seedAskingItem(t, manager)

	request, err := manager.createAccessRequest(ctx, "local", "agent-echo", createAccessRequestInput{
		Places: []accessRequestPlace{{ItemID: first.ID, Operation: "use"}, {ItemID: second.ID, Operation: "reveal"}},
		Reason: "one job, two places",
	})
	if err != nil {
		t.Fatalf("job ask: %v", err)
	}
	if len(request.Places) != 2 || request.GrantID != "" {
		t.Fatalf("job ask = %+v, want two places and no grant yet", request)
	}

	decided, err := manager.decideAccessRequest(ctx, "local", "owner-a", request.ID, request.RequestDigest, "approved", "ok")
	if err != nil {
		t.Fatalf("approve job: %v", err)
	}
	if len(decided.GrantIDs) != 2 || decided.GrantID != decided.GrantIDs[0] {
		t.Fatalf("approval created %v, want two grants with the first as primary", decided.GrantIDs)
	}
	// Each place gets exactly the grant it asked for, and nothing wider.
	useGrant, err := manager.getGrant(ctx, "local", decided.GrantIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	if !grantAllows(useGrant, "agent-echo", first.ID, "use", time.Now().UTC()) {
		t.Fatal("the first place was not granted its use")
	}
	if grantAllows(useGrant, "agent-echo", second.ID, "use", time.Now().UTC()) {
		t.Fatal("the first grant reached the second place")
	}
	revealGrant, err := manager.getGrant(ctx, "local", decided.GrantIDs[1])
	if err != nil {
		t.Fatal(err)
	}
	if !grantAllows(revealGrant, "agent-echo", second.ID, "reveal", time.Now().UTC()) {
		t.Fatal("the second place was not granted its reveal")
	}
	if grantAllows(revealGrant, "agent-echo", second.ID, "use", time.Now().UTC()) {
		t.Fatal("the second grant is wider than the ask")
	}
}

// [REQ:SEC-JOB-002]
func TestJobAskDigestBindsTheWholeList(t *testing.T) {
	manager := newPasswordManager(nil)
	ctx := context.Background()
	first := seedAskingItem(t, manager)
	second := seedAskingItem(t, manager)

	single, err := manager.createAccessRequest(ctx, "local", "agent-echo", createAccessRequestInput{ItemID: first.ID, Operation: "use"})
	if err != nil {
		t.Fatal(err)
	}
	pair, err := manager.createAccessRequest(ctx, "local", "agent-echo", createAccessRequestInput{
		Places: []accessRequestPlace{{ItemID: first.ID, Operation: "use"}, {ItemID: second.ID, Operation: "use"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if single.RequestDigest == pair.RequestDigest {
		t.Fatal("adding a place must change the digest, or an old yes would cover it")
	}
	// A decision bound to a different list is refused.
	if _, err := manager.decideAccessRequest(ctx, "local", "owner-a", pair.ID, single.RequestDigest, "approved", ""); !errors.Is(err, errItemConflict) {
		t.Fatalf("decision with a stale digest error = %v, want a conflict", err)
	}
}

// [REQ:SEC-JOB-001]
func TestJobAskBoundsAndUnknownPlaces(t *testing.T) {
	manager := newPasswordManager(nil)
	ctx := context.Background()
	item := seedAskingItem(t, manager)

	many := make([]accessRequestPlace, 0, maxAccessRequestPlaces+1)
	for i := 0; i <= maxAccessRequestPlaces; i++ {
		many = append(many, accessRequestPlace{ItemID: item.ID, Operation: "use"})
	}
	if _, err := manager.createAccessRequest(ctx, "local", "agent-echo", createAccessRequestInput{Places: many}); err == nil || !strings.Contains(err.Error(), "places") {
		t.Fatalf("too many places error = %v, want a named bound error", err)
	}

	if _, err := manager.createAccessRequest(ctx, "local", "agent-echo", createAccessRequestInput{
		Places: []accessRequestPlace{{ItemID: item.ID, Operation: "use"}, {ItemID: "missing", Operation: "use"}},
	}); !errors.Is(err, errAccessDenied) {
		t.Fatalf("unknown place error = %v, want access denied", err)
	}

	// Duplicates collapse so the digest is stable for the same real ask.
	deduped, err := manager.createAccessRequest(ctx, "local", "agent-echo", createAccessRequestInput{
		Places: []accessRequestPlace{{ItemID: item.ID, Operation: "use"}, {ItemID: item.ID, Operation: "use"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(deduped.Places) != 1 {
		t.Fatalf("duplicate places = %d, want one", len(deduped.Places))
	}
}

func TestJobAskStaysInsideANamedGrant(t *testing.T) {
	manager := newPasswordManager(nil)
	ctx := context.Background()
	first := seedAskingItem(t, manager)
	second := seedAskingItem(t, manager)

	grant, err := manager.createGrant(ctx, "local", "owner-a", createGrantInput{
		VaultID: "personal", ItemID: first.ID, PrincipalType: "agent", PrincipalID: "agent-echo",
		Members: []string{"agent-echo"}, Operations: []string{"use"}, ExpiresAt: time.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	// The grant covers the first place only, so a job naming both is refused.
	if _, err := manager.createAccessRequest(ctx, "local", "agent-echo", createAccessRequestInput{
		GrantID: grant.ID,
		Places:  []accessRequestPlace{{ItemID: first.ID, Operation: "use"}, {ItemID: second.ID, Operation: "use"}},
	}); !errors.Is(err, errAccessDenied) {
		t.Fatalf("job outside a named grant error = %v, want access denied", err)
	}
}

// [REQ:SEC-JOB-001]
func TestJobAskOverHTTP(t *testing.T) {
	router := newAPIServer(nil, NewLogger("test")).routes()
	local := map[string]string{"X-Workspace-ID": "local", "X-Actor-ID": "agent-echo"}

	// Seed one item through the API so a place can be named.
	create := vaultRequestWithHeaders(t, router, http.MethodPost, "/api/v1/vaults/personal/items", createItemInput{
		Type: "login", Name: "GitHub", Username: "alice", URI: "https://github.com/login",
		Who: "some_agents", Fields: map[string]string{"password": "s3cret"},
	}, map[string]string{"X-Workspace-ID": "local", "X-Actor-ID": "owner-a"})
	if create.Code != http.StatusCreated {
		t.Fatalf("seed item status = %d: %s", create.Code, create.Body.String())
	}
	var item VaultItem
	if err := json.Unmarshal(create.Body.Bytes(), &item); err != nil {
		t.Fatal(err)
	}

	ask := vaultRequestWithHeaders(t, router, http.MethodPost, "/api/v1/access-requests", map[string]any{
		"places": []map[string]string{{"item_id": item.ID, "operation": "use"}},
		"reason": "sign in to ship",
	}, local)
	if ask.Code != http.StatusCreated {
		t.Fatalf("job ask status = %d: %s", ask.Code, ask.Body.String())
	}
	var request accessRequest
	if err := json.Unmarshal(ask.Body.Bytes(), &request); err != nil {
		t.Fatal(err)
	}
	if len(request.Places) != 1 || request.Places[0].ItemID != item.ID || request.RequestDigest == "" {
		t.Fatalf("job ask response = %+v", request)
	}
}
