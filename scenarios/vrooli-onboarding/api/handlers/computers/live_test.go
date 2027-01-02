package computers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
	livechangev1 "github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1"
	livechangev1connect "github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1/livechangev1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/computers"
)

type rosterFake struct {
	calls  int
	after  string
	cursor string
}

func (f *rosterFake) WatchRoster(_ context.Context, after string) (string, error) {
	f.calls++
	f.after = after
	return f.cursor, nil
}

func liveClient(t *testing.T, watcher computers.RosterWatcher) livechangev1connect.ChangeFeedServiceClient {
	t.Helper()
	router := mux.NewRouter()
	LiveModule(watcher).Mount(router)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Test-Reader") == "yes" {
			r = r.WithContext(identity.WithPrincipal(r.Context(), identity.Principal{
				Kind: identity.ActorHuman, Subject: "owner", Verified: true,
				Scopes: []string{"vrooli-onboarding:read"}, Source: identity.SourceScenarioAuthenticator,
			}))
		}
		router.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	return livechangev1connect.NewChangeFeedServiceClient(server.Client(), server.URL)
}

func TestRosterWatchForwardsKnownCallerAndKeepsCursorPrivate(t *testing.T) {
	watcher := &rosterFake{cursor: "lc1:next"}
	request := connect.NewRequest(&livechangev1.WatchChangesRequest{After: "lc1:before"})
	request.Header().Set("X-Test-Reader", "yes")
	response, err := liveClient(t, watcher).WatchChanges(context.Background(), request)
	if err != nil {
		t.Fatalf("WatchChanges: %v", err)
	}
	if response.Msg.GetCursor() != "lc1:next" || watcher.calls != 1 || watcher.after != "lc1:before" {
		t.Fatalf("cursor = %q, calls = %d, after = %q", response.Msg.GetCursor(), watcher.calls, watcher.after)
	}
	if got := response.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
}

func TestRosterWatchDeniesUnknownCallerWithoutFallback(t *testing.T) {
	watcher := &rosterFake{cursor: "lc1:must-not-return"}
	response, err := liveClient(t, watcher).WatchChanges(context.Background(), connect.NewRequest(&livechangev1.WatchChangesRequest{}))
	if connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("WatchChanges = %v, %v; want unauthenticated", response, err)
	}
	if watcher.calls != 0 {
		t.Fatalf("unknown caller reached the roster watcher %d times", watcher.calls)
	}
	if response != nil {
		t.Fatalf("unknown caller received a cursor fallback: %v", response)
	}
}

func TestRosterWatchRequiresConfiguredOwnerChannel(t *testing.T) {
	request := connect.NewRequest(&livechangev1.WatchChangesRequest{})
	request.Header().Set("X-Test-Reader", "yes")
	_, err := liveClient(t, nil).WatchChanges(context.Background(), request)
	if connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("WatchChanges without watcher = %v", err)
	}
}

func TestLiveEndpointsStayOnSharedGeneratedProcedure(t *testing.T) {
	if len(LiveEndpoints) != 1 || LiveEndpoints[0].Path != livechangev1connect.ChangeFeedServiceWatchChangesProcedure ||
		LiveEndpoints[0].Method != http.MethodPost || LiveEndpoints[0].RESTException != nil {
		t.Fatalf("live endpoints = %+v", LiveEndpoints)
	}
}
