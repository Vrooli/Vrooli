package handlers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"workspace-sandbox/internal/handlers"
	"workspace-sandbox/internal/testutil/mocks/sandboxiface"
)

type virtualAPIOwnerFake struct {
	start                  handlers.N8NVirtualAPIReceipt
	stop                   handlers.N8NVirtualAPIReceipt
	hits                   handlers.N8NVirtualAPIHitsReceipt
	contract               []byte
	started, stopped, read int
}

func (f *virtualAPIOwnerFake) StartVirtualAPIContract(_ context.Context, id string, contract []byte) (handlers.N8NVirtualAPIReceipt, error) {
	f.started++
	f.contract = append([]byte(nil), contract...)
	f.start.SandboxID = id
	return f.start, nil
}
func (f *virtualAPIOwnerFake) StopVirtualAPI(_ context.Context, id, runtimeID string) (handlers.N8NVirtualAPIReceipt, error) {
	f.stopped++
	f.stop.SandboxID, f.stop.CompanionRuntimeID, f.stop.Status = id, runtimeID, "stopped"
	return f.stop, nil
}
func (f *virtualAPIOwnerFake) ReadVirtualAPIHits(_ context.Context, id, runtimeID string) (handlers.N8NVirtualAPIHitsReceipt, error) {
	f.read++
	f.hits.SandboxID, f.hits.CompanionRuntimeID, f.hits.Status = id, runtimeID, "running"
	return f.hits, nil
}

func TestVirtualAPIProviderAndSandboxLifecycle(t *testing.T) {
	store := newCompanionStore()
	owner := &virtualAPIOwnerFake{start: handlers.N8NVirtualAPIReceipt{CompanionRuntimeID: "virtualapi:test", Aliases: []string{"api.notion.com"}, Port: 443, RouteCount: 1, ProfileFingerprint: strings.Repeat("a", 64), NoEgressVerified: true, Status: "attached"}}
	profile := handlers.VirtualAPIProfile{Hosts: []string{"api.notion.com"}, Routes: []handlers.VirtualAPIRoute{{Host: "api.notion.com", Method: "GET", Path: "/v1/users", Status: 200, ContentType: "application/json", Body: `{"results":[]}`}}}
	profile.Routes[0].Query = ""
	owner.hits.TotalHits = 1
	owner.hits.Routes = []handlers.N8NVirtualAPIRouteHit{{Host: "api.notion.com", Method: "GET", Path: "/v1/users", QuerySHA256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855", Count: 1}}
	provider := handlers.N8NVirtualAPIServiceProvider{Owner: owner}
	live := newLive(t, &sandboxiface.FakeService{}, withCompanionStore(store), withCompanionProvider(handlers.N8NCompanionServiceRouter{VirtualAPI: provider}))
	declaration, err := json.Marshal(struct {
		Services []handlers.CompanionServiceSpec `json:"services"`
	}{[]handlers.CompanionServiceSpec{{Name: "notion-api", Kind: "virtual-api", Version: "1.0.0", VirtualAPI: &profile}}})
	if err != nil {
		t.Fatal(err)
	}
	resp, body := live.DoJSON(t, http.MethodPut, sandboxesPath(store.sandbox.ID, "/companion-services"), string(declaration))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("declare status=%d body=%s", resp.StatusCode, body)
	}
	resp, body = live.DoJSON(t, http.MethodPost, sandboxesPath(store.sandbox.ID, "/companion-services/notion-api/start"), "{}")
	if resp.StatusCode != http.StatusOK || owner.started != 1 {
		t.Fatalf("start status=%d started=%d body=%s", resp.StatusCode, owner.started, body)
	}
	var contract struct {
		TaskID string `json:"taskId"`
		Routes []struct {
			Body []byte `json:"body"`
		} `json:"routes"`
	}
	if err := json.Unmarshal(owner.contract, &contract); err != nil || contract.TaskID != store.sandbox.ID.String() || len(contract.Routes) != 1 || string(contract.Routes[0].Body) != `{"results":[]}` {
		t.Fatalf("owner contract=%s err=%v", owner.contract, err)
	}
	var started struct {
		Addresses map[string]string `json:"addresses"`
	}
	if err := json.Unmarshal([]byte(body), &started); err != nil || started.Addresses["api.notion.com"] != "https://api.notion.com:443" {
		t.Fatalf("start addresses=%+v err=%v", started, err)
	}
	resp, body = live.DoJSON(t, http.MethodGet, sandboxesPath(store.sandbox.ID, "/companion-services/notion-api/route-hits"), "")
	if resp.StatusCode != http.StatusOK || owner.read != 1 || strings.Contains(string(body), "secret") {
		t.Fatalf("hits status=%d reads=%d body=%s", resp.StatusCode, owner.read, body)
	}
	if strings.Contains(string(body), `"body"`) || strings.Contains(string(body), `"query":"`) {
		t.Fatalf("hits receipt exposed request or fixture content: %s", body)
	}
	resp, body = live.DoJSON(t, http.MethodPost, sandboxesPath(store.sandbox.ID, "/companion-services/notion-api/stop"), "{}")
	if resp.StatusCode != http.StatusOK || owner.stopped != 1 {
		t.Fatalf("stop status=%d stopped=%d body=%s", resp.StatusCode, owner.stopped, body)
	}
}

func TestVirtualAPIProviderRejectsInvalidOwnerReceipt(t *testing.T) {
	owner := &virtualAPIOwnerFake{start: handlers.N8NVirtualAPIReceipt{SandboxID: uuid.NewString(), CompanionRuntimeID: "foreign", Aliases: []string{"api.notion.com"}, Port: 443, RouteCount: 1, NoEgressVerified: false, Status: "attached"}}
	provider := handlers.N8NVirtualAPIServiceProvider{Owner: owner}
	spec := handlers.CompanionServiceSpec{Name: "notion-api", Kind: "virtual-api", Version: "1.0.0", VirtualAPI: &handlers.VirtualAPIProfile{Hosts: []string{"api.notion.com"}, Routes: []handlers.VirtualAPIRoute{{Host: "api.notion.com", Method: "GET", Path: "/v1/users", Status: 200, ContentType: "application/json", Body: `{}`}}}}
	if _, err := provider.Start(context.Background(), uuid.New(), spec); err == nil || owner.stopped != 1 {
		t.Fatalf("invalid receipt err=%v cleanup=%d", err, owner.stopped)
	}
}
