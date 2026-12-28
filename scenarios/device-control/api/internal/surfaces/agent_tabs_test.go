package surfaces

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/surfaceactivity"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/agentaccess"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/browsertargets"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/operator"
)

type fakeAgentTabs struct {
	ownerKey string
	tab      agentaccess.OperatorTab
	lease    string
	inputs   []agentaccess.TabInput
	closed   bool
	nav      string
}

func (f *fakeAgentTabs) SubscribeOperatorTabActivity(owner, id string) (*surfaceactivity.Subscription, time.Time, error) {
	if _, ok := f.OperatorTab(owner, id); !ok {
		return nil, time.Time{}, browsertargets.ErrNotFound
	}
	feed := new(surfaceactivity.Feed)
	sub := feed.Subscribe()
	feed.Emit(surfaceactivity.Event{Kind: surfaceactivity.Typing})
	return sub, time.Now().Add(time.Minute), nil
}

func (f *fakeAgentTabs) ListOperatorTabs(owner string) []agentaccess.OperatorTab {
	if owner != f.ownerKey || f.closed {
		return nil
	}
	return []agentaccess.OperatorTab{f.tab}
}

func (f *fakeAgentTabs) OperatorTab(owner, id string) (agentaccess.OperatorTab, bool) {
	if owner != f.ownerKey || id != f.tab.SessionID || f.closed {
		return agentaccess.OperatorTab{}, false
	}
	return f.tab, true
}

func (f *fakeAgentTabs) OperatorTabFrame(context.Context, string, string) (agentaccess.OperatorTabFrame, error) {
	return agentaccess.OperatorTabFrame{JPEG: []byte{0xff, 0xd8, 0xff, 0xd9}, Width: 4, Height: 3, Revision: "rev-1", URL: f.tab.URL}, nil
}

func (f *fakeAgentTabs) ClaimOperatorTab(owner, id, token string) (agentaccess.OperatorTab, error) {
	tab, ok := f.OperatorTab(owner, id)
	if !ok {
		return agentaccess.OperatorTab{}, browsertargets.ErrNotFound
	}
	if f.lease != "" && f.lease != token {
		return agentaccess.OperatorTab{}, browsertargets.ErrClaimed
	}
	if f.lease == "" {
		f.lease = uuid.NewString()
		tab.ControlID = uuid.NewString()
	}
	tab.HumanControl = true
	tab.LeaseID = f.lease
	tab.LeaseExpires = tab.LeaseExpires.AddDate(1, 0, 0)
	f.tab = tab
	return tab, nil
}

func (f *fakeAgentTabs) ReleaseOperatorTab(owner, id, token string) error {
	if _, ok := f.OperatorTab(owner, id); !ok {
		return browsertargets.ErrNotFound
	}
	if token == "" || token != f.lease {
		return browsertargets.ErrLease
	}
	f.lease = ""
	f.tab.HumanControl = false
	return nil
}

func (f *fakeAgentTabs) TakeOperatorTab(owner, id, expectedControlID string) (agentaccess.OperatorTab, error) {
	tab, ok := f.OperatorTab(owner, id)
	if !ok {
		return agentaccess.OperatorTab{}, browsertargets.ErrNotFound
	}
	if expectedControlID == "" || expectedControlID != tab.ControlID {
		return agentaccess.OperatorTab{}, browsertargets.ErrLease
	}
	if f.lease != "" || tab.HumanControl {
		return agentaccess.OperatorTab{}, browsertargets.ErrClaimed
	}
	f.lease = uuid.NewString()
	tab.ControlID = uuid.NewString()
	tab.HumanControl = true
	tab.LeaseID = f.lease
	f.tab = tab
	return tab, nil
}

func (f *fakeAgentTabs) OperatorTabInput(_ context.Context, owner, id, token string, in agentaccess.TabInput) error {
	if _, ok := f.OperatorTab(owner, id); !ok {
		return browsertargets.ErrNotFound
	}
	if token == "" || token != f.lease {
		return browsertargets.ErrLease
	}
	f.inputs = append(f.inputs, in)
	return nil
}

func (f *fakeAgentTabs) NavigateOperatorTab(_ context.Context, owner, id, token, address string, operation driver.HistoryNavigation, entryID string) (string, error) {
	if _, ok := f.OperatorTab(owner, id); !ok {
		return "", browsertargets.ErrNotFound
	}
	if token == "" || token != f.lease {
		return "", browsertargets.ErrLease
	}
	if operation == "" && address == "" {
		return "", browsertargets.ErrInvalid
	}
	if operation != "" {
		f.nav = string(operation)
		return f.tab.URL, nil
	}
	f.tab.URL = address
	f.nav = address
	return address, nil
}

func (f *fakeAgentTabs) CloseOperatorTab(_ context.Context, owner, id string) error {
	if _, ok := f.OperatorTab(owner, id); !ok {
		return browsertargets.ErrNotFound
	}
	f.closed = true
	f.lease = ""
	return nil
}

func newAgentTabsFixture(t *testing.T) (*fixture, *fakeAgentTabs) {
	t.Helper()
	f := newFixture(t)
	owner, ok := operator.Authorize(scoped(httptestRequest(t, http.MethodGet, Path, ""), "alice"))
	require.True(t, ok)
	fake := &fakeAgentTabs{
		ownerKey: owner,
		tab: agentaccess.OperatorTab{
			SessionID: uuid.NewString(), URL: "https://example.test/start", Title: "Start", RunID: uuid.NewString(),
			Dedicated: true, Ready: true, CanControl: true, ControlID: uuid.NewString(), Width: 4, Height: 3,
			LeaseExpires: time.Now().Add(time.Minute),
		},
	}
	f.service.agentTabs = fake
	return f, fake
}

func TestAgentTabSurfacesUseBrokerProjectionAndSurfaceContract(t *testing.T) {
	f, fake := newAgentTabsFixture(t)
	base := Path + "/" + fake.tab.SessionID

	inventory := decodeResponse[struct {
		Surfaces []Surface `json:"surfaces"`
	}](t, f.call("alice", "", "", "", 200))
	var found *Surface
	for i := range inventory.Surfaces {
		if inventory.Surfaces[i].ID == fake.tab.SessionID {
			found = &inventory.Surfaces[i]
		}
	}
	require.NotNil(t, found)
	require.Equal(t, "browser", found.Kind)
	require.Equal(t, "chrome", found.Provider)
	require.True(t, found.DedicatedTab)
	require.Equal(t, "agent", found.Driver)
	require.Equal(t, "ready", found.Availability)
	require.Contains(t, found.Capabilities, "navigate")
	require.Contains(t, found.Capabilities, "take-control")
	require.NotEmpty(t, found.ControlID)

	bobInventory := decodeResponse[struct {
		Surfaces []Surface `json:"surfaces"`
	}](t, f.call("bob", "", "", "", 200))
	for _, surface := range bobInventory.Surfaces {
		require.NotEqual(t, fake.tab.SessionID, surface.ID)
	}
	bobState := f.callAny("bob", "/"+fake.tab.SessionID, "", "", map[int]bool{404: true, 503: true})
	require.True(t, bobState == 404 || bobState == 503)

	frame := f.call("alice", "/"+fake.tab.SessionID+"/frame", "", "", 200)
	require.Equal(t, "image/jpeg", frame.Header().Get("Content-Type"))
	require.Equal(t, "rev-1", frame.Header().Get("X-Surface-Frame-Revision"))
	require.Equal(t, "4", frame.Header().Get("X-Surface-Frame-Width"))
	require.Equal(t, []byte{0xff, 0xd8, 0xff, 0xd9}, frame.Body.Bytes())

	activityRequest := scoped(httptestRequest(t, http.MethodGet, base+"/activity", ""), "alice")
	activityCtx, cancelActivity := context.WithTimeout(activityRequest.Context(), 20*time.Millisecond)
	defer cancelActivity()
	activityRequest = activityRequest.WithContext(activityCtx)
	activity := httptest.NewRecorder()
	f.router.ServeHTTP(activity, activityRequest)
	require.Equal(t, 200, activity.Code)
	require.Contains(t, activity.Body.String(), `"kind":"typing"`)
	require.Equal(t, "application/x-ndjson", activity.Header().Get("Content-Type"))

	take := decodeResponse[Surface](t, f.call("alice", "/"+fake.tab.SessionID+"/take-control", "", `{"control_id":"`+fake.tab.ControlID+`"}`, 200))
	require.Equal(t, "human", take.Driver)
	require.NotEmpty(t, take.LeaseID)
	lease := take.LeaseID
	path := "/" + fake.tab.SessionID
	f.call("alice", path+"/navigation-history", uuid.NewString(), "", 409)
	menu := decodeResponse[driver.NavigationHistory](t, f.call("alice", path+"/navigation-history", lease, "", 200))
	require.Equal(t, "1", menu.Entries[0].ID)
	f.call("alice", path+"/navigate", lease, `{"operation":"traverse"}`, 400)
	f.call("alice", path+"/navigate", lease, `{"operation":"go-back","entryId":"1"}`, 400)
	f.call("alice", path+"/navigate", lease, `{"operation":"traverse","entryId":"1"}`, 200)
	require.Equal(t, "traverse", fake.nav)

	// Call the input route directly because it needs the lease header.
	r := scoped(httptestRequest(t, http.MethodPost, base+"/input", `{"type":"keyboard","text":"hello","expected_input_source":"rev-1","input_id":"in-1"}`), "alice")
	r.Header.Set(LeaseHeader, lease)
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, r)
	require.Equal(t, 200, w.Code, w.Body.String())
	require.Len(t, fake.inputs, 1)
	require.Equal(t, "hello", fake.inputs[0].Text)

	navigate := decodeResponse[map[string]string](t, f.call("alice", "/"+fake.tab.SessionID+"/navigate", lease, `{"url":"https://example.test/next"}`, 200))
	require.Equal(t, "https://example.test/next", navigate["url"])
	require.Equal(t, "https://example.test/next", fake.nav)

	f.callAny("bob", "/"+fake.tab.SessionID+"/navigate", lease, `{"url":"https://example.test/next"}`, map[int]bool{404: true, 503: true})
	post := func(who, path, lease, body string, status int) {
		t.Helper()
		r := scoped(httptestRequest(t, http.MethodPost, Path+path, body), who)
		if lease != "" {
			r.Header.Set(LeaseHeader, lease)
		}
		w := httptest.NewRecorder()
		f.router.ServeHTTP(w, r)
		require.Equal(t, status, w.Code, "%s %s -> %s", who, path, w.Body.String())
	}
	post("alice", "/"+fake.tab.SessionID+"/release", lease, "", 204)
	post("alice", "/"+fake.tab.SessionID+"/input", lease, `{"type":"keyboard","text":"late","expected_input_source":"rev-1"}`, 409)
	post("alice", "/"+fake.tab.SessionID+"/close", "", "", 204)
	require.True(t, fake.closed)
	aliceGone := f.callAny("alice", "/"+fake.tab.SessionID, "", "", map[int]bool{404: true, 503: true})
	require.True(t, aliceGone == 404 || aliceGone == 503)
}

func (f *fixture) callAny(who, path, lease, body string, allowed map[int]bool) int {
	method := http.MethodGet
	if body != "" {
		method = http.MethodPost
	}
	r := scoped(httptestRequest(f.t, method, Path+path, body), who)
	if lease != "" {
		r.Header.Set(LeaseHeader, lease)
	}
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, r)
	require.True(f.t, allowed[w.Code], "%s %s -> %d %s", who, path, w.Code, w.Body.String())
	return w.Code
}

func httptestRequest(t *testing.T, method, path, body string) *http.Request {
	t.Helper()
	return httptest.NewRequest(method, path, strings.NewReader(body))
}

// compile-time assertion that the fake and Broker share the surface contract.
var _ AgentTabs = (*agentaccess.Broker)(nil)

func (f *fakeAgentTabs) OperatorNavigationHistory(_ context.Context, owner, id, token string) (*driver.NavigationHistory, error) {
	if token == "" || token != f.lease {
		return nil, browsertargets.ErrLease
	}
	return &driver.NavigationHistory{Entries: []driver.NavigationEntry{{ID: "1", URL: "https://example.test/"}}}, nil
}
