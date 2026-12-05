package handlers_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"workspace-sandbox/internal/handlers"
	"workspace-sandbox/internal/sandbox"
	"workspace-sandbox/internal/testutil/mocks/sandboxiface"
	"workspace-sandbox/internal/types"
)

type companionStore struct {
	sandbox      *types.Sandbox
	failNextSave bool
	version      int64
}

func newCompanionStore() *companionStore {
	return &companionStore{sandbox: &types.Sandbox{ID: uuid.New(), Status: types.StatusActive, Metadata: map[string]interface{}{}}}
}

func (s *companionStore) Get(context.Context, uuid.UUID) (*types.Sandbox, error) {
	if s.sandbox == nil {
		return nil, errors.New("sandbox not found")
	}
	data, _ := json.Marshal(s.sandbox)
	var copy types.Sandbox
	if err := json.Unmarshal(data, &copy); err != nil {
		return nil, err
	}
	return &copy, nil
}

func (s *companionStore) UpdateWithVersionCheck(_ context.Context, value *types.Sandbox, expected int64) error {
	if s.failNextSave {
		s.failNextSave = false
		return errors.New("synthetic version conflict")
	}
	if expected != s.sandbox.Version {
		return errors.New("version conflict")
	}
	value.Version = expected + 1
	s.sandbox = value
	return nil
}

func (s *companionStore) LogAuditEvent(context.Context, *types.AuditEvent) error { return nil }

type companionProvider struct {
	starts  int
	stops   int
	stopErr error
}

func (p *companionProvider) Start(context.Context, uuid.UUID, handlers.CompanionServiceSpec) (handlers.CompanionRuntime, error) {
	p.starts++
	return handlers.CompanionRuntime{ID: "runtime-1", Address: "http://crm.internal"}, nil
}

func (p *companionProvider) Stop(context.Context, uuid.UUID, handlers.CompanionServiceState) error {
	p.stops++
	return p.stopErr
}

func withCompanionStore(store *companionStore) liveOpt {
	return func(h *handlers.Handlers) { h.CompanionStore = store }
}

func withCompanionProvider(provider handlers.CompanionServiceAPI) liveOpt {
	return func(h *handlers.Handlers) { h.CompanionServices = provider }
}

func TestCompanionServiceDeclarationAndLifecycle(t *testing.T) {
	store := newCompanionStore()
	provider := &companionProvider{}
	live := newLive(t, &sandboxiface.FakeService{}, withCompanionStore(store), withCompanionProvider(provider))
	id := store.sandbox.ID

	resp, body := live.DoJSON(t, http.MethodPut, sandboxesPath(id, "/companion-services"),
		`{"services":[{"name":"crm","kind":"http-mock","version":"1.0.0","options":{"fixture":"contacts-v1"},"httpFixtures":[{"host":"crm.synthetic.invalid","method":"POST","path":"/v1/contacts","status":200,"contentType":"application/json","body":"{\"id\":\"contact_synthetic_1\"}"}]}]}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("declare status = %d, want 200; body=%s", resp.StatusCode, body)
	}
	resp, body = live.DoJSON(t, http.MethodGet, sandboxesPath(id, "/companion-services"), "")
	if resp.StatusCode != http.StatusOK || !json.Valid(body) {
		t.Fatalf("list status = %d, want 200; body=%s", resp.StatusCode, body)
	}

	resp, body = live.DoJSON(t, http.MethodPost, sandboxesPath(id, "/companion-services/crm/start"), "{}")
	if resp.StatusCode != http.StatusOK || provider.starts != 1 {
		t.Fatalf("start status = %d, starts = %d; body=%s", resp.StatusCode, provider.starts, body)
	}
	resp, body = live.DoJSON(t, http.MethodPost, sandboxesPath(id, "/companion-services/crm/stop"), "{}")
	if resp.StatusCode != http.StatusOK || provider.stops != 1 {
		t.Fatalf("stop status = %d, stops = %d; body=%s", resp.StatusCode, provider.stops, body)
	}
}

func TestCompanionServiceDeclarationRejectsUnboundedFields(t *testing.T) {
	for _, input := range []string{
		`{"services":[{"name":"crm","kind":"custom","version":"1.0.0"}]}`,
		`{"services":[{"name":"crm","kind":"http-mock","version":"latest"}]}`,
		`{"services":[{"name":"crm","kind":"http-mock","version":"1.0.0","image":"attacker/image"}]}`,
		`{"services":[{"name":"crm","kind":"http-mock","version":"1.0.0","options":{"fixture":"contacts","token":"secret"}}]}`,
	} {
		store := newCompanionStore()
		live := newLive(t, &sandboxiface.FakeService{}, withCompanionStore(store))
		resp, _ := live.DoJSON(t, http.MethodPut, sandboxesPath(store.sandbox.ID, "/companion-services"), input)
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("input %s status = %d, want 400", input, resp.StatusCode)
		}
	}
}

func TestVirtualAPIDeclarationAcceptsAllowlistedHostAndRejectsReservedHosts(t *testing.T) {
	profile := func(host string) string {
		body, err := json.Marshal(map[string]any{"services": []any{map[string]any{
			"name": "api", "kind": "virtual-api", "version": "1.0.0",
			"virtualAPI": map[string]any{
				"hosts":  []string{host},
				"routes": []any{map[string]any{"host": host, "method": "GET", "path": "/v1/items", "status": 200, "contentType": "application/json", "body": `{"items":[]}`}},
			},
		}}})
		if err != nil {
			t.Fatal(err)
		}
		return string(body)
	}
	store := newCompanionStore()
	live := newLive(t, &sandboxiface.FakeService{}, withCompanionStore(store))
	resp, body := live.DoJSON(t, http.MethodPut, sandboxesPath(store.sandbox.ID, "/companion-services"), profile("api.notion.com"))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("valid exact API host declaration status=%d body=%s", resp.StatusCode, body)
	}
	for _, host := range []string{"localhost", "api.localhost", "metadata.internal", "service.local", "example.test", "api.example", "127.0.0.1"} {
		t.Run(host, func(t *testing.T) {
			store := newCompanionStore()
			live := newLive(t, &sandboxiface.FakeService{}, withCompanionStore(store))
			resp, body := live.DoJSON(t, http.MethodPut, sandboxesPath(store.sandbox.ID, "/companion-services"), profile(host))
			if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(body), "virtual API host must not use localhost, an IP address, or a reserved local suffix") {
				t.Fatalf("reserved host status=%d body=%s", resp.StatusCode, body)
			}
		})
	}
}

func TestVirtualAPIDeclarationRejectsUnsafeRouteProfiles(t *testing.T) {
	base := handlers.VirtualAPIProfile{
		Hosts:  []string{"api.notion.com"},
		Routes: []handlers.VirtualAPIRoute{{Host: "api.notion.com", Method: http.MethodGet, Path: "/v1/items", Status: http.StatusOK, ContentType: "application/json", Body: `{"items":[]}`}},
	}
	cases := map[string]func(*handlers.VirtualAPIProfile){
		"route host is not declared": func(p *handlers.VirtualAPIProfile) { p.Routes[0].Host = "other.example.net" },
		"non-exact path":             func(p *handlers.VirtualAPIProfile) { p.Routes[0].Path = "/v1/items/{id}" },
		"credential query":           func(p *handlers.VirtualAPIProfile) { p.Routes[0].Query = "access_token=synthetic" },
		"redirect":                   func(p *handlers.VirtualAPIProfile) { p.Routes[0].Status = http.StatusFound },
		"credential response field":  func(p *handlers.VirtualAPIProfile) { p.Routes[0].Body = `{"api_key":"synthetic"}` },
		"credential response value":  func(p *handlers.VirtualAPIProfile) { p.Routes[0].Body = `{"note":"Bearer synthetic-token-value"}` },
		"real email":                 func(p *handlers.VirtualAPIProfile) { p.Routes[0].Body = `{"email":"person@gmail.com"}` },
		"oversized response": func(p *handlers.VirtualAPIProfile) {
			p.Routes[0].ContentType = "text/plain"
			p.Routes[0].Body = strings.Repeat("x", (1<<20)+1)
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			profile := base
			profile.Hosts = append([]string(nil), base.Hosts...)
			profile.Routes = append([]handlers.VirtualAPIRoute(nil), base.Routes...)
			mutate(&profile)
			input, err := json.Marshal(map[string]any{"services": []any{map[string]any{
				"name": "api", "kind": "virtual-api", "version": "1.0.0", "virtualAPI": profile,
			}}})
			if err != nil {
				t.Fatal(err)
			}
			store := newCompanionStore()
			live := newLive(t, &sandboxiface.FakeService{}, withCompanionStore(store))
			resp, body := live.DoJSON(t, http.MethodPut, sandboxesPath(store.sandbox.ID, "/companion-services"), string(input))
			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("unsafe virtual API profile status=%d body=%s", resp.StatusCode, body)
			}
		})
	}
}

func TestVirtualAPIDeclarationRejectsUnknownCompanionFields(t *testing.T) {
	store := newCompanionStore()
	live := newLive(t, &sandboxiface.FakeService{}, withCompanionStore(store))
	input := `{"services":[{"name":"api","kind":"virtual-api","version":"1.0.0","virtualAPI":{"hosts":["api.notion.com"],"routes":[{"host":"api.notion.com","method":"GET","path":"/v1/items","status":200,"contentType":"application/json","body":"{}"}]},"image":"attacker/image"}]}`
	resp, body := live.DoJSON(t, http.MethodPut, sandboxesPath(store.sandbox.ID, "/companion-services"), input)
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(body), "unknown field") {
		t.Fatalf("unknown companion field must fail closed, status=%d body=%s", resp.StatusCode, body)
	}
}

func TestCompanionServiceStartFailsClosedWithoutProvider(t *testing.T) {
	store := newCompanionStore()
	store.sandbox.Metadata["companionServices"] = []handlers.CompanionServiceState{{
		Spec: handlers.CompanionServiceSpec{Name: "crm", Kind: "http-mock", Version: "1.0.0"}, Status: "declared",
	}}
	live := newLive(t, &sandboxiface.FakeService{}, withCompanionStore(store))
	resp, body := live.DoJSON(t, http.MethodPost, sandboxesPath(store.sandbox.ID, "/companion-services/crm/start"), "{}")
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("start status = %d, want 503; body=%s", resp.StatusCode, body)
	}
}

func TestCompanionServiceStartCompensatesOnVersionConflict(t *testing.T) {
	store := newCompanionStore()
	store.sandbox.Metadata["companionServices"] = []handlers.CompanionServiceState{{
		Spec: handlers.CompanionServiceSpec{Name: "crm", Kind: "http-mock", Version: "1.0.0"}, Status: "declared",
	}}
	store.failNextSave = true
	provider := &companionProvider{}
	live := newLive(t, &sandboxiface.FakeService{}, withCompanionStore(store), withCompanionProvider(provider))
	resp, body := live.DoJSON(t, http.MethodPost, sandboxesPath(store.sandbox.ID, "/companion-services/crm/start"), "{}")
	if resp.StatusCode != http.StatusConflict || provider.starts != 1 || provider.stops != 1 {
		t.Fatalf("start status = %d, starts = %d, stops = %d; body=%s", resp.StatusCode, provider.starts, provider.stops, body)
	}
}

func TestSandboxStopCleansCompanionsBeforeStoppingWorkspace(t *testing.T) {
	store := newCompanionStore()
	store.sandbox.Metadata["companionServices"] = []handlers.CompanionServiceState{{
		Spec: handlers.CompanionServiceSpec{Name: "pg", Kind: "postgres", Version: "16.4"}, Status: "running", RuntimeID: "sandbox.postgres", Address: "private-alias:5432",
	}}
	provider := &companionProvider{}
	stopped := 0
	svc := &sandboxiface.FakeService{StopFn: func(_ context.Context, id uuid.UUID) (*types.Sandbox, error) {
		if provider.stops != 1 {
			t.Fatalf("workspace stopped before companion cleanup")
		}
		stopped++
		return &types.Sandbox{ID: id, Status: types.StatusStopped}, nil
	}}
	live := newLive(t, svc, withCompanionStore(store), withCompanionProvider(provider))
	resp, body := live.DoJSON(t, http.MethodPost, sandboxesPath(store.sandbox.ID, "/stop"), "{}")
	if resp.StatusCode != http.StatusOK || provider.stops != 1 || stopped != 1 {
		t.Fatalf("status=%d stops=%d workspaceStops=%d body=%s", resp.StatusCode, provider.stops, stopped, body)
	}
	states := handlersReadCompanionStates(t, store.sandbox.Metadata)
	if states[0].Status != "declared" || states[0].RuntimeID != "" {
		t.Fatalf("companion state after stop = %+v", states[0])
	}
}

func TestSandboxDeleteDoesNotProceedWhenCompanionCleanupFails(t *testing.T) {
	store := newCompanionStore()
	store.sandbox.Metadata["companionServices"] = []handlers.CompanionServiceState{{
		Spec: handlers.CompanionServiceSpec{Name: "pg", Kind: "postgres", Version: "16.4"}, Status: "running", RuntimeID: "sandbox.postgres",
	}}
	provider := &companionProvider{stopErr: errors.New("owner refused foreign runtime")}
	deletes := 0
	svc := &sandboxiface.FakeService{DeleteFn: func(context.Context, uuid.UUID) error { deletes++; return nil }}
	live := newLive(t, svc, withCompanionStore(store), withCompanionProvider(provider))
	resp, body := live.DoJSON(t, http.MethodDelete, sandboxesPath(store.sandbox.ID, ""), "")
	if resp.StatusCode != http.StatusBadGateway || provider.stops != 1 || deletes != 0 {
		t.Fatalf("status=%d stops=%d deletes=%d body=%s", resp.StatusCode, provider.stops, deletes, body)
	}
}

func handlersReadCompanionStates(t *testing.T, metadata map[string]interface{}) []handlers.CompanionServiceState {
	t.Helper()
	encoded, err := json.Marshal(metadata["companionServices"])
	if err != nil {
		t.Fatal(err)
	}
	var states []handlers.CompanionServiceState
	if err := json.Unmarshal(encoded, &states); err != nil {
		t.Fatal(err)
	}
	return states
}

var _ sandbox.ServiceAPI = (*sandboxiface.FakeService)(nil)
