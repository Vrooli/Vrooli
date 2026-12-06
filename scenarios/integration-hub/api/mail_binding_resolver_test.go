package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"github.com/vrooli/vrooli/scenarios/integration-hub/api/internal/googleauth"
)

func TestMailBindingResolutionRequiresLiveBindingAndServiceIdentity(t *testing.T) {
	store, err := NewStore(filepath.Join(t.TempDir(), "connections.json"))
	if err != nil {
		t.Fatal(err)
	}
	creds := &candidateCredentials{}
	stage := googleCandidateStager{store: store, credentials: creds}
	id := strings.Repeat("d", 43)
	ctx := context.Background()
	if _, err = stage.StageVerified(ctx, "owner", id, "profile", googleauth.GoogleIdentity{Subject: "sub", Email: "x@example.test"}, "synthetic-secret", []string{"openid", "https://www.googleapis.com/auth/gmail.readonly"}); err != nil {
		t.Fatal(err)
	}
	record, err := stage.selectCandidate(ctx, "owner", id)
	if err != nil {
		t.Fatal(err)
	}
	hub := NewHub(store, creds)
	owner := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceScenarioAuthenticator, Verified: true}
	human := identity.WithPrincipal(ctx, owner)
	binding := func(request string) *connect.Request[commonv1.ConnectionMutationRequest] {
		return connect.NewRequest(&commonv1.ConnectionMutationRequest{ConnectionId: record.ID, RequestId: request, BindingScenarioSlug: "vrooli-mail", BindingContext: "mailbox"})
	}
	if _, err = hub.BindConnection(human, binding("bind-1")); err != nil {
		t.Fatal(err)
	}
	service := identity.Principal{Kind: identity.ActorService, Subject: mailBindingResolverSubject, Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{mailBindingResolverScope}}
	invoke := func(p identity.Principal, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/internal/mail-binding/resolve", strings.NewReader(body))
		req = req.WithContext(identity.WithPrincipal(req.Context(), p))
		w := httptest.NewRecorder()
		mailBindingResolutionHandler(hub).ServeHTTP(w, req)
		return w
	}
	body := `{"owner_subject":"owner","connection_id":"` + record.ID + `"}`
	bad := service
	bad.Subject = "other"
	if w := invoke(bad, body); w.Code != 403 {
		t.Fatalf("wrong principal %d", w.Code)
	}
	bad = service
	bad.Scopes = nil
	if w := invoke(bad, body); w.Code != 403 {
		t.Fatalf("missing scope %d", w.Code)
	}
	w := invoke(service, body)
	if w.Code != 200 || strings.Contains(w.Body.String(), "synthetic-secret") {
		t.Fatalf("resolve %d %s", w.Code, w.Body.String())
	}
	var first mailBindingResponse
	if err = json.Unmarshal(w.Body.Bytes(), &first); err != nil || first.BindingID == "" || first.ProviderAccountID != "sub" {
		t.Fatalf("response %+v %v", first, err)
	}
	if first.SendEnabled || first.ModifyEnabled {
		t.Fatal("read-only binding claimed send scope")
	}
	store.mu.Lock()
	key := connectionStoreKey("owner", record.ID)
	withSend := store.data.Connections[key]
	withSend.Scopes = append(withSend.Scopes, &commonv1.ConnectionScope{Name: "https://www.googleapis.com/auth/gmail.send", Granted: true})
	store.data.Connections[key] = withSend
	store.mu.Unlock()
	w = invoke(service, body)
	var sendBinding mailBindingResponse
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &sendBinding) != nil || !sendBinding.SendEnabled {
		t.Fatalf("send scope not reflected: %d %+v", w.Code, sendBinding)
	}
	store.mu.Lock()
	withSend.Scopes[len(withSend.Scopes)-1].Granted = false
	store.data.Connections[key] = withSend
	store.mu.Unlock()
	w = invoke(service, body)
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &sendBinding) != nil || sendBinding.SendEnabled {
		t.Fatalf("revoked send scope remained: %d %+v", w.Code, sendBinding)
	}
	store.mu.Lock()
	current := store.data.Connections[key]
	current.Scopes = append(current.Scopes, &commonv1.ConnectionScope{Name: "https://www.googleapis.com/auth/gmail.modify", Granted: true})
	store.data.Connections[key] = current
	store.mu.Unlock()
	w = invoke(service, body)
	var modifyBinding mailBindingResponse
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &modifyBinding) != nil || !modifyBinding.ModifyEnabled || modifyBinding.SendEnabled {
		t.Fatalf("modify scope not independent: %d %+v", w.Code, modifyBinding)
	}
	store.mu.Lock()
	current.Scopes[len(current.Scopes)-1].Granted = false
	store.data.Connections[key] = current
	store.mu.Unlock()
	w = invoke(service, body)
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &modifyBinding) != nil || modifyBinding.ModifyEnabled {
		t.Fatalf("revoked modify scope remained: %d %+v", w.Code, modifyBinding)
	}
	if w = invoke(service, `{"owner_subject":"other","connection_id":"`+record.ID+`"}`); w.Code != 404 {
		t.Fatalf("other owner %d", w.Code)
	}
	if _, err = hub.UnbindConnection(human, binding("unbind-1")); err != nil {
		t.Fatal(err)
	}
	if w = invoke(service, body); w.Code != 404 {
		t.Fatalf("unbound %d", w.Code)
	}
	if _, err = hub.BindConnection(human, binding("bind-2")); err != nil {
		t.Fatal(err)
	}
	w = invoke(service, body)
	var second mailBindingResponse
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &second) != nil || second.BindingID == first.BindingID {
		t.Fatalf("rebind %d %+v", w.Code, second)
	}
	old := `{"owner_subject":"owner","connection_id":"` + record.ID + `","binding_id":"` + first.BindingID + `"}`
	if w = invoke(service, old); w.Code != 404 {
		t.Fatalf("old binding revived %d", w.Code)
	}
	creds.value = ""
	if w = invoke(service, body); w.Code != 404 {
		t.Fatalf("revoked credential %d", w.Code)
	}
}
